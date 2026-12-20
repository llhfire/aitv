import { describe, expect, test } from "bun:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";

import { CommercePlanEditor } from "../src/pages/creative/commerce-plan-editor";
import {
    addVersionShot,
    ensureVersionEditingShape,
    planVersionStats,
    removeVersionShot,
    replacePlanVersion,
    updateVersionAIInsertion,
    updateVersionShot,
    updateVersionSlot,
    versionValidationError,
} from "../src/pages/creative/commerce-plan-editing";
import { CommercePlanTimeline } from "../src/pages/creative/commerce-plan-timeline";
import { CommerceStageScript } from "../src/pages/creative/commerce-stage-script";
import { buildCommerceShareUrl } from "../src/pages/creative/commerce-workbench-actions";
import {
    buildScriptMarkdown,
    versionAIInsertions,
    versionOralScript,
    versionVideoSlots,
} from "../src/pages/creative/commerce-workbench-shared";
import type { CommerceProject, CommerceScriptPlan, CommerceScriptVersion } from "../src/services/api/creative-commerce";

function richVersion(): CommerceScriptVersion {
    return {
        id: "v1",
        name: "反差实测方案",
        angle: "强反差开场",
        summary: "先用 AI 反差钩子抓停留，再用实拍证明卖点",
        durationSec: 7,
        oralScript: "姐妹们先别划走！\n这瓶喷雾我实测了一周。",
        shots: [
            {
                shotNo: "01",
                timeRange: "00:00-00:03",
                durationSec: 3,
                camera: "大特写",
                action: "AI 反差开场：素颜皱眉到喷完清爽",
                spokenText: "姐妹们先别划走！",
                overlayHint: "反差开场",
                section: "hook",
                slotType: "ai_generated",
                aiStyle: "live_contrast",
                aiPrompt: "竖屏 9:16，真人宝妈强反差开场画面",
            },
            {
                shotNo: "02",
                timeRange: "00:03-00:07",
                durationSec: 4,
                camera: "中景",
                action: "达人实拍展示产品并引导下单",
                spokenText: "这瓶喷雾我实测了一周。",
                overlayHint: "点击下方链接",
                section: "cta",
                slotType: "live_action",
            },
        ],
        videoSlots: [
            {
                id: "slot-1",
                order: 1,
                shotNo: "01",
                section: "hook",
                startSec: 0,
                endSec: 3,
                timeRange: "00:00-00:03",
                durationSec: 3,
                slotType: "ai_generated",
                title: "AI 反差开场",
                description: "AI 生成素颜到清爽的反差画面",
                spokenText: "姐妹们先别划走！",
                overlayText: "反差开场",
                mediaKind: "video",
                aiStyle: "live_contrast",
                aiPrompt: "竖屏 9:16，真人宝妈强反差开场画面",
            },
            {
                id: "slot-2",
                order: 2,
                shotNo: "02",
                section: "cta",
                startSec: 3,
                endSec: 7,
                timeRange: "00:03-00:07",
                durationSec: 4,
                slotType: "live_action",
                title: "实拍收口",
                description: "达人实拍展示产品并引导下单",
                spokenText: "这瓶喷雾我实测了一周。",
                overlayText: "点击下方链接",
                mediaKind: "",
                aiStyle: "",
                aiPrompt: "",
            },
        ],
        aiInsertions: [
            {
                id: "ai-slot-1",
                slotId: "slot-1",
                shotNo: "01",
                position: "opening_hook",
                positionLabel: "开头钩子",
                style: "live_contrast",
                styleLabel: "真人反差对比",
                title: "AI 反差开场",
                reason: "前 3 秒抓停留",
                prompt: "竖屏 9:16，真人宝妈强反差开场画面",
                mediaKind: "video",
                durationSec: 3,
            },
        ],
    };
}

function richPlan(): CommerceScriptPlan {
    return {
        briefDigest: {
            brandName: "贝可食",
            productName: "消毒喷雾",
            productLink: "https://v.douyin.com/example/",
            requiredSellingPoints: ["经口无毒", "无色无味"],
            optionalSellingPoints: ["免洗"],
            mustShootShots: ["手持产品对镜展示"],
            directions: ["真实宝妈口吻"],
            publishNotes: ["挂车短视频"],
            formatSpecs: ["9:16 竖屏"],
            complianceRules: ["避免绝对化用语"],
        },
        strategySummary: "用 AI 反差钩子与实拍证明组合提高完播与转化。",
        shootPrep: {
            scene: "居家客厅",
            outfit: "浅色家居服",
            lighting: "自然光补光",
            cameraParams: "4K 30fps",
            audioNote: "领夹麦",
            props: ["消毒喷雾", "儿童玩具"],
        },
        complianceTips: ["避免绝对化用语"],
        versions: [
            richVersion(),
            {
                ...richVersion(),
                id: "v2",
                name: "痛点测评方案",
                angle: "宝妈痛点",
                summary: "从带娃场景切入",
                shots: [{ shotNo: "01", timeRange: "0-3s", durationSec: 3, camera: "近景", action: "展示玩具", spokenText: "版本二口播", overlayHint: "痛点" }],
                videoSlots: undefined,
                aiInsertions: undefined,
                oralScript: undefined,
            },
        ],
    };
}

