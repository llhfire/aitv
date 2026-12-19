import type {
    CommerceAIInsertion,
    CommerceScriptPlan,
    CommerceScriptSection,
    CommerceScriptShot,
    CommerceScriptSlotType,
    CommerceScriptVersion,
    CommerceVideoSlot,
} from "@/services/api/creative-commerce";
import { formatHookStyleLabel } from "./commerce-timeline-bridge";
import {
    aiPositionLabel,
    buildAIInsertionFromSlot,
    commerceSectionMeta,
    defaultAIPositionForSection,
    defaultAIPromptForSlot,
    defaultAIStyleForSection,
    formatScriptTimeRange,
    normalizeMediaKindValue,
    normalizeScriptSectionValue,
    normalizeScriptSlotTypeValue,
    normalizeSlotDurationSec,
    versionAIInsertions,
    versionOralScript,
    versionVideoSlots,
} from "./commerce-workbench-shared";

export type EditableScriptVersion = CommerceScriptVersion & {
    oralScript: string;
    videoSlots: CommerceVideoSlot[];
    aiInsertions: CommerceAIInsertion[];
};

export type VersionSlotPatch = Partial<
    Omit<CommerceVideoSlot, "id" | "order" | "startSec" | "endSec" | "timeRange">
>;

export type VersionAIInsertionPatch = Partial<Omit<CommerceAIInsertion, "id" | "slotId">>;

function cloneShot(shot: CommerceScriptShot): CommerceScriptShot {
    return { ...shot };
}

function cloneSlot(slot: CommerceVideoSlot): CommerceVideoSlot {
    return { ...slot };
}

function cloneInsertion(insertion: CommerceAIInsertion): CommerceAIInsertion {
    return { ...insertion };
}

export function cloneScriptVersion(version: CommerceScriptVersion): CommerceScriptVersion {
    return {
        ...version,
        shots: (version.shots ?? []).map(cloneShot),
        videoSlots: (version.videoSlots ?? []).map(cloneSlot),
        aiInsertions: (version.aiInsertions ?? []).map(cloneInsertion),
    };
}

export function cloneScriptPlan(plan: CommerceScriptPlan): CommerceScriptPlan {
    return {
        ...plan,
        briefDigest: plan.briefDigest
            ? {
                  ...plan.briefDigest,
                  requiredSellingPoints: [...(plan.briefDigest.requiredSellingPoints ?? [])],
                  optionalSellingPoints: [...(plan.briefDigest.optionalSellingPoints ?? [])],
                  mustShootShots: [...(plan.briefDigest.mustShootShots ?? [])],
                  directions: [...(plan.briefDigest.directions ?? [])],
                  publishNotes: [...(plan.briefDigest.publishNotes ?? [])],
                  formatSpecs: [...(plan.briefDigest.formatSpecs ?? [])],
                  complianceRules: [...(plan.briefDigest.complianceRules ?? [])],
              }
            : plan.briefDigest,
        shootPrep: {
            ...plan.shootPrep,
            props: [...(plan.shootPrep?.props ?? [])],
        },
        complianceTips: [...(plan.complianceTips ?? [])],
        versions: (plan.versions ?? []).map(cloneScriptVersion),
    };
}

export function recomputeVideoSlotTimeline(slots: CommerceVideoSlot[]): CommerceVideoSlot[] {
    let cursor = 0;
    return slots.map((slot, index) => {
        const duration = normalizeSlotDurationSec(slot.durationSec);
        const startSec = cursor;
        cursor += duration;
        return {
            ...slot,
            order: index + 1,
            startSec,
            endSec: cursor,
            durationSec: duration,
            timeRange: formatScriptTimeRange(startSec, duration),
        };
    });
}

function resolveShotIndex(shots: CommerceScriptShot[], shotNo: string, slotIndex: number): number {
    const byNo = shots.findIndex((shot) => shot.shotNo && shot.shotNo === shotNo);
    if (byNo >= 0) return byNo;
    return slotIndex >= 0 && slotIndex < shots.length ? slotIndex : -1;
}

