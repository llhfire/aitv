import { afterEach, describe, expect, test } from "bun:test";

import {
    COMMERCE_AI_TIMEOUT_MS,
    COMMERCE_ANALYZE_TIMEOUT_MS,
    COMMERCE_FETCH_TIMEOUT_MS,
    COMMERCE_RENDER_TIMEOUT_MS,
    analyzeCommerceRawVideos,
    createCommerceProject,
    deleteCommerceProject,
    fetchCommerceFeishuDoc,
    generateCommercePlan,
    generateCommerceSlotAsset,
    getCommerceCapabilities,
    getCommerceProject,
    listCommerceProjects,
    parseCommerceGoods,
    renderCommerceVideos,
    saveCommerceEDL,
    saveCommerceStoryboard,
    selectCommerceScriptVersion,
    suggestCommerceHooks,
    syncCommerceSlotTasks,
    updateCommerceProject,
    type CommerceEDL,
    type CommerceEDLItem,
    type CommerceProject,
    type CommerceStoryboardShot,
} from "../src/services/api/creative-commerce";
import { ApiError, apiClient } from "../src/services/api/request";
import {
    buildTeleprompterScript,
    buildTimelineExportDraft,
    exportEDLAsSRT,
    formatHookStyleLabel,
    formatSectionLabel,
    formatSlotTypeLabel,
    summarizeEDLStats,
} from "../src/pages/creative/commerce-timeline-bridge";

function makeShot(overrides: Partial<CommerceStoryboardShot> & Pick<CommerceStoryboardShot, "id" | "order" | "section">): CommerceStoryboardShot {
    return {
        label: "",
        durationSec: 0,
        cameraNote: "",
        actionNote: "",
        spokenText: "",
        overlayText: "",
        soundEffect: "",
        slotType: "live_action",
        aiSuggestions: [],
        candidates: [],
        selectedAssetId: "",
        productImageResourceId: "",
        ...overrides,
    };
}

function makeItem(overrides: Partial<CommerceEDLItem> & Pick<CommerceEDLItem, "id">): CommerceEDLItem {
    return {
        shotId: "s1",
        section: "hook",
        kind: "ai_clip",
        sourceResourceId: "res-1",
        startMs: 0,
        endMs: 4_000,
        speed: 1,
        enabled: true,
        spokenText: "",
        overlayText: "",
        pipResourceId: "",
        pipPosition: "",
        ...overrides,
    };
}

function makeEDL(overrides: Partial<CommerceEDL> = {}): CommerceEDL {
    return {
        aspectRatio: "9:16",
        targetFps: 30,
        removedSegments: [],
        items: [],
        subtitles: [],
        updatedAt: "2026-12-17T08:00:00Z",
        ...overrides,
    };
}

function makeProject(overrides: Partial<CommerceProject> = {}): CommerceProject {
    return {
        id: "proj-1",
        title: "粉底液带货",
        status: "editing",
        shareText: "",
        productId: "goods-1",
        goods: null,
        feishuUrl: "",
        briefText: "",
        profile: null,
        scriptPlan: null,
        selectedVersionId: "",
        storyboard: [],
        rawVideoIds: [],
        edl: null,
        outputs: [],
        createdAt: "2026-12-17T08:00:00Z",
        updatedAt: "2026-12-17T08:30:00Z",
        ...overrides,
    };
}

