import { describe, expect, it } from "bun:test";

import { CORE_STUDIOS, formatStepName } from "../src/components/creative/creative-studio-constants";
import { normalizeDramaScript, normalizeSkitPlan } from "../src/services/api/creative-oneclick";

describe("creative oneclick studios", () => {
    it("exposes all 4 independent studio entry routes", () => {
        expect(CORE_STUDIOS.map((s) => s.path)).toEqual([
            "/studio/marketing",
            "/studio/drama",
            "/studio/skit",
            "/studio/reference",
        ]);
        expect(new Set(CORE_STUDIOS.map((s) => s.navId)).size).toBe(4);
    });

    it("normalizes drama script characters, cast filtering, and segment duration bounds", () => {
        const parsed = normalizeDramaScript({
            title: "逆风翻盘",
            setting: "现代会议室",
            sceneImagePrompt: "明亮的玻璃会议室全景",
            characters: [
                { key: "lin", name: "林晓", appearance: "白衬衫", persona: "新人" },
            ],
            segments: [
                { scene: "中景", action: "掏出设备", dialogue: "看大屏", cast: ["lin", "ghost"], product: true, durationSec: 2 },
                { scene: "特写", action: "微笑", dialogue: "", cast: ["lin"], product: false, durationSec: 99 },
            ],
        });
        expect(parsed).not.toBeNull();
        expect(parsed?.title).toBe("逆风翻盘");
        expect(parsed?.segments[0]?.cast).toEqual(["lin"]);
        expect(parsed?.segments[0]?.durationSec).toBe(4);
        expect(parsed?.segments[1]?.durationSec).toBe(15);
    });

    it("normalizes skit plan and rejects empty payload", () => {
        expect(normalizeSkitPlan(null)).toBeNull();
        expect(normalizeSkitPlan({})).toBeNull();
        const plan = normalizeSkitPlan({
            idea: "猫咪脱毛大反转",
            productImagePrompt: "极简白底粘毛器",
            videoPrompt: "前3秒满身猫毛，反转一滚即净",
            caption: "养猫必备",
        });
        expect(plan).toEqual({
            idea: "猫咪脱毛大反转",
            productImagePrompt: "极简白底粘毛器",
            videoPrompt: "前3秒满身猫毛，反转一滚即净",
            caption: "养猫必备",
        });
    });

    it("formats drama dynamic step names cleanly", () => {
        expect(formatStepName("character-hero")).toBe("角色定妆（hero）");
        expect(formatStepName("shot-0")).toBe("分镜 1");
        expect(formatStepName("compose")).toBe("拼接成片");
    });
});
