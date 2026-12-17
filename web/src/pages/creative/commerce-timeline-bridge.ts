import { serializeSrtEntries } from "@/lib/timeline/srt-parser";
import { resourceFileUrl } from "@/services/api/resources";
import type {
    CommerceEDL,
    CommerceEDLItem,
    CommerceEDLRemovedSegment,
    CommerceEDLSubtitle,
    CommerceProject,
    CommerceStoryboardSection,
    CommerceStoryboardShot,
} from "@/services/api/creative-commerce";
import type { SrtEntry } from "@/types/timeline";

/** 提词器无时长数据时的默认语速（字/秒）。 */
const DEFAULT_CHARS_PER_SEC = 4.5;
const MIN_SHOT_DURATION_SEC = 1;
const DEFAULT_ASPECT_RATIO = "9:16";
const DEFAULT_TARGET_FPS = 30;
const DEFAULT_PIP_POSITION = "top-right";
const UNNAMED_PROJECT_TITLE = "未命名带货项目";

const SECTION_LABELS: Record<string, string> = {
    hook: "开场钩子",
    intro: "产品引入",
    proof: "卖点证明",
    cta: "收尾转化",
};

const SLOT_TYPE_LABELS: Record<string, string> = {
    live_action: "实拍素材",
    ai_generated: "AI 生成",
    product_pip: "产品画中画",
};

const HOOK_STYLE_LABELS: Record<string, string> = {
    anime: "二次元动画",
    live_contrast: "真人反差对比",
    "3d_visual": "3D 立体视觉",
    promo_hook: "促销钩子",
};

const CLIP_KIND_LABELS: Record<string, string> = {
    ai_clip: "AI 片段",
    live_clip: "实拍片段",
    image_clip: "图片片段",
};

export function formatSectionLabel(section?: string | null): string {
    const key = (section ?? "").trim();
    if (!key) return "未分段";
    return SECTION_LABELS[key] ?? key;
}

export function formatSlotTypeLabel(slotType?: string | null): string {
    const key = (slotType ?? "").trim();
    if (!key) return "未指定";
    return SLOT_TYPE_LABELS[key] ?? key;
}

export function formatHookStyleLabel(style?: string | null): string {
    const key = (style ?? "").trim();
    if (!key) return "通用风格";
    return HOOK_STYLE_LABELS[key] ?? key;
}

function formatClipKindLabel(kind?: string | null): string {
    const key = (kind ?? "").trim();
    if (!key) return "片段";
    return CLIP_KIND_LABELS[key] ?? key;
}

function roundToTenths(value: number): number {
    return Math.round(value * 10) / 10;
}

function msToTenthsSeconds(ms: number): number {
    return roundToTenths(Math.max(0, ms) / 1_000);
}

function normalizeSpeed(speed?: number): number {
    return typeof speed === "number" && Number.isFinite(speed) && speed > 0 ? speed : 1;
}

function itemSourceSpanMs(item: CommerceEDLItem): number {
    const start = typeof item.startMs === "number" && Number.isFinite(item.startMs) ? item.startMs : 0;
    const end = typeof item.endMs === "number" && Number.isFinite(item.endMs) ? item.endMs : 0;
    return Math.max(0, end - start);
}

function itemTimelineDurationMs(item: CommerceEDLItem): number {
    const spanMs = itemSourceSpanMs(item);
    if (spanMs <= 0) return 0;
    return Math.max(1, Math.round(spanMs / normalizeSpeed(item.speed)));
}

function normalizeRemovedSegments(raw: unknown): CommerceEDLRemovedSegment[] {
    if (!Array.isArray(raw)) return [];
    const result: CommerceEDLRemovedSegment[] = [];
    for (const entry of raw) {
        if (!entry || typeof entry !== "object") continue;
        const record = entry as Partial<CommerceEDLRemovedSegment>;
        const rawStart = typeof record.startMs === "number" && Number.isFinite(record.startMs) ? record.startMs : NaN;
        const rawEnd = typeof record.endMs === "number" && Number.isFinite(record.endMs) ? record.endMs : NaN;
        if (!Number.isFinite(rawStart) || !Number.isFinite(rawEnd)) continue;
        const startMs = Math.max(0, Math.round(rawStart));
        const endMs = Math.max(0, Math.round(rawEnd));
        if (endMs <= startMs) continue;
        result.push({
            sourceResourceId: typeof record.sourceResourceId === "string" ? record.sourceResourceId : "",
            startMs,
            endMs,
            reason: typeof record.reason === "string" ? record.reason : "",
            text: typeof record.text === "string" ? record.text : "",
        });
    }
    return result;
}

