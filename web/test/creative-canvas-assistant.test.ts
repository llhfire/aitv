import { afterEach, beforeEach, describe, expect, spyOn, test } from "bun:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";

import { creativePreviewHostModelLabel, resolveAgentHostModel } from "@/lib/assistant-model";
import { CanvasAssistantModelPicker } from "@/pages/canvas/canvas-assistant-model-picker";
import { assistantStatusNotice } from "@/pages/canvas/canvas-assistant-copy";
import {
    agentAssistantFailureText,
    cancelAgentChat,
    observeAssistantTurnStream,
    resetAgentUiSession,
    steerAgentChat,
    streamAgentChat,
    submitAssistantTurn,
} from "@/services/api/agent-assistant";
import { configureApiRuntime, configureCreativeWorkspaceBinding, creativeWorkspaceHeaders, http } from "@/services/api/request";
import { resetWorkspaceMode, setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";

type RecordedRequest = {
    url: string;
    method: string;
    headers: Record<string, string>;
    credentials?: RequestCredentials;
    body: string;
};

const requests: RecordedRequest[] = [];
const originalFetch = globalThis.fetch;
let httpPostSpy: ReturnType<typeof spyOn>;

function jsonResponse(data: unknown, status = 200) {
    return new Response(JSON.stringify(data), { status, headers: { "Content-Type": "application/json" } });
}

function ndjsonResponse(lines: unknown[]) {
    const body = lines.map((line) => JSON.stringify(line)).join("\n") + "\n";
    return new Response(body, { status: 200, headers: { "Content-Type": "application/x-ndjson" } });
}

function installFetchMock() {
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
        const headers: Record<string, string> = {};
        new Headers(init?.headers).forEach((value, key) => { headers[key.toLowerCase()] = value; });
        requests.push({
            url,
            method: init?.method || "GET",
            headers,
            credentials: init?.credentials,
            body: String(init?.body ?? ""),
        });
        if (url.includes("/assistant/turns/") && url.includes("/stream")) {
            return ndjsonResponse([{ type: "turn_end", reply: "完成", toolCalls: [], error: null, cancelled: false }]);
        }
        if (url.endsWith("/assistant/turns")) {
            return jsonResponse({
                code: 0,
                data: { admitted: true, sessionId: "s-1", turnId: "t-1", requestId: "r-1", status: "settled" },
            });
        }
        if (url.endsWith("/assistant/chat")) {
            return ndjsonResponse([{ type: "turn_end", reply: "完成", toolCalls: [], error: null, cancelled: false }]);
        }
        if (url.endsWith("/assistant/cancel")) return jsonResponse({ code: 0, data: { state: "stopped" } });
        if (url.endsWith("/assistant/steer")) return jsonResponse({ code: 0, data: { accepted: true } });
        return new Response("{}", { status: 200 });
    }) as typeof fetch;
}

beforeEach(() => {
    configureCreativeWorkspaceBinding(null);
    resetAgentUiSession();
    resetWorkspaceMode();
    configureApiRuntime("http://127.0.0.1:54321/api");
    httpPostSpy = spyOn(http, "post").mockImplementation(async () => ({
        token: "ui-token",
        expiresAt: new Date(Date.now() + 1_800_000).toISOString(),
    }) as never);
    requests.length = 0;
    installFetchMock();
});

afterEach(() => {
    configureCreativeWorkspaceBinding(null);
    resetAgentUiSession();
    resetWorkspaceMode();
    configureApiRuntime("/api");
    httpPostSpy.mockRestore();
    globalThis.fetch = originalFetch;
});