describe("提词器脚本整理", () => {
    test("按 order 排序并输出镜号、段标、口播正文、动作提示与估算语速", () => {
        const script = buildTeleprompterScript([
            makeShot({
                id: "s2",
                order: 2,
                section: "proof",
                label: "卖点演示",
                durationSec: 6,
                cameraNote: "中景",
                actionNote: "拿起产品展示",
                spokenText: "这个成分真的很好用，一整天都不脱妆。",
                overlayText: "持妆一整天",
            }),
            makeShot({
                id: "s1",
                order: 1,
                section: "hook",
                label: "开场钩子",
                durationSec: 4,
                cameraNote: "特写",
                actionNote: "对镜头微笑",
                spokenText: "姐妹们听我说，这瓶粉底液我回购三次了！",
                overlayText: "回购三次",
            }),
        ]);

        expect(script.segments.map((segment) => segment.shotId)).toEqual(["s1", "s2"]);
        expect(script.segments.map((segment) => segment.shotNo)).toEqual(["01", "02"]);
        expect(script.segments.map((segment) => segment.sectionLabel)).toEqual(["开场钩子", "卖点证明"]);
        expect(script.segments[0]).toMatchObject({
            order: 1,
            label: "开场钩子",
            actionHint: "特写；对镜头微笑",
            spokenText: "姐妹们听我说，这瓶粉底液我回购三次了！",
            overlayText: "回购三次",
            durationSec: 4,
            charCount: 19,
        });
        expect(script.segments[1]).toMatchObject({
            order: 2,
            label: "卖点演示",
            actionHint: "中景；拿起产品展示",
            charCount: 18,
            durationSec: 6,
        });
        expect(script.totalDurationSec).toBe(10);
        expect(script.totalCharCount).toBe(37);
        expect(script.suggestedCharsPerSec).toBe(3.7);
        expect(script.fullSpokenText).toBe("姐妹们听我说，这瓶粉底液我回购三次了！\n这个成分真的很好用，一整天都不脱妆。");
    });

    test("缺少时长时按默认语速估算，并忽略空白字符计数", () => {
        const script = buildTeleprompterScript([
            makeShot({
                id: "s1",
                order: 1,
                section: "intro",
                label: "   ",
                durationSec: 0,
                actionNote: " 抬手 ",
                spokenText: "  一二三四五六七八九  ",
            }),
        ]);

        expect(script.segments).toHaveLength(1);
        expect(script.segments[0]).toMatchObject({
            shotNo: "01",
            label: "镜头 01",
            actionHint: "抬手",
            durationSec: 2,
            charCount: 9,
        });
        expect(script.totalDurationSec).toBe(2);
        expect(script.suggestedCharsPerSec).toBe(4.5);
    });

    test("空分镜返回空提词器与默认语速", () => {
        expect(buildTeleprompterScript([])).toEqual({
            segments: [],
            totalDurationSec: 0,
            totalCharCount: 0,
            suggestedCharsPerSec: 4.5,
            fullSpokenText: "",
        });
    });
});

describe("EDL 统计", () => {
    test("汇总成片时长、保留片段、气口剔除、AI 钩子与花字数量", () => {
        const edl = makeEDL({
            items: [
                makeItem({ id: "i1", section: "hook", kind: "ai_clip", startMs: 0, endMs: 4_000, speed: 1 }),
                makeItem({ id: "i2", section: "intro", kind: "live_clip", startMs: 1_000, endMs: 5_000, speed: 2 }),
                makeItem({ id: "i3", section: "proof", kind: "ai_clip", startMs: 0, endMs: 3_000, speed: 1, enabled: false }),
                makeItem({ id: "i4", section: "proof", kind: "ai_clip", startMs: 0, endMs: 3_000, speed: 0 }),
            ],
            removedSegments: [
                { sourceResourceId: "res-raw", startMs: 0, endMs: 800, reason: "breath", text: "嗯" },
                { sourceResourceId: "res-raw", startMs: 4_000, endMs: 4_700, reason: "ng", text: "卡壳" },
                { sourceResourceId: "res-raw", startMs: 1_000, endMs: 1_000, reason: "empty", text: "" },
            ],
            subtitles: [
                { startMs: 0, endMs: 2_000, text: "姐妹们听我说", highlight: false },
                { startMs: 2_000, endMs: 4_000, text: "回购三次", highlight: true },
                { startMs: 4_500, endMs: 4_500, text: "零时长", highlight: true },
                { startMs: 5_000, endMs: 6_000, text: "   ", highlight: true },
                { startMs: 7_000, endMs: 8_000, text: "花字", highlight: true },
            ],
        });

        expect(summarizeEDLStats(edl)).toEqual({
            totalDurationMs: 9_000,
            totalDurationSec: 9,
            keptClipCount: 3,
            removedSegmentCount: 2,
            removedSavedMs: 1_500,
            removedSavedSec: 1.5,
            aiHookCount: 1,
            highlightCount: 2,
        });
    });

    test("无片段时以字幕最晚结束时间作为成片时长", () => {
        const stats = summarizeEDLStats(
            makeEDL({
                subtitles: [{ startMs: 500, endMs: 3_500, text: "结尾提示", highlight: false }],
            }),
        );

        expect(stats.totalDurationMs).toBe(3_500);
        expect(stats.totalDurationSec).toBe(3.5);
        expect(stats.keptClipCount).toBe(0);
    });

    test("null 或 undefined 返回全零统计", () => {
        const zero = {
            totalDurationMs: 0,
            totalDurationSec: 0,
            keptClipCount: 0,
            removedSegmentCount: 0,
            removedSavedMs: 0,
            removedSavedSec: 0,
            aiHookCount: 0,
            highlightCount: 0,
        };
        expect(summarizeEDLStats(null)).toEqual(zero);
        expect(summarizeEDLStats(undefined)).toEqual(zero);
    });
});