type NormalizedCue = {
    startMs: number;
    endMs: number;
    text: string;
    highlight: boolean;
};

function normalizeSubtitleCues(raw: unknown): NormalizedCue[] {
    if (!Array.isArray(raw)) return [];
    const indexed: Array<{ cue: NormalizedCue; index: number }> = [];
    raw.forEach((entry, index) => {
        if (!entry || typeof entry !== "object") return;
        const record = entry as Partial<CommerceEDLSubtitle>;
        const rawStart = typeof record.startMs === "number" && Number.isFinite(record.startMs) ? record.startMs : NaN;
        const rawEnd = typeof record.endMs === "number" && Number.isFinite(record.endMs) ? record.endMs : NaN;
        const text = typeof record.text === "string" ? record.text.trim() : "";
        if (!Number.isFinite(rawStart) || !Number.isFinite(rawEnd) || !text) return;
        const startMs = Math.max(0, Math.round(rawStart));
        const endMs = Math.max(0, Math.round(rawEnd));
        if (endMs <= startMs) return;
        indexed.push({
            cue: { startMs, endMs, text, highlight: record.highlight === true },
            index,
        });
    });
    return indexed
        .sort((a, b) => a.cue.startMs - b.cue.startMs || a.cue.endMs - b.cue.endMs || a.index - b.index)
        .map((item) => item.cue);
}

function computeEDLDurationMs(clipTotalMs: number, cues: NormalizedCue[]): number {
    let maxCueEndMs = 0;
    for (const cue of cues) maxCueEndMs = Math.max(maxCueEndMs, cue.endMs);
    return Math.max(Math.max(0, clipTotalMs), maxCueEndMs);
}

function countSpokenChars(text: string): number {
    return text.replace(/\s+/gu, "").length;
}

export type TeleprompterSegment = {
    shotId: string;
    shotNo: string;
    order: number;
    section: CommerceStoryboardSection;
    sectionLabel: string;
    label: string;
    spokenText: string;
    actionHint: string;
    overlayText: string;
    durationSec: number;
    charCount: number;
};

export type TeleprompterScript = {
    segments: TeleprompterSegment[];
    totalDurationSec: number;
    totalCharCount: number;
    suggestedCharsPerSec: number;
    fullSpokenText: string;
};

/**
 * 将编排分镜整理成全屏提词器可直接逐镜滚动的数据。
 * 缺少有效时长时按默认语速估算镜长；建议语速 = 口播总字数 / 估算总时长。
 */
export function buildTeleprompterScript(shots: CommerceStoryboardShot[]): TeleprompterScript {
    const list = Array.isArray(shots) ? shots : [];
    const ordered = list
        .map((shot, index) => ({ shot, index }))
        .sort((a, b) => {
            const aOrder = Number.isFinite(a.shot.order) ? a.shot.order : a.index + 1;
            const bOrder = Number.isFinite(b.shot.order) ? b.shot.order : b.index + 1;
            return aOrder - bOrder || a.index - b.index;
        });

    const segments: TeleprompterSegment[] = ordered.map(({ shot }, index) => {
        const shotNo = String(index + 1).padStart(2, "0");
        const spokenText = (shot.spokenText ?? "").trim();
        const charCount = countSpokenChars(spokenText);
        const rawDuration = Number(shot.durationSec);
        const durationSec =
            Number.isFinite(rawDuration) && rawDuration > 0
                ? rawDuration
                : Math.max(MIN_SHOT_DURATION_SEC, roundToTenths(charCount / DEFAULT_CHARS_PER_SEC));
        const actionHint = [(shot.cameraNote ?? "").trim(), (shot.actionNote ?? "").trim()].filter(Boolean).join("；");
        return {
            shotId: shot.id,
            shotNo,
            order: index + 1,
            section: shot.section,
            sectionLabel: formatSectionLabel(shot.section),
            label: (shot.label ?? "").trim() || `镜头 ${shotNo}`,
            spokenText,
            actionHint,
            overlayText: (shot.overlayText ?? "").trim(),
            durationSec: roundToTenths(durationSec),
            charCount,
        };
    });

    const totalDurationSec = roundToTenths(segments.reduce((sum, segment) => sum + segment.durationSec, 0));
    const totalCharCount = segments.reduce((sum, segment) => sum + segment.charCount, 0);
    const suggestedCharsPerSec =
        totalDurationSec > 0 && totalCharCount > 0 ? roundToTenths(totalCharCount / totalDurationSec) : DEFAULT_CHARS_PER_SEC;

    return {
        segments,
        totalDurationSec,
        totalCharCount,
        suggestedCharsPerSec,
        fullSpokenText: segments
            .map((segment) => segment.spokenText)
            .filter(Boolean)
            .join("\n"),
    };
}