function finalizeVersion(version: CommerceScriptVersion): EditableScriptVersion {
    const slots = recomputeVideoSlotTimeline(version.videoSlots ?? []);
    const shots = (version.shots ?? []).map((shot, index) => {
        const slot = slots.find((item) => item.shotNo && item.shotNo === shot.shotNo) ?? slots[index];
        if (!slot) return shot;
        return {
            ...shot,
            section: slot.section,
            slotType: slot.slotType,
            durationSec: slot.durationSec,
            timeRange: slot.timeRange,
            aiStyle: slot.slotType === "ai_generated" ? slot.aiStyle : "",
            aiPrompt: slot.slotType === "ai_generated" ? slot.aiPrompt : "",
        };
    });
    const durationSec = slots.reduce((sum, slot) => sum + slot.durationSec, 0);
    return {
        ...version,
        oralScript: version.oralScript ?? "",
        shots,
        videoSlots: slots,
        aiInsertions: version.aiInsertions ?? [],
        durationSec: durationSec > 0 ? durationSec : version.durationSec,
    };
}

export function ensureVersionEditingShape(version: CommerceScriptVersion): EditableScriptVersion {
    const cloned = cloneScriptVersion(version);
    const slots = recomputeVideoSlotTimeline(versionVideoSlots(cloned));
    const withSlots: CommerceScriptVersion = { ...cloned, videoSlots: slots };
    const aiInsertions = versionAIInsertions(withSlots).map(cloneInsertion);
    const oralScript = versionOralScript(cloned);
    return finalizeVersion({
        ...cloned,
        oralScript,
        videoSlots: slots,
        aiInsertions,
    });
}

export function updateVersionMeta(
    version: CommerceScriptVersion,
    patch: Partial<Pick<CommerceScriptVersion, "name" | "angle" | "summary" | "oralScript">>,
): EditableScriptVersion {
    const base = ensureVersionEditingShape(version);
    return { ...base, ...patch };
}

export function updateVersionOralScript(version: CommerceScriptVersion, oralScript: string): EditableScriptVersion {
    const base = ensureVersionEditingShape(version);
    return { ...base, oralScript };
}

export function updateVersionSlot(
    version: CommerceScriptVersion,
    slotId: string,
    patch: VersionSlotPatch,
): EditableScriptVersion {
    const base = ensureVersionEditingShape(version);
    const slotIndex = base.videoSlots.findIndex((slot) => slot.id === slotId);
    if (slotIndex < 0) return base;
    const previous = base.videoSlots[slotIndex];
    const next: CommerceVideoSlot = { ...previous, ...patch };
    next.shotNo = (next.shotNo || previous.shotNo || "").trim() || previous.shotNo;
    next.section = normalizeScriptSectionValue(next.section, slotIndex, base.videoSlots.length);
    next.slotType = normalizeScriptSlotTypeValue(next.slotType, next.section);
    next.durationSec = normalizeSlotDurationSec(next.durationSec);

    const wasAI = previous.slotType === "ai_generated";
    const isAI = next.slotType === "ai_generated";
    let insertions = base.aiInsertions.map(cloneInsertion);
    const shots = base.shots.map(cloneShot);

    if (isAI) {
        next.mediaKind = normalizeMediaKindValue(next.mediaKind) || "video";
        next.aiStyle = (next.aiStyle ?? "").trim() || defaultAIStyleForSection(next.section);
        if (!wasAI) {
            next.aiPrompt = (next.aiPrompt ?? "").trim() || defaultAIPromptForSlot(next);
        } else {
            next.aiPrompt = next.aiPrompt ?? "";
        }
        const existingIndex = insertions.findIndex((item) => item.slotId === next.id);
        if (existingIndex >= 0) {
            const existing = insertions[existingIndex];
            const position = (existing.position || defaultAIPositionForSection(next.section).position).trim();
            const positionLabel = existing.positionLabel?.trim() || aiPositionLabel(position);
            insertions[existingIndex] = {
                ...existing,
                shotNo: next.shotNo,
                position,
                positionLabel,
                style: next.aiStyle,
                styleLabel: formatHookStyleLabel(next.aiStyle),
                title: existing.title?.trim() || `AI ${positionLabel}`,
                reason: existing.reason?.trim() || "",
                prompt: next.aiPrompt,
                mediaKind: next.mediaKind,
                durationSec: next.durationSec,
            };
        } else {
            insertions = [...insertions, buildAIInsertionFromSlot(next, insertions)];
        }
    } else {
        next.mediaKind = "";
        next.aiStyle = "";
        next.aiPrompt = "";
        insertions = insertions.filter((item) => item.slotId !== next.id);
    }

    const slots = base.videoSlots.map((slot, index) => (index === slotIndex ? next : cloneSlot(slot)));
    const shotIndex = resolveShotIndex(shots, previous.shotNo, slotIndex);
    if (shotIndex >= 0) {
        const shot = shots[shotIndex];
        shots[shotIndex] = {
            ...shot,
            shotNo: next.shotNo,
            section: next.section,
            slotType: next.slotType,
            durationSec: next.durationSec,
            ...(patch.spokenText !== undefined ? { spokenText: next.spokenText } : {}),
            ...(patch.overlayText !== undefined ? { overlayHint: next.overlayText } : {}),
            ...(isAI
                ? { aiStyle: next.aiStyle, aiPrompt: next.aiPrompt }
                : { aiStyle: "", aiPrompt: "" }),
        };
    }

    return finalizeVersion({
        ...base,
        shots,
        videoSlots: slots,
        aiInsertions: insertions,
    });
}

