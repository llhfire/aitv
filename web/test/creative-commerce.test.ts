import { afterEach, describe, expect, test } from "bun:test";
import { createElement, type ReactNode } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { matchRoutes, MemoryRouter } from "react-router";

import { buildWorkspaceNavGroups } from "../src/components/layout/workspace-sidebar-nav-config";
import { preloadWorkspaceRoute } from "../src/lib/workspace-route-modules";
import { CommerceStageAutoEdit } from "../src/pages/creative/commerce-stage-autoedit";
import { CommerceStageInput } from "../src/pages/creative/commerce-stage-input";
import { CommerceStageScript } from "../src/pages/creative/commerce-stage-script";
import { CommerceStageStoryboard } from "../src/pages/creative/commerce-stage-storyboard";
import { CREATIVE_COMMERCE_PATHS, creativeCommerceRoutes } from "../src/pages/creative/creative-commerce-routes";
import { summarizeEDLStats } from "../src/pages/creative/commerce-timeline-bridge";
import {
    buildScriptMarkdown,
    buildScriptPlainText,
    buildVersionTeleprompterScript,
    collectHookCandidates,
    deriveCommerceStage,
    feishuFetchErrorText,
    hasPendingSlotCandidates,
    mergeServerSlotAssets,
    moveStoryboardShot,
    resolveSelectedScriptVersion,
    selectSlotCandidate,
    updateEDLItem,
} from "../src/pages/creative/commerce-workbench-shared";
import {
    analyzeRawVideosForProject,
    createCommerceProjectFromTitle,
    deleteCommerceProjectById,
    fetchCommerceProjectDetail,
    fetchCommerceProjectList,
    generatePlanForProject,
    generateSlotAssetForShot,
    importFeishuDocForProject,
    parseGoodsForProject,
    renderOutputsForProject,
    renameCommerceProject,
    saveBriefArchiveForProject,
    saveEDLForProject,
    saveStoryboardForProject,
    selectScriptVersionForProject,
    suggestHooksForShot,
    syncSlotTasksForProject,
} from "../src/pages/creative/commerce-workbench-actions";
import type {
    CommerceEDL,
    CommerceProject,
    CommerceProjectSummary,
    CommerceScriptPlan,
    CommerceScriptVersion,
    CommerceStoryboardShot,
} from "../src/services/api/creative-commerce";
import { ApiError, apiClient } from "../src/services/api/request";
import { resetWorkspaceMode, setWorkspaceCapabilitySnapshot } from "../src/services/workspace-mode";

const originalRequest = apiClient.request;