export type EDLStats = {
    totalDurationMs: number;
    totalDurationSec: number;
    keptClipCount: number;
    removedSegmentCount: number;
    removedSavedMs: number;
    removedSavedSec: number;
    aiHookCount: number;
    highlightCount: number;
};

/**
 * 成片预估总时长取「启用片段时长之和」与「字幕最晚结束时间」的较大值；
 * 花字数量只统计标记 highlight 且文案非空的字幕提示点。
 */
export function summarizeEDLStats(edl: CommerceEDL | null | undefined): EDLStats {
    if (!edl) {
        return {
            totalDurationMs: 0,
            totalDurationSec: 0,
            keptClipCount: 0,
            removedSegmentCount: 0,
            removedSavedMs: 0,
            removedSavedSec: 0,
            aiHookCount: 0,
            highlightCount: 0,
        };
    }
    const items = Array.isArray(edl.items) ? edl.items : [];
    const enabledItems = items.filter((item) => item?.enabled);
    const keptClipDurationMs = enabledItems.reduce((sum, item) => sum + itemTimelineDurationMs(item), 0);
    const cues = normalizeSubtitleCues(edl.subtitles);
    const removedSegments = normalizeRemovedSegments(edl.removedSegments);
    const removedSavedMs = removedSegments.reduce((sum, segment) => sum + (segment.endMs - segment.startMs), 0);
    const totalDurationMs = computeEDLDurationMs(keptClipDurationMs, cues);

    return {
        totalDurationMs,
        totalDurationSec: msToTenthsSeconds(totalDurationMs),
        keptClipCount: enabledItems.length,
        removedSegmentCount: removedSegments.length,
        removedSavedMs,
        removedSavedSec: msToTenthsSeconds(removedSavedMs),
        aiHookCount: enabledItems.filter((item) => item.section === "hook" && item.kind === "ai_clip").length,
        highlightCount: cues.filter((cue) => cue.highlight).length,
    };
}

export type CommerceTimelineClip = {
    id: string;
    itemId: string;
    shotId: string;
    section: CommerceStoryboardSection;
    sectionLabel: string;
    kind: CommerceEDLItem["kind"];
    kindLabel: string;
    label: string;
    /** 成片时间线起点（毫秒）。 */
    startMs: number;
    /** 成片时间线终点（毫秒）。 */
    endMs: number;
    durationMs: number;
    /** 源素材裁剪起点（毫秒）。 */
    sourceStartMs: number;
    /** 源素材裁剪终点（毫秒）。 */
    sourceEndMs: number;
    sourceResourceId: string;
    sourceUrl: string;
    speed: number;
    spokenText: string;
    overlayText: string;
};

export type CommerceTimelineOverlay = {
    id: string;
    itemId: string;
    shotId: string;
    resourceId: string;
    url: string;
    startMs: number;
    endMs: number;
    durationMs: number;
    position: string;
};

export type CommerceTimelineCue = {
    id: string;
    index: number;
    startMs: number;
    endMs: number;
    durationMs: number;
    text: string;
    highlight: boolean;
};

export type CommerceTimelineExportDraft = {
    projectId: string;
    title: string;
    aspectRatio: string;
    targetFps: number;
    durationMs: number;
    updatedAt: string;
    /** 主视频轨：启用片段按 EDL 顺序首尾相接排布。 */
    clips: CommerceTimelineClip[];
    /** 画中画轨：来自片段 pipResourceId 的叠加素材。 */
    overlays: CommerceTimelineOverlay[];
    /** 字幕花字轨：按成片时间升序排列的字幕提示点。 */
    cues: CommerceTimelineCue[];
    removedSegments: CommerceEDLRemovedSegment[];
};

function normalizeAspectRatio(value?: string): string {
    return (value ?? "").trim() || DEFAULT_ASPECT_RATIO;
}