export function updateVersionShot(
    version: CommerceScriptVersion,
    shotIndex: number,
    patch: Partial<CommerceScriptShot>,
): EditableScriptVersion {
    const base = ensureVersionEditingShape(version);
    const shot = base.shots[shotIndex];
    if (!shot) return base;
    const slot = base.videoSlots.find((item) => item.shotNo && item.shotNo === shot.shotNo) ?? base.videoSlots[shotIndex];
    if (!slot) {
        const shots = base.shots.map((item, index) => (index === shotIndex ? { ...item, ...patch } : item));
        return finalizeVersion({ ...base, shots });
    }
    const slotPatch: VersionSlotPatch = {};
    if (patch.shotNo !== undefined) slotPatch.shotNo = patch.shotNo;
    if (patch.section !== undefined) slotPatch.section = patch.section as CommerceScriptSection;
    if (patch.slotType !== undefined) slotPatch.slotType = patch.slotType as CommerceScriptSlotType;
    if (patch.durationSec !== undefined) slotPatch.durationSec = patch.durationSec;
    if (patch.spokenText !== undefined) slotPatch.spokenText = patch.spokenText;
    if (patch.overlayHint !== undefined) slotPatch.overlayText = patch.overlayHint;
    if (patch.aiStyle !== undefined) slotPatch.aiStyle = patch.aiStyle;
    if (patch.aiPrompt !== undefined) slotPatch.aiPrompt = patch.aiPrompt;
    if (patch.action !== undefined) slotPatch.description = patch.action;

    let next = updateVersionSlot(base, slot.id, slotPatch);
    const shots = next.shots.map((item, index) => (index === shotIndex ? { ...item, ...patch } : item));
    next = { ...next, shots };
    return finalizeVersion(next);
}

export function updateVersionAIInsertion(
    version: CommerceScriptVersion,
    insertionId: string,
    patch: VersionAIInsertionPatch,
): EditableScriptVersion {
    const base = ensureVersionEditingShape(version);
    const current = base.aiInsertions.find((item) => item.id === insertionId);
    if (!current) return base;
    const slotPatch: VersionSlotPatch = {};
    if (patch.prompt !== undefined) slotPatch.aiPrompt = patch.prompt;
    if (patch.style !== undefined) slotPatch.aiStyle = patch.style;
    if (patch.mediaKind !== undefined) slotPatch.mediaKind = patch.mediaKind;
    if (patch.durationSec !== undefined) slotPatch.durationSec = patch.durationSec;
    if (patch.shotNo !== undefined) slotPatch.shotNo = patch.shotNo;
    let next = Object.keys(slotPatch).length > 0 ? updateVersionSlot(base, current.slotId, slotPatch) : base;
    const aiInsertions = next.aiInsertions.map((insertion) => {
        if (insertion.id !== insertionId) return insertion;
        const merged = { ...insertion, ...patch };
        if (patch.position !== undefined && patch.positionLabel === undefined) {
            merged.positionLabel = aiPositionLabel(patch.position);
        }
        if (patch.style !== undefined && patch.styleLabel === undefined) {
            merged.styleLabel = formatHookStyleLabel(patch.style);
        }
        return merged;
    });
    next = { ...next, aiInsertions };
    return finalizeVersion(next);
}