describe("SRT 字幕导出", () => {
    test("按起点排序并输出标准 SRT 时间戳，跳过无效与空字幕", () => {
        const edl = makeEDL({
            subtitles: [
                { startMs: 2_000, endMs: 3_500, text: "第二句", highlight: false },
                { startMs: 0, endMs: 1_500, text: "第一句", highlight: true },
                { startMs: 65_000, endMs: 66_250, text: "跨分钟", highlight: false },
                { startMs: 9_000, endMs: 9_000, text: "零时长", highlight: false },
                { startMs: 10_000, endMs: 11_000, text: "   ", highlight: false },
            ],
        });

        expect(exportEDLAsSRT(edl)).toBe(
            [
                "1",
                "00:00:00,000 --> 00:00:01,500",
                "第一句",
                "",
                "2",
                "00:00:02,000 --> 00:00:03,500",
                "第二句",
                "",
                "3",
                "00:01:05,000 --> 00:01:06,250",
                "跨分钟",
                "",
            ].join("\n"),
        );
    });

    test("无有效字幕时返回空字符串", () => {
        expect(exportEDLAsSRT(null)).toBe("");
        expect(exportEDLAsSRT(undefined)).toBe("");
        expect(exportEDLAsSRT(makeEDL())).toBe("");
    });
});