function makeProject(plan: CommerceScriptPlan, selectedVersionId = "v1"): CommerceProject {
    return {
        id: "proj-1",
        title: "喷雾带货",
        status: "planned",
        shareText: "",
        productId: "goods-1",
        goods: null,
        feishuUrl: "",
        briefText: "",
        profile: null,
        scriptPlan: plan,
        selectedVersionId,
        storyboard: [],
        rawVideoIds: [],
        edl: null,
        outputs: [],
        createdAt: "2026-12-18T08:00:00Z",
        updatedAt: "2026-12-18T08:30:00Z",
    };
}

describe("带货方案槽位与编辑派生", () => {
    test("旧版无槽位脚本可派生时间轴、口播与 AI 植入", () => {
        const legacy: CommerceScriptVersion = {
            id: "legacy",
            name: "旧方案",
            angle: "测评",
            summary: "旧数据",
            durationSec: 7,
            shots: [
                { shotNo: "01", timeRange: "", durationSec: 3, camera: "近景", action: "真人开场", spokenText: "第一句", overlayHint: "开场", slotType: "ai_generated", aiPrompt: "AI 开场画面" },
                { shotNo: "02", timeRange: "", durationSec: 4, camera: "中景", action: "展示产品", spokenText: "第二句", overlayHint: "卖点" },
            ],
        };
        const slots = versionVideoSlots(legacy);
        expect(slots.map((slot) => slot.timeRange)).toEqual(["00:00-00:03", "00:03-00:07"]);
        expect(slots[0].slotType).toBe("ai_generated");
        expect(slots[0].aiPrompt).toBe("AI 开场画面");
        expect(slots[1].slotType).toBe("live_action");
        expect(versionOralScript(legacy)).toBe("第一句\n第二句");
        const insertions = versionAIInsertions(legacy);
        expect(insertions).toHaveLength(1);
        expect(insertions[0].slotId).toBe(slots[0].id);
        expect(insertions[0].position).toBe("opening_hook");
        expect(insertions[0].prompt).toBe("AI 开场画面");
    });

    test("切换槽位为 AI 会补齐植入并同步分镜，切回实拍会清理", () => {
        const shaped = ensureVersionEditingShape(richVersion());
        const toAI = updateVersionSlot(shaped, "slot-2", { slotType: "ai_generated" });
        expect(toAI.aiInsertions).toHaveLength(2);
        const created = toAI.aiInsertions.find((item) => item.slotId === "slot-2");
        expect(created).toBeDefined();
        expect(created?.prompt.length).toBeGreaterThan(0);
        expect(created?.mediaKind).toBe("video");
        expect(toAI.shots[1].slotType).toBe("ai_generated");
        expect(toAI.shots[1].aiPrompt).toBe(created?.prompt);

        const back = updateVersionSlot(toAI, "slot-2", { slotType: "live_action" });
        expect(back.aiInsertions).toHaveLength(1);
        expect(back.videoSlots[1].aiPrompt).toBe("");
        expect(back.shots[1].slotType).toBe("live_action");
        expect(back.shots[1].aiPrompt).toBe("");
    });

    test("编辑分镜时长、AI 植入与增删分镜会重算时间轴并同步两套脚本", () => {
        const shaped = ensureVersionEditingShape(richVersion());
        const longer = updateVersionShot(shaped, 1, { durationSec: 6, spokenText: "新的收口口播" });
        expect(longer.videoSlots[1].durationSec).toBe(6);
        expect(longer.videoSlots[1].timeRange).toBe("00:03-00:09");
        expect(longer.shots[1].timeRange).toBe("00:03-00:09");
        expect(longer.videoSlots[1].spokenText).toBe("新的收口口播");
        expect(longer.durationSec).toBe(9);

        const updatedAI = updateVersionAIInsertion(longer, "ai-slot-1", {
            prompt: "新的 AI 钩子提示词",
            style: "anime",
            durationSec: 4,
            position: "promo_hook",
        });
        expect(updatedAI.aiInsertions[0].prompt).toBe("新的 AI 钩子提示词");
        expect(updatedAI.aiInsertions[0].styleLabel).toBe("二次元动画");
        expect(updatedAI.aiInsertions[0].positionLabel).toBe("促销钩子");
        expect(updatedAI.videoSlots[0].aiPrompt).toBe("新的 AI 钩子提示词");
        expect(updatedAI.shots[0].aiPrompt).toBe("新的 AI 钩子提示词");
        expect(updatedAI.videoSlots[0].durationSec).toBe(4);
        expect(updatedAI.videoSlots[1].timeRange).toBe("00:04-00:10");
        expect(updatedAI.durationSec).toBe(10);

        const added = addVersionShot(updatedAI);
        expect(added.shots).toHaveLength(3);
        expect(added.videoSlots).toHaveLength(3);
        expect(added.videoSlots[2].timeRange).toBe("00:10-00:14");
        expect(planVersionStats(added)).toMatchObject({ shots: 3, slots: 3, ai: 1, durationSec: 14 });

        const removed = removeVersionShot(added, 0);
        expect(removed.shots).toHaveLength(2);
        expect(removed.videoSlots).toHaveLength(2);
        expect(removed.aiInsertions).toHaveLength(0);
        expect(removed.videoSlots[0].timeRange).toBe("00:00-00:06");
    });

    test("方案校验拦截缺失 AI 槽位与空提示词，完整方案通过", () => {
        const legacy: CommerceScriptVersion = {
            id: "legacy",
            name: "旧方案",
            angle: "",
            summary: "",
            durationSec: 3,
            oralScript: "口播",
            shots: [{ shotNo: "01", timeRange: "", durationSec: 3, camera: "近景", action: "展示", spokenText: "口播", overlayHint: "" }],
        };
        expect(versionValidationError(legacy)).toContain("AI");
        const broken = updateVersionAIInsertion(richVersion(), "ai-slot-1", { prompt: "" });
        expect(versionValidationError(broken)).toContain("提示词");
        expect(versionValidationError(richVersion())).toBeNull();
    });

    test("替换方案版本只更新目标版本，分享链接构造使用路径令牌", () => {
        const plan = richPlan();
        const changed = { ...richVersion(), name: "改后方案名" };
        const nextPlan = replacePlanVersion(plan, changed);
        expect(nextPlan.versions[0].name).toBe("改后方案名");
        expect(nextPlan.versions[1].name).toBe("痛点测评方案");
        expect(plan.versions[0].name).toBe("反差实测方案");

        const url = buildCommerceShareUrl("abcdef0123456789");
        expect(url).toContain("/s/commerce/abcdef0123456789");
    });

    test("打印版脚本包含口播、执行分镜、槽位时间轴与 AI 元素植入", () => {
        const markdown = buildScriptMarkdown(richPlan(), richVersion());
        expect(markdown).toContain("一、达人口播文案脚本");
        expect(markdown).toContain("姐妹们先别划走！");
        expect(markdown).toContain("二、达人拍摄视频执行脚本");
        expect(markdown).toContain("### 分镜安排");
        expect(markdown).toContain("### 槽位规划（时间轴）");
        expect(markdown).toContain("00:00-00:03｜镜号 01｜开头钩子｜AI 风格化生成｜AI 反差开场");
        expect(markdown).toContain("### AI 元素植入");
        expect(markdown).toContain("竖屏 9:16，真人宝妈强反差开场画面");
    });

    test("时间轴组件展示槽位、时长、AI 植入与提示词", () => {
        const html = renderToStaticMarkup(createElement(CommercePlanTimeline, { version: richVersion() }));
        expect(html).toContain("视频槽位时间轴");
        expect(html).toContain("00:00-00:03");
        expect(html).toContain("AI 反差开场");
        expect(html).toContain("开头钩子");
        expect(html).toContain("竖屏 9:16，真人宝妈强反差开场画面");
        expect(html).toContain("实拍收口");
        expect(html).toContain("共 2 个槽位");
    });

    test("编辑器与阶段二页面展示两套脚本、槽位时间轴、AI 植入及预览分享入口", () => {
        const plan = richPlan();
        const html = renderToStaticMarkup(
            createElement(
                MemoryRouter,
                { initialEntries: ["/studio/commerce"] },
                createElement(CommerceStageScript, {
                    project: makeProject(plan),
                    onProjectChange: () => {},
                    onNext: () => {},
                }),
            ),
        );
        expect(html).toContain("反差实测方案");
        expect(html).toContain("痛点测评方案");
        expect(html).toContain("脚本一 · 达人口播文案脚本");
        expect(html).toContain("脚本二 · 达人拍摄视频执行脚本");
        expect(html).toContain("分镜安排");
        expect(html).toContain("槽位规划（时间轴）");
        expect(html).toContain("AI 元素植入");
        expect(html).toContain("姐妹们先别划走！");
        expect(html).toContain("AI 反差开场");
        expect(html).toContain("竖屏 9:16，真人宝妈强反差开场画面");
        expect(html).toContain("保存方案修改");
        expect(html).toContain("预览方案");
        expect(html).toContain("分享方案给达人");
        expect(html).toContain("打开全屏提词器");
        expect(html).toContain("选定该版本并进入镜头编排");
        expect(html).not.toContain("版本二口播");

        const editorHtml = renderToStaticMarkup(
            createElement(CommercePlanEditor, {
                version: richVersion(),
                onChange: () => {},
            }),
        );
        expect(editorHtml).toContain("达人口播文案脚本");
        expect(editorHtml).toContain("这一段放什么视频");
        expect(editorHtml).toContain("植入位置");
        expect(editorHtml).toContain("AI 画面提示词");
    });
});