export function addVersionShot(version: CommerceScriptVersion, section?: CommerceScriptSection): EditableScriptVersion {
    const base = ensureVersionEditingShape(version);
    const index = base.shots.length;
    const total = index + 1;
    const nextSection = normalizeScriptSectionValue(section ?? "", index, total);
    const usedShotNos = new Set(base.shots.map((shot) => shot.shotNo));
    let number = index + 1;
    let shotNo = String(number).padStart(2, "0");
    while (usedShotNos.has(shotNo)) {
        number += 1;
        shotNo = String(number).padStart(2, "0");
    }
    const usedSlotIds = new Set(base.videoSlots.map((slot) => slot.id));
    let slotId = `slot-${number}`;
    let suffix = 2;
    while (usedSlotIds.has(slotId)) {
        slotId = `slot-${number}-${suffix}`;
        suffix += 1;
    }
    const durationSec = 4;
    const meta = commerceSectionMeta(nextSection);
    const shot: CommerceScriptShot = {
        shotNo,
        timeRange: "",
        durationSec,
        camera: "近景平拍",
        action: "",
        spokenText: "",
        overlayHint: "",
        soundEffect: "",
        section: nextSection,
        slotType: "live_action",
        aiStyle: "",
        aiPrompt: "",
    };
    const slot: CommerceVideoSlot = {
        id: slotId,
        order: index + 1,
        shotNo,
        section: nextSection,
        startSec: 0,
        endSec: 0,
        timeRange: "",
        durationSec,
        slotType: "live_action",
        title: `${meta.shortLabel}新增镜头`,
        description: "补充画面说明",
        spokenText: "",
        overlayText: "",
        mediaKind: "",
        aiStyle: "",
        aiPrompt: "",
    };
    return finalizeVersion({
        ...base,
        shots: [...base.shots, shot],
        videoSlots: [...base.videoSlots, slot],
    });
}

export function removeVersionShot(version: CommerceScriptVersion, shotIndex: number): EditableScriptVersion {
    const base = ensureVersionEditingShape(version);
    const shot = base.shots[shotIndex];
    if (!shot || base.shots.length <= 1) return base;
    const removedSlot =
        base.videoSlots.find((slot) => slot.shotNo && slot.shotNo === shot.shotNo) ?? base.videoSlots[shotIndex];
    const shots = base.shots.filter((_, index) => index !== shotIndex);
    const videoSlots = base.videoSlots.filter((slot) => slot.id !== removedSlot?.id);
    const aiInsertions = base.aiInsertions.filter(
        (insertion) =>
            insertion.slotId !== removedSlot?.id && !(shot.shotNo && insertion.shotNo === shot.shotNo),
    );
    return finalizeVersion({
        ...base,
        shots,
        videoSlots,
        aiInsertions,
    });
}

export function replacePlanVersion(plan: CommerceScriptPlan, version: CommerceScriptVersion): CommerceScriptPlan {
    return {
        ...plan,
        versions: plan.versions.map((item) => (item.id === version.id ? version : item)),
    };
}

export function versionValidationError(version: CommerceScriptVersion): string | null {
    if (!versionOralScript(version).trim()) return "达人口播文案脚本不能为空。";
    const slots = versionVideoSlots(version);
    if (slots.length === 0) return "至少需要保留一个视频槽位。";
    const aiSlot = slots.find((slot) => slot.slotType === "ai_generated");
    if (!aiSlot) return "至少需要规划一个 AI 生成视频槽位。";
    if (!aiSlot.aiPrompt.trim()) return `槽位「${aiSlot.title || aiSlot.shotNo}」缺少 AI 画面提示词。`;
    if (!normalizeMediaKindValue(aiSlot.mediaKind)) {
        return `槽位「${aiSlot.title || aiSlot.shotNo}」缺少 AI 媒体类型。`;
    }
    const insertions = versionAIInsertions(version);
    if (insertions.length === 0) return "至少需要配置一个 AI 元素植入。";
    for (const insertion of insertions) {
        if (!insertion.title.trim()) return "AI 元素植入标题不能为空。";
        if (!insertion.prompt.trim()) return `AI 元素植入「${insertion.title}」缺少提示词。`;
        if (!normalizeMediaKindValue(insertion.mediaKind)) {
            return `AI 元素植入「${insertion.title}」缺少媒体类型。`;
        }
    }
    return null;
}

export function planVersionStats(version: CommerceScriptVersion): {
    shots: number;
    slots: number;
    ai: number;
    durationSec: number;
} {
    const slots = versionVideoSlots(version);
    const durationSec = slots.reduce((sum, slot) => sum + slot.durationSec, 0);
    return {
        shots: version.shots?.length ?? 0,
        slots: slots.length,
        ai: versionAIInsertions(version).length,
        durationSec: durationSec > 0 ? durationSec : version.durationSec,
    };
}