describe("多轨时间线草稿", () => {
    const edl = makeEDL({
        aspectRatio: "16:9",
        targetFps: 25,
        removedSegments: [
            { sourceResourceId: "res-raw-1", startMs: 100, endMs: 600, reason: "breath", text: "嗯" },
            { sourceResourceId: "res-raw-1", startMs: 900, endMs: 900, reason: "ng", text: "" },
        ],
        items: [
            makeItem({
                id: "item-1",
                shotId: "s1",
                section: "hook",
                kind: "ai_clip",
                sourceResourceId: "res-hook",
                startMs: 0,
                endMs: 4_000,
                speed: 1,
                pipResourceId: "res-pip",
                pipPosition: "bottom-right",
                spokenText: "  口播一  ",
                overlayText: " 回购三次 ",
            }),
            makeItem({
                id: "item-2",
                shotId: "s2",
                section: "intro",
                kind: "live_clip",
                sourceResourceId: "res-raw-1",
                startMs: 1_000,
                endMs: 4_000,
                speed: 2,
            }),
            makeItem({
                id: "item-3",
                shotId: "s2",
                section: "proof",
                kind: "ai_clip",
                sourceResourceId: "res-off",
                startMs: 0,
                endMs: 3_000,
                enabled: false,
            }),
            makeItem({
                id: "item-4",
                shotId: "s3",
                section: "cta",
                kind: "image_clip",
                sourceResourceId: "res a/1",
                startMs: 0,
                endMs: 2_500,
                pipResourceId: "res-pip-2",
                pipPosition: "",
            }),
        ],
        subtitles: [
            { startMs: 4_000, endMs: 8_500, text: " 结尾花字 ", highlight: true },
            { startMs: 0, endMs: 2_000, text: "开场字幕", highlight: false },
        ],
        updatedAt: "2026-12-17T09:00:00Z",
    });

    test("主轨按启用片段顺序排布并折算倍速，附带资源 URL 与画中画", () => {
        const project = makeProject({
            storyboard: [
                makeShot({ id: "s1", order: 1, section: "hook", label: "开场钩子", durationSec: 4 }),
                makeShot({ id: "s2", order: 2, section: "intro", label: "产品引入", durationSec: 5 }),
            ],
            edl,
        });

        const draft = buildTimelineExportDraft(project);

        expect(draft).toMatchObject({
            projectId: "proj-1",
            title: "粉底液带货",
            aspectRatio: "16:9",
            targetFps: 25,
            durationMs: 8_500,
            updatedAt: "2026-12-17T09:00:00Z",
        });
        expect(draft.removedSegments).toEqual([
            { sourceResourceId: "res-raw-1", startMs: 100, endMs: 600, reason: "breath", text: "嗯" },
        ]);

        expect(draft.clips.map((clip) => ({
            id: clip.id,
            startMs: clip.startMs,
            endMs: clip.endMs,
            durationMs: clip.durationMs,
            sourceStartMs: clip.sourceStartMs,
            sourceEndMs: clip.sourceEndMs,
            speed: clip.speed,
            url: clip.sourceUrl,
        }))).toEqual([
            {
                id: "clip:item-1",
                startMs: 0,
                endMs: 4_000,
                durationMs: 4_000,
                sourceStartMs: 0,
                sourceEndMs: 4_000,
                speed: 1,
                url: "/api/resources/res-hook/file",
            },
            {
                id: "clip:item-2",
                startMs: 4_000,
                endMs: 5_500,
                durationMs: 1_500,
                sourceStartMs: 1_000,
                sourceEndMs: 4_000,
                speed: 2,
                url: "/api/resources/res-raw-1/file",
            },
            {
                id: "clip:item-4",
                startMs: 5_500,
                endMs: 8_000,
                durationMs: 2_500,
                sourceStartMs: 0,
                sourceEndMs: 2_500,
                speed: 1,
                url: "/api/resources/res%20a%2F1/file",
            },
        ]);
        expect(draft.clips[0]).toMatchObject({
            itemId: "item-1",
            shotId: "s1",
            section: "hook",
            sectionLabel: "开场钩子",
            kind: "ai_clip",
            kindLabel: "AI 片段",
            label: "开场钩子",
            spokenText: "口播一",
            overlayText: "回购三次",
        });
        expect(draft.clips[2]).toMatchObject({
            sectionLabel: "收尾转化",
            kindLabel: "图片片段",
            label: "收尾转化 · 图片片段",
        });

        expect(draft.overlays).toEqual([
            {
                id: "overlay:item-1",
                itemId: "item-1",
                shotId: "s1",
                resourceId: "res-pip",
                url: "/api/resources/res-pip/file",
                startMs: 0,
                endMs: 4_000,
                durationMs: 4_000,
                position: "bottom-right",
            },
            {
                id: "overlay:item-4",
                itemId: "item-4",
                shotId: "s3",
                resourceId: "res-pip-2",
                url: "/api/resources/res-pip-2/file",
                startMs: 5_500,
                endMs: 8_000,
                durationMs: 2_500,
                position: "top-right",
            },
        ]);

        expect(draft.cues).toEqual([
            {
                id: "cue:1",
                index: 1,
                startMs: 0,
                endMs: 2_000,
                durationMs: 2_000,
                text: "开场字幕",
                highlight: false,
            },
            {
                id: "cue:2",
                index: 2,
                startMs: 4_000,
                endMs: 8_500,
                durationMs: 4_500,
                text: "结尾花字",
                highlight: true,
            },
        ]);
        expect(draft.durationMs).toBe(summarizeEDLStats(edl).totalDurationMs);
    });

    test("缺少 EDL 时返回带默认规格的空草稿", () => {
        const draft = buildTimelineExportDraft(
            makeProject({
                id: "proj-empty",
                title: "   ",
                edl: null,
                updatedAt: "2026-12-17T10:00:00Z",
            }),
        );

        expect(draft).toEqual({
            projectId: "proj-empty",
            title: "未命名带货项目",
            aspectRatio: "9:16",
            targetFps: 30,
            durationMs: 0,
            updatedAt: "2026-12-17T10:00:00Z",
            clips: [],
            overlays: [],
            cues: [],
            removedSegments: [],
        });
    });
});

