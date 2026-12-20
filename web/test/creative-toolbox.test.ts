import { afterEach, describe, expect, test } from "bun:test";

import { buildWorkspaceNavGroups } from "../src/components/layout/workspace-sidebar-nav-config";
import {
    filterPromptTemplates,
    PROMPT_PLAZA_CATEGORIES,
    PROMPT_PLAZA_TEMPLATES,
} from "../src/pages/creative/prompt-plaza-data";
import { formatCreativeASRModelLabel, formatScriptBreakdownText } from "../src/pages/creative/toolbox-script-format";
import {
    breakdownCreativeScript,
    CREATIVE_TOOLS_TIMEOUT_MS,
    extractVideoKeyframes,
    getCreativeToolsCapabilities,
    optimizeReferencePrompt,
    reframeCreativeVideo,
    transcribeCreativeMedia,
} from "../src/services/api/creative-tools";
import { ApiError, apiClient } from "../src/services/api/request";
import { resetWorkspaceMode, setWorkspaceCapabilitySnapshot } from "../src/services/workspace-mode";

const ALLOWED_ROUTES = new Set(["/studio/marketing", "/studio/drama", "/studio/skit", "/studio/reference", "/canvas"]);

describe("爆款提示词广场数据", () => {
    test("分类与模板契约完整且覆盖全部分类", () => {
        expect([...PROMPT_PLAZA_CATEGORIES]).toEqual(["全部", "口播带货", "短剧剧本", "搞笑小剧场", "参考复刻", "画面运镜"]);
        expect(PROMPT_PLAZA_TEMPLATES.length).toBeGreaterThanOrEqual(12);

        const ids = new Set(PROMPT_PLAZA_TEMPLATES.map((template) => template.id));
        expect(ids.size).toBe(PROMPT_PLAZA_TEMPLATES.length);

        for (const category of PROMPT_PLAZA_CATEGORIES.slice(1)) {
            expect(PROMPT_PLAZA_TEMPLATES.some((template) => template.category === category)).toBe(true);
        }
        for (const template of PROMPT_PLAZA_TEMPLATES) {
            expect(template.title.trim().length).toBeGreaterThan(0);
            expect(template.summary.trim().length).toBeGreaterThan(0);
            expect(template.prompt.trim().length).toBeGreaterThan(20);
            expect(template.tags.length).toBeGreaterThan(0);
            expect(ALLOWED_ROUTES.has(template.targetRoute)).toBe(true);
        }
    });

    test("按分类过滤只返回对应分类的模板", () => {
        const dramas = filterPromptTemplates(PROMPT_PLAZA_TEMPLATES, "短剧剧本", "");
        expect(dramas.length).toBeGreaterThan(0);
        expect(dramas.every((template) => template.category === "短剧剧本")).toBe(true);
        expect(filterPromptTemplates(PROMPT_PLAZA_TEMPLATES, "全部", "")).toHaveLength(PROMPT_PLAZA_TEMPLATES.length);
    });

    test("关键词忽略大小写与首尾空格并匹配标题、标签与正文", () => {
        const byTag = filterPromptTemplates(PROMPT_PLAZA_TEMPLATES, "全部", "  pov  ");
        expect(byTag.map((template) => template.id)).toEqual(["camera-first-person-pov"]);

        const byTitle = filterPromptTemplates(PROMPT_PLAZA_TEMPLATES, "全部", "宠物");
        expect(byTitle.length).toBeGreaterThan(0);
        expect(byTitle.every((template) => template.category === "搞笑小剧场")).toBe(true);

        const combined = filterPromptTemplates(PROMPT_PLAZA_TEMPLATES, "短剧剧本", "悬疑");
        expect(combined.map((template) => template.id)).toEqual(["drama-suspense-hook"]);

        expect(filterPromptTemplates(PROMPT_PLAZA_TEMPLATES, "全部", "不存在的关键词xyz")).toEqual([]);
    });
});