function normalizeTargetFps(value?: number): number {
    return typeof value === "number" && Number.isFinite(value) && value > 0 ? Math.round(value) : DEFAULT_TARGET_FPS;
}

function resourceUrlFor(resourceId: string): string {
    const id = resourceId.trim();
    return id ? resourceFileUrl(id) : "";
}

/**
 * 将带货项目 EDL 投影为可预览/可导出的多轨时间线草稿：
 * 主轨按启用片段顺序依次排布（倍速折算成片时长），画中画跟随所属片段时间区间，字幕按起点排序。
 */
export function buildTimelineExportDraft(project: CommerceProject): CommerceTimelineExportDraft {
    const edl = project.edl ?? null;
    const title = (project.title ?? "").trim() || UNNAMED_PROJECT_TITLE;
    const base = {
        projectId: project.id,
        title,
        aspectRatio: normalizeAspectRatio(edl?.aspectRatio),
        targetFps: normalizeTargetFps(edl?.targetFps),
        updatedAt: (edl?.updatedAt ?? "").trim() || (project.updatedAt ?? "").trim(),
        removedSegments: normalizeRemovedSegments(edl?.removedSegments),
    };
    if (!edl) {
        return { ...base, durationMs: 0, clips: [], overlays: [], cues: [] };
    }

    const shots = Array.isArray(project.storyboard) ? project.storyboard : [];
    const shotById = new Map(shots.map((shot) => [shot.id, shot]));
    const items = Array.isArray(edl.items) ? edl.items : [];
    const clips: CommerceTimelineClip[] = [];
    const overlays: CommerceTimelineOverlay[] = [];
    let cursorMs = 0;

    for (const item of items) {
        if (!item || !item.enabled) continue;
        const durationMs = itemTimelineDurationMs(item);
        if (durationMs <= 0) continue;
        const startMs = cursorMs;
        const endMs = startMs + durationMs;
        cursorMs = endMs;

        const shot = shotById.get(item.shotId);
        const sectionLabel = formatSectionLabel(item.section);
        const label = (shot?.label ?? "").trim() || `${sectionLabel} · ${formatClipKindLabel(item.kind)}`;
        const speed = normalizeSpeed(item.speed);
        clips.push({
            id: `clip:${item.id}`,
            itemId: item.id,
            shotId: item.shotId,
            section: item.section,
            sectionLabel,
            kind: item.kind,
            kindLabel: formatClipKindLabel(item.kind),
            label,
            startMs,
            endMs,
            durationMs,
            sourceStartMs: Math.max(0, Math.round(Number.isFinite(item.startMs) ? item.startMs : 0)),
            sourceEndMs: Math.max(0, Math.round(Number.isFinite(item.endMs) ? item.endMs : 0)),
            sourceResourceId: item.sourceResourceId,
            sourceUrl: resourceUrlFor(item.sourceResourceId),
            speed,
            spokenText: (item.spokenText ?? "").trim(),
            overlayText: (item.overlayText ?? "").trim(),
        });

        const pipResourceId = (item.pipResourceId ?? "").trim();
        if (pipResourceId) {
            overlays.push({
                id: `overlay:${item.id}`,
                itemId: item.id,
                shotId: item.shotId,
                resourceId: pipResourceId,
                url: resourceUrlFor(pipResourceId),
                startMs,
                endMs,
                durationMs,
                position: (item.pipPosition ?? "").trim() || DEFAULT_PIP_POSITION,
            });
        }
    }

    const cues: CommerceTimelineCue[] = normalizeSubtitleCues(edl.subtitles).map((cue, index) => ({
        id: `cue:${index + 1}`,
        index: index + 1,
        startMs: cue.startMs,
        endMs: cue.endMs,
        durationMs: cue.endMs - cue.startMs,
        text: cue.text,
        highlight: cue.highlight,
    }));

    return {
        ...base,
        durationMs: computeEDLDurationMs(cursorMs, cues),
        clips,
        overlays,
        cues,
    };
}

/** 将 EDL 字幕花字轨导出为标准 SRT 文本（无有效字幕时返回空字符串）。 */
export function exportEDLAsSRT(edl: CommerceEDL | null | undefined): string {
    const cues = normalizeSubtitleCues(edl?.subtitles);
    if (cues.length === 0) return "";
    const entries: SrtEntry[] = cues.map((cue, index) => ({
        index: index + 1,
        startMs: cue.startMs,
        endMs: cue.endMs,
        text: cue.text,
    }));
    return serializeSrtEntries(entries);
}