describe("中文展示文案", () => {
    test("分镜段标映射与兜底", () => {
        expect(formatSectionLabel("hook")).toBe("开场钩子");
        expect(formatSectionLabel("intro")).toBe("产品引入");
        expect(formatSectionLabel("proof")).toBe("卖点证明");
        expect(formatSectionLabel("cta")).toBe("收尾转化");
        expect(formatSectionLabel("custom")).toBe("custom");
        expect(formatSectionLabel("")).toBe("未分段");
        expect(formatSectionLabel(null)).toBe("未分段");
    });

    test("素材槽位类型映射与兜底", () => {
        expect(formatSlotTypeLabel("live_action")).toBe("实拍素材");
        expect(formatSlotTypeLabel("ai_generated")).toBe("AI 生成");
        expect(formatSlotTypeLabel("product_pip")).toBe("产品画中画");
        expect(formatSlotTypeLabel("other")).toBe("other");
        expect(formatSlotTypeLabel(undefined)).toBe("未指定");
    });

    test("钩子风格映射与兜底", () => {
        expect(formatHookStyleLabel("anime")).toBe("二次元动画");
        expect(formatHookStyleLabel("live_contrast")).toBe("真人反差对比");
        expect(formatHookStyleLabel("3d_visual")).toBe("3D 立体视觉");
        expect(formatHookStyleLabel("promo_hook")).toBe("促销钩子");
        expect(formatHookStyleLabel("custom_style")).toBe("custom_style");
        expect(formatHookStyleLabel("")).toBe("通用风格");
        expect(formatHookStyleLabel(null)).toBe("通用风格");
    });
});