describe("语音转写模型文案", () => {
    test("配置模型时展示模型名称，未配置时返回空字符串", () => {
        expect(formatCreativeASRModelLabel("qwen3-asr-flash")).toBe("当前语音转写模型：qwen3-asr-flash");
        expect(formatCreativeASRModelLabel("  whisper-1  ")).toBe("当前语音转写模型：whisper-1");
        expect(formatCreativeASRModelLabel("")).toBe("");
        expect(formatCreativeASRModelLabel(undefined)).toBe("");
    });
});

describe("AI 剧本拆解结构化文案", () => {
    test("按标题、钩子、角色、分镜与原文顺序输出可复制文本", () => {
        const text = formatScriptBreakdownText({
            title: "逆风翻盘",
            summary: "新人凭实力反转职场困局。",
            hook: "方案被撕碎的那一刻，她笑了。",
            characters: [
                { name: "林晓", description: "被轻视的新人策划" },
                { name: "周总", description: "" },
            ],
            scenes: [
                { index: 1, timeRange: "0-5s", visual: "会议室全景", dialogue: "这方案不行。", camera: "推近" },
                { index: 2, visual: "主角亮出证据", dialogue: "" },
            ],
            transcript: "完整口播原文",
            frames: [],
        });

        expect(text).toBe(
            [
                "《逆风翻盘》",
                "",
                "简介：新人凭实力反转职场困局。",
                "",
                "开场钩子：方案被撕碎的那一刻，她笑了。",
                "",
                "角色：",
                "- 林晓：被轻视的新人策划",
                "- 周总",
                "",
                "分镜：",
                "1. 会议室全景（0-5s）",
                "   台词：这方案不行。",
                "   运镜：推近",
                "2. 主角亮出证据",
                "",
                "原文：",
                "完整口播原文",
            ].join("\n"),
        );
    });
});