describe("creativePreview 助手原生 fetch 工作区绑定", () => {
    test("提交与观测回合携带 X-Creative-Workspace-Id 和 same-origin credentials", async () => {
        configureCreativeWorkspaceBinding("acct-123");
        expect(creativeWorkspaceHeaders()).toEqual({ "X-Creative-Workspace-Id": "acct-123" });

        await submitAssistantTurn("canvas-1", "帮我整理分镜", { requestId: "r-1" });
        await observeAssistantTurnStream("canvas-1", { sessionId: "s-1", turnId: "t-1", requestId: "r-1" }, {});

        const submit = requests.find((item) => item.url.endsWith("/assistant/turns"));
        const observe = requests.find((item) => item.url.includes("/stream"));
        expect(submit).toBeDefined();
        expect(observe).toBeDefined();
        for (const request of [submit!, observe!]) {
            expect(request.headers["x-creative-workspace-id"]).toBe("acct-123");
            expect(request.credentials).toBe("same-origin");
        }
    });

    test("流式对话、停止与补充的原生 fetch 同样携带绑定头和 same-origin", async () => {
        configureCreativeWorkspaceBinding("acct-123");

        await streamAgentChat("canvas-1", "继续", {});
        await cancelAgentChat("canvas-1");
        await steerAgentChat("canvas-1", "s-1", "补充");

        expect(requests.map((item) => item.url)).toEqual([
            "http://127.0.0.1:54321/api/assistant/chat",
            "http://127.0.0.1:54321/api/assistant/cancel",
            "http://127.0.0.1:54321/api/assistant/steer",
        ]);
        for (const request of requests) {
            expect(request.headers["x-creative-workspace-id"]).toBe("acct-123");
            expect(request.credentials).toBe("same-origin");
        }
    });

    test("未绑定工作区时不附加空绑定头", () => {
        expect(creativeWorkspaceHeaders()).toEqual({});
    });
});

describe("creativePreview 机器原因文案", () => {
    test("文本模型未验证给出明确重试指引且不指向本地 BYOK 设置", () => {
        expect(assistantStatusNotice("creative_model_unverified")).toEqual({
            text: "画布助手文本模型尚未配置或验证，请联系管理员在运营后台完成文本模型验证",
            actionLabel: "重试",
            action: "retry",
        });
    });

    test("creativePreview 下旧模型配置原因也不引导去不存在的 BYOK 设置页", () => {
        setWorkspaceCapabilitySnapshot({
            contractVersion: 1,
            profile: "web",
            creativePreview: true,
            capabilities: { localAssets: false, providerCalls: false },
        });
        for (const reason of ["model_not_configured", "model_protocol_unsupported", "credential_missing"]) {
            const notice = assistantStatusNotice(reason);
            expect(notice.text).toBe("画布助手文本模型尚未配置或验证，请联系管理员在运营后台完成文本模型验证");
            expect(notice.actionLabel).toBe("重试");
            expect(notice.action).toBe("retry");
        }
    });

    test("付费生成暂未开放与会话变化给出清晰中文提示", () => {
        expect(agentAssistantFailureText("creative_preview_generation_disabled")).toBe(
            "当前画布助手已开放对话策划与节点编排；直接发起付费生图/生视频暂未开放，请使用左侧一键创作台生成素材并发送到画布",
        );
        expect(agentAssistantFailureText("workspace_session_changed")).toBe("账号会话已变化，请刷新页面后重试");
    });
});

describe("creativePreview 平台托管模型展示", () => {
    const hostModel = { id: "qwen4-max", channelName: "平台托管模型" };

    test("优先读取宿主状态的 hostModel 并输出非空托管模型文案", () => {
        setWorkspaceCapabilitySnapshot({
            contractVersion: 1,
            profile: "web",
            creativePreview: true,
            capabilities: { localAssets: false, providerCalls: false },
        });
        expect(resolveAgentHostModel({ available: true, hostModel })).toEqual(hostModel);
        expect(resolveAgentHostModel({ available: true, model: hostModel })).toEqual(hostModel);
        expect(creativePreviewHostModelLabel(hostModel)).toBe("qwen4-max");
        expect(creativePreviewHostModelLabel({ id: "", channelName: "平台托管模型" })).toBe("平台托管模型");
        expect(creativePreviewHostModelLabel(null)).toBe("平台托管模型");
    });

    test("creativePreview 下模型选择器只读展示托管模型，不出现空下拉或暂无可用模型", () => {
        setWorkspaceCapabilitySnapshot({
            contractVersion: 1,
            profile: "web",
            creativePreview: true,
            capabilities: { localAssets: false, providerCalls: false },
        });
        for (const studio of [true, false]) {
            const markup = renderToStaticMarkup(createElement(CanvasAssistantModelPicker, {
                busy: false,
                studio,
                launchpad: false,
                hostModel,
            }));
            expect(markup).toContain("qwen4-max");
            expect(markup).not.toContain("暂无可用模型");
            expect(markup).not.toContain("选择模型");
            expect(markup).not.toContain("ant-select");
        }
    });
});
