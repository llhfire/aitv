import { afterAll, afterEach, expect, test } from "bun:test";
import { apiClient, configureCreativeWorkspaceBinding } from "@/services/api/request";
import { waitForGenerationTask, type GenerationTask } from "@/services/api/task-center";

const originalWindow = globalThis.window;
const originalFetch = globalThis.fetch;
const originalAdapter = apiClient.defaults.adapter;

function buildTask(overrides: Partial<GenerationTask>): GenerationTask {
    return {
        id: "sse-task-1",
        type: "canvas_text",
        status: "running",
        attempts: 1,
        prompt: "",
        createdAt: "2026-12-17T00:00:00Z",
        updatedAt: "2026-12-17T00:00:00Z",
        ...overrides,
    };
}

afterEach(() => {
    configureCreativeWorkspaceBinding(null);
    globalThis.fetch = originalFetch;
    apiClient.defaults.adapter = originalAdapter;
    if (originalWindow === undefined) {
        delete (globalThis as { window?: unknown }).window;
    } else {
        globalThis.window = originalWindow;
    }
});

afterAll(() => {
    if (originalWindow === undefined) {
        delete (globalThis as { window?: unknown }).window;
    } else {
        globalThis.window = originalWindow;
    }
});

test("text task SSE request carries creative workspace binding header and parses delta/terminal events", async () => {
    Object.assign(globalThis, {
        window: {
            location: new URL("http://localhost:8894/canvas"),
            setTimeout: globalThis.setTimeout,
            clearTimeout: globalThis.clearTimeout,
        },
    });
    configureCreativeWorkspaceBinding("acct-sse-1");
    const requests: Array<{ url: string; headers: Record<string, string> }> = [];
    const deltas: string[] = [];

    globalThis.fetch = (async (input, init) => {
        requests.push({
            url: String(input),
            headers: { ...(init?.headers as Record<string, string>) },
        });
        const sse = [
            'id: 1\nevent: delta\ndata: {"sequence":1,"content":"第一段"}\n\n',
            'id: 2\nevent: delta\ndata: {"sequence":2,"content":"第二段"}\n\n',
            'id: 3\nevent: terminal\ndata: {"finalText":"第一段第二段"}\n\n',
        ].join("");
        return new Response(sse, { status: 200, headers: { "content-type": "text/event-stream" } });
    }) as unknown as typeof fetch;

    apiClient.defaults.adapter = async (config) => ({
        config,
        status: 200,
        statusText: "OK",
        headers: {},
        data: { code: 0, msg: "", data: buildTask({ status: "succeeded", textDraft: "第一段第二段" }) },
    });

    const settled = await waitForGenerationTask("sse-task-1", {
        initialTask: buildTask({ status: "running" }),
        intervalMs: 1,
        onTextDelta: (text) => deltas.push(text),
    });

    expect(settled.status).toBe("succeeded");
    expect(requests).toHaveLength(1);
    expect(requests[0]?.url).toBe("/api/tasks/sse-task-1/text-events");
    expect(requests[0]?.headers["Accept"]).toBe("text/event-stream");
    expect(requests[0]?.headers["X-Creative-Workspace-Id"]).toBe("acct-sse-1");
    expect(deltas).toEqual(["第一段", "第一段第二段"]);
});