describe("创作工具箱 API 契约", () => {
    const originalRequest = apiClient.request;

    function mockEnvelope(data: unknown, code = 0, extra: { msg?: string; reason?: string } = {}) {
        const calls: Array<Record<string, unknown>> = [];
        apiClient.request = (async (config: Record<string, unknown>) => {
            calls.push(config);
            return {
                data: { code, data, msg: extra.msg ?? "ok", reason: extra.reason },
                status: 200,
                headers: {},
            };
        }) as typeof apiClient.request;
        return calls;
    }

    afterEach(() => {
        apiClient.request = originalRequest;
    });

    test("能力查询走 GET /creative-tools/capabilities 并解包信封", async () => {
        const calls = mockEnvelope({
            ffmpeg: true,
            asrConfigured: true,
            asrModel: "qwen3-asr-flash",
            asrSource: "stage_model",
            visionConfigured: true,
            scriptBreakdownConfigured: true,
        });
        const signal = new AbortController().signal;

        const capabilities = await getCreativeToolsCapabilities(signal);

        expect(capabilities).toEqual({
            ffmpeg: true,
            asrConfigured: true,
            asrModel: "qwen3-asr-flash",
            asrSource: "stage_model",
            visionConfigured: true,
            scriptBreakdownConfigured: true,
        });
        expect(formatCreativeASRModelLabel(capabilities.asrModel)).toBe("当前语音转写模型：qwen3-asr-flash");
        expect(calls).toHaveLength(1);
        expect(calls[0]).toMatchObject({ method: "get", url: "/creative-tools/capabilities", timeout: CREATIVE_TOOLS_TIMEOUT_MS, signal });
        expect(CREATIVE_TOOLS_TIMEOUT_MS).toBe(180_000);
    });

    test("参考广告优化只请求建议，传递原片、参考图、原稿与取消信号", async () => {
        const input = { referenceVideo: "video", productRefs: ["image"], productNote: "换礼盒", extraNote: "保留字幕" };
        const notes = { productNote: "只换主角手中的礼盒", extraNote: "保留原字幕和切点" };
        const signal = new AbortController().signal;
        const calls = mockEnvelope(notes);
        expect(await optimizeReferencePrompt(input, signal)).toEqual(notes);
        expect(calls).toHaveLength(1);
        expect(calls[0]).toMatchObject({
            method: "post", url: "/creative-tools/reference-prompt", data: input, signal, timeout: CREATIVE_TOOLS_TIMEOUT_MS,
        });
    });

    test("抽帧、改比例、转写与剧本拆解发送正确 payload", async () => {
        const calls = mockEnvelope({ ok: true });

        await extractVideoKeyframes({ resourceId: "res-video", mode: "scene", maxFrames: 8, threshold: 0.3 });
        await extractVideoKeyframes({ resourceId: "res-video", mode: "interval", maxFrames: 12, intervalSeconds: 2 });
        await reframeCreativeVideo({ resourceId: "res-video", ratio: "9:16", fit: "pad_blur" });
        await transcribeCreativeMedia({ resourceId: "res-video", language: "zh" });
        await transcribeCreativeMedia({ resourceId: "res-audio" });
        await breakdownCreativeScript({ resourceId: "res-video", style: "短剧反转", maxFrames: 6 });

        expect(calls.map((call) => [call.method, call.url])).toEqual([
            ["post", "/creative-tools/keyframes"],
            ["post", "/creative-tools/keyframes"],
            ["post", "/creative-tools/reframe"],
            ["post", "/creative-tools/transcribe"],
            ["post", "/creative-tools/transcribe"],
            ["post", "/creative-tools/script-breakdown"],
        ]);
        expect(calls.map((call) => call.data)).toEqual([
            { resourceId: "res-video", mode: "scene", maxFrames: 8, threshold: 0.3 },
            { resourceId: "res-video", mode: "interval", maxFrames: 12, intervalSeconds: 2 },
            { resourceId: "res-video", ratio: "9:16", fit: "pad_blur" },
            { resourceId: "res-video", language: "zh" },
            { resourceId: "res-audio" },
            { resourceId: "res-video", style: "短剧反转", maxFrames: 6 },
        ]);
        expect(calls.every((call) => call.timeout === CREATIVE_TOOLS_TIMEOUT_MS)).toBe(true);
    });

    test("转写结果原样解包并保留业务失败原因", async () => {
        const transcript = {
            text: "大家好，今天分享三个技巧。",
            language: "zh",
            durationSeconds: 12.5,
            srt: "1\n00:00:00,000 --> 00:00:03,000\n大家好",
            segments: [{ start: 0, end: 3, text: "大家好" }],
        };
        mockEnvelope(transcript);
        await expect(transcribeCreativeMedia({ resourceId: "res-1" })).resolves.toEqual(transcript);

        mockEnvelope(null, 40001, { msg: "未配置语音识别服务", reason: "asr_not_configured" });
        const thrown = await transcribeCreativeMedia({ resourceId: "res-1" }).catch((error) => error);
        expect(thrown).toBeInstanceOf(ApiError);
        expect(thrown).toMatchObject({ code: 40001, reason: "asr_not_configured", message: "未配置语音识别服务" });
    });
});

describe("创作预览模式侧栏导航", () => {
    afterEach(() => resetWorkspaceMode());

    test("一键创作分组展示创作工具箱入口并保持既有工作室入口", () => {
        setWorkspaceCapabilitySnapshot({
            contractVersion: 1,
            profile: "web",
            creativePreview: true,
            capabilities: { localAssets: false, providerCalls: false },
        });

        const { groups } = buildWorkspaceNavGroups({ pluginCenterEnabled: false }, false);
        const createGroup = groups.find((group) => group.heading === "一键创作");
        expect(createGroup).toBeDefined();
        expect(createGroup?.items.map((item) => item.to)).toEqual([
            "/studio/commerce",
            "/studio/marketing",
            "/studio/drama",
            "/studio/skit",
            "/studio/reference",
            "/studio/tools",
        ]);
        expect(createGroup?.items[0]).toMatchObject({
            id: "studio-commerce",
            title: "带货项目",
            to: "/studio/commerce",
        });
        expect(createGroup?.items.find((item) => item.id === "studio-tools")).toMatchObject({
            title: "创作工具箱",
            to: "/studio/tools",
        });
    });

    test("非创作预览模式不出现创作工具箱入口", () => {
        const { groups } = buildWorkspaceNavGroups({ pluginCenterEnabled: true }, false);
        const routes = groups.flatMap((group) => group.items.map((item) => item.to));
        expect(routes).not.toContain("/studio/tools");
        expect(groups.map((group) => group.heading).filter(Boolean)).toEqual(["扩展"]);
    });
});