function makeShot(overrides: Partial<CommerceStoryboardShot> & Pick<CommerceStoryboardShot, "id" | "section">): CommerceStoryboardShot {
    return {
        order: 1,
        label: "镜头",
        durationSec: 4,
        cameraNote: "近景",
        actionNote: "展示产品",
        spokenText: "口播文案",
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
        status: "draft",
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

function renderWithRouter(element: ReactNode): string {
    return renderToStaticMarkup(createElement(MemoryRouter, { initialEntries: ["/studio/commerce"] }, element));
}

function makePersistedGoods() {
    return {
        productId: "goods-1",
        promotionId: "promo-1",
        shopId: "shop-1",
        title: "轻透控油持妆粉底液 30ml",
        shortTitle: "控油粉底液",
        category: "美妆护肤",
        price: 59,
        originalPrice: 129,
        sold: 23500,
        anchorSuffix: "官方旗舰店",
        shopName: "轻妆官方旗舰店",
        shopScore: 4.9,
        commentCount: 1280,
        commentTags: ["持妆久", "不卡粉"],
        services: ["支持7天无理由", "正品保障"],
        logistics: ["48小时内发货"],
        attributes: { 色号: ["自然色", "象牙白"], 备案号: ["粤G妆网备字"] },
        skus: [
            { skuId: "sku-1", name: "自然色 30ml", price: 129, dealPrice: 59 },
            { skuId: "sku-2", name: "象牙白 30ml", price: 129, dealPrice: 59 },
        ],
        images: ["https://img.example/remote.jpg"],
        detailImages: [],
        importedImageResourceIds: ["img-1", "img-2"],
        videoDesc: "上脸即哑光，通勤一整天不脱妆。",
        authorName: "小雅测评",
        partial: true,
        notice: "仅解析到部分字段，评价标签可能不完整",
    };
}

const VERSION_A: CommerceScriptVersion = {
    id: "v1",
    name: "版本 A 实测背书",
    angle: "真人实测",
    summary: "用实测对比建立信任",
    durationSec: 32,
    shots: [
        { shotNo: "01", timeRange: "0-4s", durationSec: 4, camera: "特写", action: "举起粉底液", spokenText: "版本A首镜口播", overlayHint: "实测开始" },
        { shotNo: "02", timeRange: "4-12s", durationSec: 8, camera: "中景", action: "上脸推开", spokenText: "版本A卖点口播", overlayHint: "不卡粉" },
    ],
};

const VERSION_B: CommerceScriptVersion = {
    id: "v2",
    name: "版本 B 反差冲击",
    angle: "强反差开场",
    summary: "先抑后扬制造停留",
    durationSec: 28,
    shots: [
        { shotNo: "01", timeRange: "0-3s", durationSec: 3, camera: "大特写", action: "素颜叹气", spokenText: "版本B反差开场口播", overlayHint: "素颜自救" },
        { shotNo: "02", timeRange: "3-10s", durationSec: 7, camera: "推近", action: "上妆前后对比", spokenText: "版本B转化口播", overlayHint: "一整天不脱妆" },
    ],
};

const SCRIPT_PLAN: CommerceScriptPlan = {
    summary: "商品文档强调控油持妆、自然不卡粉与 59 元到手价。",
    oralScript: "油皮姐妹别划走，这瓶粉底液上脸哑光不卡粉，通勤一整天也不脱妆，现在下单只要 59 元。",
    strategySummary: "围绕通勤油皮痛点做多角度测试。",
    shootPrep: {
        scene: "窗边自然光梳妆台",
        outfit: "浅色针织开衫",
        lighting: "45 度柔光补光",
        cameraParams: "4K 30fps 主摄 1x",
        audioNote: "领夹麦近距离收音",
        props: ["粉底液正装", "定妆喷雾", "吸油纸"],
    },
    complianceTips: ["避免使用「最持妆」「根治」等绝对化用语"],
    publishCopies: ["油皮通勤底妆救星", "12 小时持妆实测", "上脸哑光不卡粉", "59 元到手太划算", "通勤党闭眼入"],
    topics: { required: ["#油皮底妆"], optional: ["#粉底液测评", "#通勤妆容"] },
    versions: [VERSION_A, VERSION_B],
};

describe("路由注册与侧栏入口", () => {
    test("注册 /studio/commerce 与 /studio/commerce/:projectId 懒加载路由并可匹配", () => {
        expect(CREATIVE_COMMERCE_PATHS).toEqual({
            list: "/studio/commerce",
            detail: "/studio/commerce/:projectId",
        });
        expect(creativeCommerceRoutes.map((route) => route.path)).toEqual([
            "/studio/commerce",
            "/studio/commerce/:projectId",
        ]);
        const listMatches = matchRoutes(creativeCommerceRoutes, "/studio/commerce");
        expect(listMatches?.[0]?.route.path).toBe("/studio/commerce");
        const detailMatches = matchRoutes(creativeCommerceRoutes, "/studio/commerce/proj-42");
        expect(detailMatches?.[0]?.route.path).toBe("/studio/commerce/:projectId");
        expect(detailMatches?.[0]?.params.projectId).toBe("proj-42");
        expect(() => preloadWorkspaceRoute("/studio/commerce")).not.toThrow();
        expect(() => preloadWorkspaceRoute("/studio/commerce/proj-42")).not.toThrow();
    });

    test("创作预览模式的一键创作分组置顶展示「带货项目」", () => {
        setWorkspaceCapabilitySnapshot({
            contractVersion: 1,
            profile: "web",
            creativePreview: true,
            capabilities: { localAssets: false, providerCalls: false },
        });
        try {
            const { groups } = buildWorkspaceNavGroups({ pluginCenterEnabled: false }, false);
            const createGroup = groups.find((group) => group.heading === "一键创作");
            expect(createGroup?.items[0]).toMatchObject({
                id: "studio-commerce",
                title: "带货项目",
                to: "/studio/commerce",
            });
        } finally {
            resetWorkspaceMode();
        }
    });
});

describe("四阶段带货工作台 API 流程", () => {
    test("创建、建档、脚本、钩子候选、对齐与渲染的完整串联", async () => {
        const calls: Array<Record<string, unknown>> = [];
        let stored: CommerceProject = makeProject({ id: "p-flow", title: "初始项目" });

        apiClient.request = (async (config: Record<string, unknown>) => {
            calls.push(config);
            const url = String(config.url ?? "");
            const method = String(config.method ?? "get").toLowerCase();
            const data = (config.data ?? {}) as Record<string, unknown>;
            const ok = (payload: unknown) => ({ data: { code: 0, data: payload, msg: "ok" }, status: 200, headers: {} });

            if (url === "/commerce/projects" && method === "post") {
                stored = makeProject({ id: "p-flow", title: String(data.title ?? "") });
                return ok(stored);
            }
            if (url === "/commerce/projects" && method === "get") {
                const summary: CommerceProjectSummary = {
                    id: stored.id,
                    title: stored.title,
                    status: stored.status,
                    productTitle: stored.goods?.title ?? "",
                    coverResourceId: stored.goods?.importedImageResourceIds?.[0] ?? "",
                    outputCount: stored.outputs.length,
                    updatedAt: stored.updatedAt,
                };
                return ok({ projects: [summary] });
            }
            if (url === "/commerce/projects/p-flow" && method === "get") return ok(stored);
            if (url === "/commerce/projects/p-flow" && method === "delete") return ok({ deleted: true });
            if (url === "/commerce/projects/p-flow" && method === "put") {
                stored = { ...stored, ...(data as Partial<CommerceProject>) };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/parse-goods") {
                stored = { ...stored, goods: makePersistedGoods() };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/fetch-feishu") {
                stored = { ...stored, feishuUrl: String(data.url ?? ""), briefText: "飞书沟通文档正文：突出控油持妆与 59 元到手价。" };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/generate-plan") {
                stored = { ...stored, scriptPlan: SCRIPT_PLAN };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/select-version") {
                const version = SCRIPT_PLAN.versions.find((item) => item.id === data.versionId);
                stored = {
                    ...stored,
                    selectedVersionId: String(data.versionId ?? ""),
                    status: "storyboard",
                    storyboard: version
                        ? version.shots.map((shot, index) =>
                              makeShot({
                                  id: `shot-${index + 1}`,
                                  section: index === 0 ? "hook" : "proof",
                                  order: index + 1,
                                  label: shot.shotNo,
                                  spokenText: shot.spokenText,
                                  overlayText: shot.overlayHint,
                                  durationSec: shot.durationSec,
                                  slotType: "ai_generated",
                              }),
                          )
                        : [],
                };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/suggest-hooks") {
                const shotId = String(data.shotId ?? "");
                stored = {
                    ...stored,
                    storyboard: stored.storyboard.map((shot) =>
                        shot.id === shotId
                            ? {
                                  ...shot,
                                  aiSuggestions: [
                                      {
                                          id: "sug-anime",
                                          style: "anime",
                                          styleLabel: "动漫风",
                                          title: "动漫风成分爆珠",
                                          reason: "吸睛",
                                          mediaKind: "video",
                                          prompt: "动漫风格展示粉底液控油微粒",
                                          durationSec: 4,
                                      },
                                  ],
                              }
                            : shot,
                    ),
                };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/generate-slot") {
                const shotId = String(data.shotId ?? "");
                stored = {
                    ...stored,
                    storyboard: stored.storyboard.map((shot) =>
                        shot.id === shotId
                            ? {
                                  ...shot,
                                  slotType: "ai_generated",
                                  candidates: [
                                      {
                                          id: "cand-1",
                                          taskId: "task-1",
                                          resourceId: "res-hook-a",
                                          mediaKind: "video",
                                          style: "anime",
                                          label: "动漫风钩子 A",
                                          status: "queued",
                                          selected: false,
                                      },
                                  ],
                              }
                            : shot,
                    ),
                };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/sync-slots") {
                stored = {
                    ...stored,
                    storyboard: stored.storyboard.map((shot) => ({
                        ...shot,
                        candidates: shot.candidates.map((candidate) =>
                            candidate.id === "cand-1"
                                ? {
                                      ...candidate,
                                      status: "succeeded",
                                      resourceId: "res-hook-a",
                                      selected: true,
                                  }
                                : candidate,
                        ),
                        selectedAssetId: shot.candidates.some((candidate) => candidate.id === "cand-1") ? "res-hook-a" : shot.selectedAssetId,
                    })),
                };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/analyze-raw") {
                stored = {
                    ...stored,
                    rawVideoIds: data.rawVideoIds as string[],
                    edl: makeEDL({
                        items: [
                            {
                                id: "item-1",
                                shotId: "shot-1",
                                section: "hook",
                                kind: "ai_clip",
                                sourceResourceId: "res-hook-a",
                                startMs: 0,
                                endMs: 4000,
                                speed: 1,
                                enabled: true,
                                spokenText: "版本B反差开场口播",
                                overlayText: "素颜自救",
                                pipResourceId: "",
                                pipPosition: "",
                            },
                        ],
                        removedSegments: [
                            { sourceResourceId: "raw-1", startMs: 0, endMs: 800, reason: "breath", text: "嗯" },
                            { sourceResourceId: "raw-1", startMs: 4000, endMs: 5200, reason: "ng", text: "卡壳" },
                        ],
                        subtitles: [{ startMs: 0, endMs: 3000, text: "素颜自救", highlight: true }],
                    }),
                };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/storyboard" && method === "put") {
                stored = { ...stored, storyboard: data.storyboard as CommerceStoryboardShot[] };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/edl" && method === "put") {
                stored = { ...stored, edl: data.edl as CommerceEDL };
                return ok(stored);
            }
            if (url === "/commerce/projects/p-flow/render" && method === "post") {
                const hookIds = (data.hookCandidateIds as string[] | undefined) ?? [];
                const variants = hookIds.length > 0 ? hookIds : ["default"];
                stored = {
                    ...stored,
                    outputs: variants.map((hookId, index) => ({
                        id: `out-${index + 1}`,
                        variantLabel: hookIds.length > 0 ? `钩子版 ${hookId}` : "默认成片",
                        hookCandidateId: hookIds.length > 0 ? hookId : "",
                        resourceId: `res-out-${index + 1}`,
                        durationMs: 4000,
                        width: 1080,
                        height: 1920,
                        burnedSubs: true,
                        createdAt: "2026-12-17T09:00:00Z",
                    })),
                };
                return ok(stored);
            }
            throw new Error(`unexpected request ${method} ${url}`);
        }) as typeof apiClient.request;

        const created = await createCommerceProjectFromTitle("粉底液带货");
        expect(created.id).toBe("p-flow");
        const summaryList = await fetchCommerceProjectList();
        expect(summaryList.projects).toHaveLength(1);

        const renamed = await renameCommerceProject("p-flow", "控油粉底液带货");
        expect(renamed.title).toBe("控油粉底液带货");

        const parsed = await parseGoodsForProject("p-flow", "复制打开抖音 https://v.douyin.com/abc/");
        expect(parsed.goods?.title).toBe("轻透控油持妆粉底液 30ml");
        expect(parsed.goods?.importedImageResourceIds).toEqual(["img-1", "img-2"]);

        const fetchedDoc = await importFeishuDocForProject("p-flow", "https://demo.feishu.cn/docx/abc");
        expect(fetchedDoc.briefText).toContain("飞书沟通文档正文");

        const archived = await saveBriefArchiveForProject("p-flow", {
            briefText: fetchedDoc.briefText,
            profile: {
                productName: "控油粉底液",
                targetAudience: "通勤油皮女生",
                coreSellingPoints: ["12 小时持妆"],
                promoMechanism: "到手价 59 元",
                creatorPersona: "真实测评姐姐",
                avoidWords: ["最", "根治"],
            },
        });
        expect(archived.profile?.promoMechanism).toBe("到手价 59 元");

        const planned = await generatePlanForProject("p-flow", "突出夏季通勤");
        expect(planned.scriptPlan?.versions).toHaveLength(2);

        const selected = await selectScriptVersionForProject("p-flow", "v2");
        expect(selected.selectedVersionId).toBe("v2");
        expect(selected.storyboard).toHaveLength(2);

        const savedBoard = await saveStoryboardForProject("p-flow", selected.storyboard);
        expect(savedBoard.storyboard[0]).toMatchObject({ section: "hook", slotType: "ai_generated" });

        const withSuggestions = await suggestHooksForShot("p-flow", "shot-1");
        expect(withSuggestions.storyboard[0].aiSuggestions[0]).toMatchObject({ style: "anime", mediaKind: "video" });

        const generated = await generateSlotAssetForShot("p-flow", {
            shotId: "shot-1",
            style: "anime",
            label: "动漫风",
            mediaKind: "video",
            prompt: "动漫风展示控油",
            durationSec: 4,
        });
        expect(generated.storyboard[0].candidates[0]).toMatchObject({ id: "cand-1", status: "queued" });

        const synced = await syncSlotTasksForProject("p-flow");
        expect(synced.storyboard[0].candidates[0]).toMatchObject({ status: "succeeded", resourceId: "res-hook-a" });
        expect(hasPendingSlotCandidates(synced.storyboard)).toBe(false);

        const analyzed = await analyzeRawVideosForProject("p-flow", ["raw-1"]);
        expect(analyzed.edl?.items).toHaveLength(1);
        expect(summarizeEDLStats(analyzed.edl)).toMatchObject({
            keptClipCount: 1,
            removedSegmentCount: 2,
            removedSavedSec: 2,
            aiHookCount: 1,
        });

        const savedEDL = await saveEDLForProject("p-flow", analyzed.edl as CommerceEDL);
        expect(savedEDL.edl?.items[0].overlayText).toBe("素颜自救");

        const rendered = await renderOutputsForProject("p-flow", { hookCandidateIds: ["cand-1"] });
        expect(rendered.outputs).toHaveLength(1);
        expect(rendered.outputs[0]).toMatchObject({ variantLabel: "钩子版 cand-1", burnedSubs: true });

        const detail = await fetchCommerceProjectDetail("p-flow");
        expect(detail.outputs).toHaveLength(1);

        const deleted = await deleteCommerceProjectById("p-flow");
        expect(deleted).toEqual({ deleted: true });

        expect(calls.map((call) => [String(call.method).toLowerCase(), String(call.url)])).toEqual([
            ["post", "/commerce/projects"],
            ["get", "/commerce/projects"],
            ["put", "/commerce/projects/p-flow"],
            ["post", "/commerce/projects/p-flow/parse-goods"],
            ["post", "/commerce/projects/p-flow/fetch-feishu"],
            ["put", "/commerce/projects/p-flow"],
            ["post", "/commerce/projects/p-flow/generate-plan"],
            ["post", "/commerce/projects/p-flow/select-version"],
            ["put", "/commerce/projects/p-flow/storyboard"],
            ["post", "/commerce/projects/p-flow/suggest-hooks"],
            ["post", "/commerce/projects/p-flow/generate-slot"],
            ["post", "/commerce/projects/p-flow/sync-slots"],
            ["post", "/commerce/projects/p-flow/analyze-raw"],
            ["put", "/commerce/projects/p-flow/edl"],
            ["post", "/commerce/projects/p-flow/render"],
            ["get", "/commerce/projects/p-flow"],
            ["delete", "/commerce/projects/p-flow"],
        ]);
        expect(calls[10].data).toMatchObject({ shotId: "shot-1", style: "anime", mediaKind: "video" });
        expect(calls[14].data).toEqual({ hookCandidateIds: ["cand-1"] });
    });

    afterEach(() => {
        apiClient.request = originalRequest;
    });

    test("飞书权限失败给出开启公开访问或粘贴正文的引导", () => {
        const authText = feishuFetchErrorText(new ApiError("forbidden", { reason: "feishu_auth_required", status: 403 }));
        expect(authText).toContain("互联网获得链接的人可阅读");
        expect(authText).toContain("粘贴");
        expect(feishuFetchErrorText(new Error("网络错误"))).toBe("网络错误");
    });
});

describe("阶段数据推导与交互状态", () => {
    test("按项目数据推导初始阶段，并识别各阶段完成度", () => {
        expect(deriveCommerceStage(makeProject())).toBe(1);
        expect(deriveCommerceStage(makeProject({ scriptPlan: SCRIPT_PLAN }))).toBe(2);
        expect(deriveCommerceStage(makeProject({ selectedVersionId: "v2", storyboard: [makeShot({ id: "s1", section: "hook" })] }))).toBe(3);
        expect(deriveCommerceStage(makeProject({ rawVideoIds: ["raw-1"] }))).toBe(4);
        expect(deriveCommerceStage(makeProject({ outputs: [] }))).toBe(1);
    });

    test("版本切换与提词器数据复用同一份脚本分镜", () => {
        const selected = resolveSelectedScriptVersion(SCRIPT_PLAN, "v2");
        expect(selected?.id).toBe("v2");
        const fallback = resolveSelectedScriptVersion(SCRIPT_PLAN, "missing");
        expect(fallback?.id).toBe("v1");
        expect(resolveSelectedScriptVersion(null, "v1")).toBeNull();

        const teleprompter = buildVersionTeleprompterScript(VERSION_B);
        expect(teleprompter.segments.map((segment) => segment.shotNo)).toEqual(["01", "02"]);
        expect(teleprompter.segments.map((segment) => segment.spokenText)).toEqual([
            "版本B反差开场口播",
            "版本B转化口播",
        ]);
        expect(teleprompter.totalDurationSec).toBe(10);
        expect(teleprompter.fullSpokenText).toContain("版本B转化口播");

        const markdown = buildScriptMarkdown(SCRIPT_PLAN, VERSION_B);
        expect(markdown).toContain("# 版本 B 反差冲击");
        expect(markdown).toContain("版本B反差开场口播");
        expect(markdown).toContain("窗边自然光梳妆台");
        expect(markdown).toContain("避免使用「最持妆」「根治」等绝对化用语");
        expect(markdown).toContain("## 文档总结");
        expect(markdown).toContain("油皮姐妹别划走");
        expect(markdown).toContain("## 发布文案");
        expect(markdown).toContain("油皮通勤底妆救星");
        expect(markdown).toContain("必带：#油皮底妆");

        const plain = buildScriptPlainText(SCRIPT_PLAN, VERSION_B);
        expect(plain).toContain("【一段式口播稿】");
        expect(plain).toContain("油皮姐妹别划走");
        expect(plain).toContain("【发布文案】");
        expect(plain).toContain("5. 通勤党闭眼入");
        expect(plain).toContain("必带：#油皮底妆");
        expect(plain).not.toContain("## ");
    });

    test("镜头排序、钩子候选收集与合并同步保留本地编辑", () => {
        const baseShots: CommerceStoryboardShot[] = [
            makeShot({ id: "s2", section: "hook", order: 2, spokenText: "第二镜" }),
            makeShot({ id: "s1", section: "hook", order: 1, spokenText: "第一镜" }),
            makeShot({ id: "s3", section: "cta", order: 3 }),
        ];
        const moved = moveStoryboardShot(baseShots, "s2", "up");
        expect(moved.map((shot) => shot.id).slice(0, 2)).toEqual(["s2", "s1"]);

        const hookShots: CommerceStoryboardShot[] = [
            makeShot({
                id: "s1",
                section: "hook",
                slotType: "ai_generated",
                candidates: [
                    { id: "c1", taskId: "t1", resourceId: "r1", mediaKind: "video", style: "anime", label: "A", status: "succeeded", selected: false },
                    { id: "c2", taskId: "t2", resourceId: "r2", mediaKind: "image", style: "promo_hook", label: "B", status: "succeeded", selected: false },
                    { id: "c3", taskId: "t3", resourceId: "r3", mediaKind: "video", style: "live_contrast", label: "C", status: "failed", selected: false },
                ],
            }),
            makeShot({
                id: "s2",
                section: "proof",
                candidates: [{ id: "c4", taskId: "t4", resourceId: "r4", mediaKind: "image", style: "3d_visual", label: "D", status: "succeeded", selected: false }],
            }),
        ];
        expect(collectHookCandidates(hookShots).map((entry) => entry.candidate.id)).toEqual(["c1", "c2"]);

        const runningShot = makeShot({
            id: "s1",
            section: "hook",
            candidates: [{ id: "c5", taskId: "t5", resourceId: "", mediaKind: "video", style: "anime", label: "运行中", status: "running", selected: false }],
        });
        expect(hasPendingSlotCandidates([runningShot])).toBe(true);

        const selected = selectSlotCandidate(hookShots[0], hookShots[0].candidates[1]);
        expect(selected.selectedAssetId).toBe("r2");
        expect(selected.candidates.find((candidate) => candidate.id === "c2")?.selected).toBe(true);

        const localEdited = [{ ...selected, spokenText: "本地未保存口播", overlayText: "本地花字" }];
        const serverShot = {
            ...selected,
            spokenText: "服务端口播",
            candidates: selected.candidates.map((candidate) => ({ ...candidate, selected: false })),
            selectedAssetId: "",
        };
        const merged = mergeServerSlotAssets(localEdited, [serverShot]);
        expect(merged[0].spokenText).toBe("本地未保存口播");
        expect(merged[0].overlayText).toBe("本地花字");
        expect(merged[0].selectedAssetId).toBe("r2");
        expect(merged[0].candidates.find((candidate) => candidate.id === "c2")?.selected).toBe(true);
    });

    test("EDL 局部编辑更新统计（启用、倍速、花字）", () => {
        const edl = makeEDL({
            items: [
                {
                    id: "i1",
                    shotId: "s1",
                    section: "hook",
                    kind: "ai_clip",
                    sourceResourceId: "res-1",
                    startMs: 0,
                    endMs: 4000,
                    speed: 1,
                    enabled: true,
                    spokenText: "开场",
                    overlayText: "旧花字",
                    pipResourceId: "",
                    pipPosition: "",
                },
            ],
        });
        const edited = updateEDLItem(edl, "i1", { overlayText: "新花字", speed: 2 });
        expect(edited.items[0]).toMatchObject({ overlayText: "新花字", speed: 2 });
        expect(summarizeEDLStats(edited).totalDurationSec).toBe(2);

        const disabled = updateEDLItem(edited, "i1", { enabled: false });
        expect(summarizeEDLStats(disabled).keptClipCount).toBe(0);
    });
});

describe("四阶段界面渲染", () => {
    test("阶段 1 展示商品解析结果、飞书文档与 Brief 档案字段", () => {
        const project = makeProject({
            goods: makePersistedGoods(),
            briefText: "品牌要求突出 59 元到手价。",
            profile: {
                productName: "控油粉底液",
                targetAudience: "通勤油皮女生",
                coreSellingPoints: ["12 小时持妆", "不卡粉"],
                promoMechanism: "到手价 59 元",
                creatorPersona: "真实测评姐姐",
                avoidWords: ["最", "根治"],
            },
        });
        const html = renderWithRouter(createElement(CommerceStageInput, { project, onProjectChange: () => {}, onNext: () => {} }));
        expect(html).toContain("一键解析商品信息");
        expect(html).toContain("一键抓取公开飞书文档");
        expect(html).toContain("轻透控油持妆粉底液 30ml");
        expect(html).toContain("¥59");
        expect(html).toContain("自然色 30ml");
        expect(html).toContain("支持7天无理由");
        expect(html).toContain("部分解析");
        expect(html).toContain("/resources/img-1/file");
        expect(html).toContain("目标人群");
        expect(html).toContain("保存档案");
        expect(html).toContain("下一步：AI 生成脚本矩阵与拍摄指引");
    });

    test("阶段 2 展示选定版本分镜表、合规提示与提词器入口", () => {
        const project = makeProject({ scriptPlan: SCRIPT_PLAN, selectedVersionId: "v2" });
        const html = renderWithRouter(createElement(CommerceStageScript, { project, onProjectChange: () => {}, onNext: () => {} }));
        expect(html).toContain("版本 B 反差冲击");
        expect(html).toContain("版本B反差开场口播");
        expect(html).toContain("版本B转化口播");
        expect(html).not.toContain("版本A首镜口播");
        expect(html).toContain("投流审核合规避坑提示");
        expect(html).toContain("拍摄前期筹备清单");
        expect(html).toContain("窗边自然光梳妆台");
        expect(html).toContain("复制打印版脚本");
        expect(html).toContain("打开全屏提词器");
        expect(html).toContain("选定该版本并进入镜头编排");
        expect(html).toContain("文档摘要");
        expect(html).toContain("一段式口播稿");
        expect(html).toContain("油皮姐妹别划走");
        expect(html).toContain("发布文案与话题");
        expect(html).toContain("油皮通勤底妆救星");
        expect(html).toContain("#油皮底妆");
        expect(html).toContain("一键复制全文");
        expect(html).toContain("导出 TXT");
        expect(html).toContain("导出 Markdown");
    });

    test("阶段 3 展示四段分组、AI 钩子建议与候选素材托盘状态", () => {
        const project = makeProject({
            goods: makePersistedGoods(),
            storyboard: [
                makeShot({
                    id: "shot-hook",
                    section: "hook",
                    order: 1,
                    label: "反差开场",
                    slotType: "ai_generated",
                    spokenText: "油皮姐妹别划走",
                    aiSuggestions: [
                        {
                            id: "sug-1",
                            style: "anime",
                            styleLabel: "动漫风",
                            title: "动漫风成分可视化",
                            reason: "用夸张画面 3 秒抓停留",
                            mediaKind: "video",
                            prompt: "动漫风格展示控油微粒",
                            durationSec: 4,
                        },
                    ],
                    candidates: [
                        { id: "cand-ok", taskId: "t1", resourceId: "res-ok", mediaKind: "video", style: "anime", label: "动漫风钩子 A", status: "succeeded", selected: true },
                        { id: "cand-run", taskId: "t2", resourceId: "", mediaKind: "image", style: "3d_visual", label: "3D 钩子 B", status: "running", selected: false },
                    ],
                    selectedAssetId: "res-ok",
                }),
            ],
        });
        const html = renderWithRouter(createElement(CommerceStageStoryboard, { project, onProjectChange: () => {}, onNext: () => {} }));
        expect(html).toContain("开头钩子 Hook");
        expect(html).toContain("产品引入 Intro");
        expect(html).toContain("实测背书 Proof");
        expect(html).toContain("促销收口 CTA");
        expect(html).toContain("动漫风成分可视化");
        expect(html).toContain("用夸张画面 3 秒抓停留");
        expect(html).toContain("动漫风格展示控油微粒");
        expect(html).toContain("用 AI 生成该镜头");
        expect(html).toContain("动漫风钩子 A");
        expect(html).toContain("生成中…");
        expect(html).toContain("当前选用");
        expect(html).toContain("每 4 秒自动同步最新进度");
        expect(html).toContain("保存编排");
        expect(html).toContain("编排就绪，下一步上传口播原片");
    });

    test("阶段 4 展示原片列表、EDL 统计与剪辑项、批量测流及成片交付", () => {
        const edl = makeEDL({
            items: [
                {
                    id: "item-1",
                    shotId: "shot-hook",
                    section: "hook",
                    kind: "ai_clip",
                    sourceResourceId: "res-ok",
                    startMs: 0,
                    endMs: 4000,
                    speed: 1,
                    enabled: true,
                    spokenText: "油皮姐妹别划走",
                    overlayText: "素颜自救",
                    pipResourceId: "img-1",
                    pipPosition: "top-right",
                },
                {
                    id: "item-2",
                    shotId: "shot-proof",
                    section: "proof",
                    kind: "live_clip",
                    sourceResourceId: "raw-1",
                    startMs: 2000,
                    endMs: 6000,
                    speed: 1.25,
                    enabled: true,
                    spokenText: "上脸一整天不脱妆",
                    overlayText: "持妆 12h",
                    pipResourceId: "",
                    pipPosition: "",
                },
            ],
            removedSegments: [
                { sourceResourceId: "raw-1", startMs: 0, endMs: 800, reason: "breath", text: "嗯" },
                { sourceResourceId: "raw-1", startMs: 6000, endMs: 7200, reason: "ng", text: "卡壳重来" },
            ],
            subtitles: [
                { startMs: 0, endMs: 3000, text: "素颜自救", highlight: true },
                { startMs: 3000, endMs: 6000, text: "持妆 12h", highlight: false },
            ],
        });
        const project = makeProject({
            title: "控油粉底液带货",
            rawVideoIds: ["raw-1"],
            edl,
            outputs: [
                {
                    id: "out-1",
                    variantLabel: "动漫风钩子 A 版",
                    hookCandidateId: "cand-ok",
                    resourceId: "res-out-1",
                    durationMs: 5400,
                    width: 1080,
                    height: 1920,
                    burnedSubs: true,
                    createdAt: "2026-12-17T09:30:00Z",
                },
            ],
            storyboard: [
                makeShot({
                    id: "shot-hook",
                    section: "hook",
                    label: "反差开场",
                    productImageResourceId: "img-1",
                    candidates: [
                        { id: "cand-ok", taskId: "t1", resourceId: "res-ok", mediaKind: "video", style: "anime", label: "动漫风钩子 A", status: "succeeded", selected: true },
                        { id: "cand-b", taskId: "t2", resourceId: "res-b", mediaKind: "video", style: "promo_hook", label: "强促销钩子 B", status: "succeeded", selected: false },
                    ],
                    selectedAssetId: "res-ok",
                }),
                makeShot({ id: "shot-proof", section: "proof", label: "上脸实测", order: 2 }),
            ],
        });
        const html = renderWithRouter(
            createElement(CommerceStageAutoEdit, {
                project,
                onProjectChange: () => {},
                capabilities: {
                    tikhubConfigured: true,
                    justoneConfigured: false,
                    asrConfigured: false,
                    asrModel: "",
                    ffmpeg: true,
                    visionConfigured: true,
                    videoModelConfigured: true,
                    imageModelConfigured: true,
                },
            }),
        );
        expect(html).toContain("尚未配置语音转写模型");
        expect(html).toContain("AI 去气口对齐编排");
        expect(html).toContain("已关联原片（1）");
        expect(html).toContain("预估成片时长");
        expect(html).toContain("保留片段");
        expect(html).toContain("自动剔除气口 / NG");
        expect(html).toContain("已自动剔除的气口 / NG 片段（2）");
        expect(html).toContain("开头钩子 · 反差开场");
        expect(html).toContain("AI 钩子");
        expect(html).toContain("实拍精剪");
        expect(html).toContain("素颜自救");
        expect(html).toContain("保存剪辑方案");
        expect(html).toContain("一键渲染成片");
        expect(html).toContain("批量换钩子测流");
        expect(html).toContain("强促销钩子 B");
        expect(html).toContain("批量换钩子出多版成片");
        expect(html).toContain("动漫风钩子 A 版");
        expect(html).toContain("已烧录字幕");
        expect(html).toContain("下载 MP4");
        expect(html).toContain("下载 .srt");
        expect(html).toContain("导出多轨时间线 JSON");
        expect(html).toContain("前往画布精修");
    });

    test("阶段 4 无 EDL 时展示清晰空态且不出现批量测流按钮", () => {
        const project = makeProject({
            storyboard: [
                makeShot({
                    id: "shot-hook",
                    section: "hook",
                    candidates: [
                        { id: "c1", taskId: "t1", resourceId: "r1", mediaKind: "video", style: "anime", label: "A", status: "succeeded", selected: false },
                        { id: "c2", taskId: "t2", resourceId: "r2", mediaKind: "video", style: "promo_hook", label: "B", status: "succeeded", selected: false },
                    ],
                }),
            ],
        });
        const html = renderWithRouter(createElement(CommerceStageAutoEdit, { project, onProjectChange: () => {} }));
        expect(html).toContain("尚未关联口播原片");
        expect(html).toContain("尚未渲染成片");
        expect(html).not.toContain("批量换钩子测流");
        expect(html).not.toContain("保存剪辑方案");
    });
});