describe("带货工作台 API 契约", () => {
    const originalRequest = apiClient.request;
    type CapturedCall = { method?: string; url?: string; data?: unknown; signal?: unknown; timeout?: number };

    function mockEnvelope(data: unknown, code = 0, extra: { msg?: string; reason?: string } = {}) {
        const calls: CapturedCall[] = [];
        apiClient.request = (async (config: Record<string, unknown>) => {
            calls.push(config as CapturedCall);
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

    test("所有接口通过 http 构造正确方法与路径并透传 signal 与 payload", async () => {
        const data = { marker: true };
        const calls = mockEnvelope(data);
        const signal = new AbortController().signal;
        const projectId = "p 1/a";
        const encodedProject = "/commerce/projects/p%201%2Fa";
        const edlPayload = makeEDL();

        const results = [
            await getCommerceCapabilities(signal),
            await listCommerceProjects(signal),
            await createCommerceProject({ title: "新项目" }, signal),
            await getCommerceProject(projectId, signal),
            await updateCommerceProject(projectId, { title: "改名" }, signal),
            await deleteCommerceProject(projectId, signal),
            await parseCommerceGoods(projectId, { shareText: "分享文案 https://v.douyin.com/abc/" }, signal),
            await fetchCommerceFeishuDoc(projectId, { url: "https://example.feishu.cn/docx/abc" }, signal),
            await generateCommercePlan(projectId, { extraRequirements: "突出控油" }, signal),
            await selectCommerceScriptVersion(projectId, { versionId: "v2" }, signal),
            await saveCommerceStoryboard(projectId, { storyboard: [] }, signal),
            await suggestCommerceHooks(projectId, { shotId: "s1" }, signal),
            await generateCommerceSlotAsset(
                projectId,
                { shotId: "s1", style: "anime", label: "二次元钩子", mediaKind: "video", prompt: "动画风格产品展示", durationSec: 4 },
                signal,
            ),
            await syncCommerceSlotTasks(projectId, signal),
            await analyzeCommerceRawVideos(projectId, { rawVideoIds: ["r1", "r2"] }, signal),
            await saveCommerceEDL(projectId, { edl: edlPayload }, signal),
            await renderCommerceVideos(projectId, { hookCandidateIds: ["c1"], variantLabel: "版本A" }, signal),
        ];

        for (const result of results) expect(result).toBe(data);

        expect(calls.map((call) => [call.method, call.url])).toEqual([
            ["get", "/commerce/capabilities"],
            ["get", "/commerce/projects"],
            ["post", "/commerce/projects"],
            ["get", encodedProject],
            ["put", encodedProject],
            ["delete", encodedProject],
            ["post", `${encodedProject}/parse-goods`],
            ["post", `${encodedProject}/fetch-feishu`],
            ["post", `${encodedProject}/generate-plan`],
            ["post", `${encodedProject}/select-version`],
            ["put", `${encodedProject}/storyboard`],
            ["post", `${encodedProject}/suggest-hooks`],
            ["post", `${encodedProject}/generate-slot`],
            ["post", `${encodedProject}/sync-slots`],
            ["post", `${encodedProject}/analyze-raw`],
            ["put", `${encodedProject}/edl`],
            ["post", `${encodedProject}/render`],
        ]);
        expect(calls.every((call) => call.signal === signal)).toBe(true);
        expect(calls.map((call) => call.data)).toEqual([
            undefined,
            undefined,
            { title: "新项目" },
            undefined,
            { title: "改名" },
            undefined,
            { shareText: "分享文案 https://v.douyin.com/abc/" },
            { url: "https://example.feishu.cn/docx/abc" },
            { extraRequirements: "突出控油" },
            { versionId: "v2" },
            { storyboard: [] },
            { shotId: "s1" },
            { shotId: "s1", style: "anime", label: "二次元钩子", mediaKind: "video", prompt: "动画风格产品展示", durationSec: 4 },
            {},
            { rawVideoIds: ["r1", "r2"] },
            { edl: edlPayload },
            { hookCandidateIds: ["c1"], variantLabel: "版本A" },
        ]);

        expect(calls[6].timeout).toBe(COMMERCE_FETCH_TIMEOUT_MS);
        expect(calls[7].timeout).toBe(COMMERCE_FETCH_TIMEOUT_MS);
        expect(calls[8].timeout).toBe(COMMERCE_AI_TIMEOUT_MS);
        expect(calls[11].timeout).toBe(COMMERCE_AI_TIMEOUT_MS);
        expect(calls[12].timeout).toBe(COMMERCE_AI_TIMEOUT_MS);
        expect(calls[13].timeout).toBe(COMMERCE_FETCH_TIMEOUT_MS);
        expect(calls[14].timeout).toBe(COMMERCE_ANALYZE_TIMEOUT_MS);
        expect(calls[16].timeout).toBe(COMMERCE_RENDER_TIMEOUT_MS);
        expect(calls[0].timeout).toBeUndefined();
        expect(calls[4].timeout).toBeUndefined();
    });

    test("可选 payload 缺省时发送空对象", async () => {
        const calls = mockEnvelope({ id: "proj-1" });

        await generateCommercePlan("proj-1");
        await renderCommerceVideos("proj-1");
        await syncCommerceSlotTasks("proj-1");

        expect(calls.map((call) => call.data)).toEqual([{}, {}, {}]);
        expect(calls.every((call) => call.signal === undefined)).toBe(true);
    });

    test("非零业务 code 抛出 ApiError，不吞错也不解析 msg", async () => {
        mockEnvelope(null, 40310, { msg: "未配置商品解析服务", reason: "tikhub_not_configured" });

        const thrown = await parseCommerceGoods("proj-1", { shareText: "分享文案" }).catch((error) => error);

        expect(thrown).toBeInstanceOf(ApiError);
        expect(thrown).toMatchObject({
            code: 40310,
            reason: "tikhub_not_configured",
            message: "未配置商品解析服务",
        });
    });
});
