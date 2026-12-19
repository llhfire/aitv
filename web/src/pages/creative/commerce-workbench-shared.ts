import { buildTeleprompterScript, formatHookStyleLabel, type TeleprompterScript } from "./commerce-timeline-bridge";
import type {
    CommerceAIInsertion,
    CommerceBriefProfile,
    CommerceEDL,
    CommerceEDLItem,
    CommerceHookSuggestion,
    CommerceMediaKind,
    CommerceProject,
    CommerceScriptPlan,
    CommerceScriptSection,
    CommerceScriptShot,
    CommerceScriptSlotType,
    CommerceScriptVersion,
    CommerceSlotCandidate,
    CommerceStoryboardSection,
    CommerceStoryboardShot,
    CommerceStoryboardSlotType,
    CommerceVideoSlot,
} from "@/services/api/creative-commerce";
import { ApiError } from "@/services/api/request";
import { errorMessageOf } from "@/services/api/creative-oneclick";

export const COMMERCE_INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-2 text-[var(--fs-body)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none disabled:opacity-60";

export const COMMERCE_TEXTAREA_CLASS = `${COMMERCE_INPUT_CLASS} resize-y leading-relaxed`;

export const COMMERCE_SECONDARY_BUTTON_CLASS =
    "inline-flex items-center justify-center gap-1.5 rounded-lg border border-border bg-surface px-3 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover disabled:cursor-not-allowed disabled:opacity-50";

export const COMMERCE_PRIMARY_BUTTON_CLASS =
    "inline-flex items-center justify-center gap-1.5 rounded-lg border border-primary bg-primary px-3.5 py-1.5 text-[var(--fs-caption)] font-medium text-primary-foreground transition-colors hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50";

export const COMMERCE_SECTION_BADGE_CLASS =
    "inline-flex items-center rounded-md border px-2 py-0.5 text-[var(--fs-caption)] font-medium";

export type CommerceStageId = 1 | 2 | 3 | 4;

export type CommerceStageProps = {
    project: CommerceProject;
    onProjectChange: (project: CommerceProject) => void;
    onNext: () => void;
    onBack?: () => void;
};

export type CommerceFeedback = {
    tone: "info" | "success" | "warning" | "error";
    text: string;
};

export type CommerceStageDefinition = {
    id: CommerceStageId;
    key: "input" | "script" | "storyboard" | "autoedit";
    label: string;
    hint: string;
};

export const COMMERCE_STAGES: CommerceStageDefinition[] = [
    { id: 1, key: "input", label: "选品与建档", hint: "解析抖音商品、导入飞书沟通文档与 Brief" },
    { id: 2, key: "script", label: "脚本与拍摄指引", hint: "生成多版本脚本矩阵、拍摄筹备清单与提词器" },
    { id: 3, key: "storyboard", label: "镜头编排与 AI 钩子", hint: "四段式分镜编排、AI 风格化钩子与候选素材" },
    { id: 4, key: "autoedit", label: "口播上传与一键成片", hint: "原片对齐去气口、剪辑审阅与多版成片交付" },
];

export type CommerceSectionMeta = {
    section: CommerceStoryboardSection;
    label: string;
    shortLabel: string;
    badgeClass: string;
};

export const COMMERCE_SECTIONS: CommerceSectionMeta[] = [
    {
        section: "hook",
        label: "开头钩子 Hook",
        shortLabel: "开头钩子",
        badgeClass: "border-primary/40 bg-primary/10 text-primary",
    },
    {
        section: "intro",
        label: "产品引入 Intro",
        shortLabel: "产品引入",
        badgeClass: "border-status-success/40 bg-status-success/10 text-status-success",
    },
    {
        section: "proof",
        label: "实测背书 Proof",
        shortLabel: "实测背书",
        badgeClass: "border-status-warning/40 bg-status-warning/10 text-status-warning",
    },
    {
        section: "cta",
        label: "促销收口 CTA",
        shortLabel: "促销收口",
        badgeClass: "border-status-error/40 bg-status-error/10 text-status-error",
    },
];

export const COMMERCE_SECTION_ORDER: CommerceStoryboardSection[] = ["hook", "intro", "proof", "cta"];

export function commerceSectionMeta(section: CommerceStoryboardSection | string): CommerceSectionMeta {
    return COMMERCE_SECTIONS.find((item) => item.section === section) ?? COMMERCE_SECTIONS[0];
}

export const COMMERCE_SLOT_TYPE_OPTIONS: Array<{ value: CommerceStoryboardSlotType; label: string }> = [
    { value: "live_action", label: "真人实拍" },
    { value: "ai_generated", label: "AI 风格化生成" },
    { value: "product_pip", label: "商品图画中画" },
];

export const COMMERCE_AI_POSITION_OPTIONS: Array<{ value: string; label: string }> = [
    { value: "opening_hook", label: "开头钩子" },
    { value: "selling_point", label: "卖点可视化" },
    { value: "proof", label: "卖点证明" },
    { value: "promo_hook", label: "促销钩子" },
    { value: "cta", label: "收尾转化" },
    { value: "custom", label: "自定义植入" },
];

export const COMMERCE_AI_STYLE_OPTIONS: Array<{ value: string; label: string }> = [
    { value: "live_contrast", label: "真人反差对比" },
    { value: "anime", label: "二次元动画" },
    { value: "3d_visual", label: "3D 立体视觉" },
    { value: "promo_hook", label: "促销钩子" },
    { value: "custom", label: "自定义风格" },
];

export const COMMERCE_EDL_SPEED_OPTIONS = [
    { value: "0.8", label: "0.8x 慢放" },
    { value: "1", label: "1.0x" },
    { value: "1.15", label: "1.15x" },
    { value: "1.25", label: "1.25x" },
] as const;

export const REMOVED_SEGMENT_REASON_LABELS: Record<string, string> = {
    breath: "语气词 / 气口",
    silence: "静音停顿",
    filler: "口头禅 / 填充词",
    ng: "卡壳 / NG 重录",
    retake: "重复重录",
    duplicate: "重复片段",
};

export function removedSegmentReasonLabel(reason?: string | null): string {
    const key = (reason ?? "").trim();
    if (!key) return "已剔除片段";
    return REMOVED_SEGMENT_REASON_LABELS[key] ?? key;
}

export function edlClipKindLabel(kind?: string | null): string {
    switch (kind) {
        case "ai_clip":
            return "AI 钩子";
        case "live_clip":
            return "实拍精剪";
        case "image_clip":
            return "商品图";
        default:
            return "片段";
    }
}

export function isAbortError(error: unknown): boolean {
    return error instanceof DOMException && error.name === "AbortError";
}

export function commerceErrorMessage(error: unknown, fallback: string): string {
    return errorMessageOf(error, fallback);
}

export function feishuFetchErrorText(error: unknown): string {
    if (error instanceof ApiError && error.reason === "feishu_auth_required") {
        return "该飞书文档需要登录或未开启公开访问。请在飞书把文档权限设为「互联网获得链接的人可阅读」后重试，或直接把文档正文粘贴到左侧 Brief 文本框中。";
    }
    return errorMessageOf(error, "飞书文档抓取失败。请确认链接可公开访问，或直接粘贴文档正文。");
}

export function formatPrice(value?: number | null): string {
    if (typeof value !== "number" || !Number.isFinite(value) || value <= 0) return "—";
    const rounded = Math.round(value * 100) / 100;
    return `¥${rounded}`;
}

export function formatCount(value?: number | null): string {
    if (typeof value !== "number" || !Number.isFinite(value)) return "0";
    if (value >= 10_000) return `${(Math.round((value / 10_000) * 10) / 10).toLocaleString("zh-CN")}万`;
    return value.toLocaleString("zh-CN");
}

export function formatEdlTime(ms: number): string {
    if (!Number.isFinite(ms) || ms < 0) return "0s";
    const seconds = Math.round((ms / 1000) * 10) / 10;
    return `${seconds}s`;
}

export function formatSeconds(value: number): string {
    if (!Number.isFinite(value) || value <= 0) return "0 秒";
    const rounded = Math.round(value * 10) / 10;
    return `${rounded} 秒`;
}

export function formatDateTime(value?: string | null): string {
    const text = (value ?? "").trim();
    if (!text) return "—";
    const date = new Date(text);
    if (Number.isNaN(date.getTime())) return text;
    const pad = (num: number) => String(num).padStart(2, "0");
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function splitListInput(raw: string): string[] {
    const seen = new Set<string>();
    const result: string[] = [];
    for (const part of raw.split(/[\n,，、;；]+/u)) {
        const value = part.trim();
        if (!value || seen.has(value)) continue;
        seen.add(value);
        result.push(value);
    }
    return result;
}

export function joinListInput(items?: string[] | null): string {
    return (items ?? []).map((item) => item.trim()).filter(Boolean).join("\n");
}

export function cloneProfileDefaults(profile?: CommerceBriefProfile | null): CommerceBriefProfile {
    return {
        productName: profile?.productName ?? "",
        targetAudience: profile?.targetAudience ?? "",
        coreSellingPoints: [...(profile?.coreSellingPoints ?? [])],
        promoMechanism: profile?.promoMechanism ?? "",
        creatorPersona: profile?.creatorPersona ?? "",
        avoidWords: [...(profile?.avoidWords ?? [])],
    };
}

export function emptyProfile(): CommerceBriefProfile {
    return cloneProfileDefaults(null);
}

export function stageCompletion(project: CommerceProject): Record<CommerceStageId, boolean> {
    return {
        1: Boolean(project.goods || project.briefText.trim() || project.profile),
        2: Boolean(project.scriptPlan && project.scriptPlan.versions.length > 0),
        3: Boolean(project.storyboard.length > 0),
        4: Boolean(project.edl || project.outputs.length > 0),
    };
}

export function deriveCommerceStage(project: CommerceProject): CommerceStageId {
    if (project.rawVideoIds.length > 0 || project.edl || project.outputs.length > 0) return 4;
    if (project.storyboard.length > 0 || project.selectedVersionId) return 3;
    if (project.scriptPlan) return 2;
    return 1;
}

export function projectStatusLabel(status?: string | null): string {
    const key = (status ?? "").trim();
    switch (key) {
        case "":
        case "draft":
            return "选品与建档";
        case "planning":
        case "plan":
        case "scripted":
            return "脚本已生成";
        case "storyboard":
        case "editing":
            return "镜头编排中";
        case "analyzing":
        case "aligning":
            return "口播对齐中";
        case "rendering":
            return "成片渲染中";
        case "done":
        case "completed":
        case "rendered":
            return "已成片";
        default:
            return key;
    }
}

function sectionRank(section: CommerceStoryboardSection): number {
    const index = COMMERCE_SECTION_ORDER.indexOf(section);
    return index >= 0 ? index : COMMERCE_SECTION_ORDER.length;
}

function normalizeShotOrder(shots: CommerceStoryboardShot[]): CommerceStoryboardShot[] {
    return shots
        .map((shot, index) => ({ shot, index }))
        .sort((a, b) => sectionRank(a.shot.section) - sectionRank(b.shot.section) || a.shot.order - b.shot.order || a.index - b.index)
        .map((entry) => entry.shot);
}

export function sortStoryboardShots(shots: CommerceStoryboardShot[]): CommerceStoryboardShot[] {
    return normalizeShotOrder(Array.isArray(shots) ? shots : []);
}

export function renumberStoryboardShots(shots: CommerceStoryboardShot[]): CommerceStoryboardShot[] {
    return normalizeShotOrder(shots).map((shot, index) => ({ ...shot, order: index + 1 }));
}

export function moveStoryboardShot(
    shots: CommerceStoryboardShot[],
    shotId: string,
    direction: "up" | "down",
): CommerceStoryboardShot[] {
    const ordered = normalizeShotOrder(shots).map((shot) => ({ ...shot }));
    const currentIndex = ordered.findIndex((shot) => shot.id === shotId);
    if (currentIndex < 0) return renumberStoryboardShots(shots);
    const step = direction === "up" ? -1 : 1;
    let neighborIndex = -1;
    for (let cursor = currentIndex + step; cursor >= 0 && cursor < ordered.length; cursor += step) {
        if (ordered[cursor].section !== ordered[currentIndex].section) break;
        neighborIndex = cursor;
        break;
    }
    if (neighborIndex < 0) return renumberStoryboardShots(ordered);
    const temp = ordered[currentIndex];
    ordered[currentIndex] = ordered[neighborIndex];
    ordered[neighborIndex] = temp;
    return ordered.map((shot, index) => ({ ...shot, order: index + 1 }));
}

export function createStoryboardShot(
    shots: CommerceStoryboardShot[],
    section: CommerceStoryboardSection,
    seed = Date.now().toString(36),
): CommerceStoryboardShot {
    const existingIds = new Set(shots.map((shot) => shot.id));
    let id = `shot-${section}-${seed}`;
    let suffix = 2;
    while (existingIds.has(id)) {
        id = `shot-${section}-${seed}-${suffix}`;
        suffix += 1;
    }
    return {
        id,
        order: shots.length + 1,
        section,
        label: `${commerceSectionMeta(section).shortLabel}镜头`,
        durationSec: 4,
        cameraNote: "近景平拍",
        actionNote: "",
        spokenText: "",
        overlayText: "",
        soundEffect: "",
        slotType: "live_action",
        aiSuggestions: [],
        candidates: [],
        selectedAssetId: "",
        productImageResourceId: "",
    };
}

export function removeStoryboardShot(shots: CommerceStoryboardShot[], shotId: string): CommerceStoryboardShot[] {
    return renumberStoryboardShots(shots.filter((shot) => shot.id !== shotId));
}

export function updateStoryboardShot(
    shots: CommerceStoryboardShot[],
    shotId: string,
    patch: Partial<CommerceStoryboardShot>,
): CommerceStoryboardShot[] {
    return shots.map((shot) => (shot.id === shotId ? { ...shot, ...patch } : shot));
}

export function isCandidateSelected(shot: Pick<CommerceStoryboardShot, "selectedAssetId">, candidate: CommerceSlotCandidate): boolean {
    const selectedId = shot.selectedAssetId.trim();
    if (!selectedId) return candidate.selected === true;
    return selectedId === candidate.id || selectedId === candidate.resourceId || candidate.selected === true;
}

export function selectSlotCandidate(shot: CommerceStoryboardShot, candidate: CommerceSlotCandidate): CommerceStoryboardShot {
    const selectedRef = candidate.resourceId || candidate.id;
    return {
        ...shot,
        selectedAssetId: selectedRef,
        candidates: shot.candidates.map((entry) => ({
            ...entry,
            selected: entry.id === candidate.id,
        })),
    };
}

export function applyShotSuggestions(
    shots: CommerceStoryboardShot[],
    shotId: string,
    suggestions: CommerceHookSuggestion[],
): CommerceStoryboardShot[] {
    return shots.map((shot) => (shot.id === shotId ? { ...shot, aiSuggestions: suggestions } : shot));
}

function markCandidatesSelected(candidates: CommerceSlotCandidate[], selectedAssetId: string): CommerceSlotCandidate[] {
    if (!candidates.length) return candidates;
    const selectedId = selectedAssetId.trim();
    if (!selectedId) return candidates.map((candidate) => ({ ...candidate, selected: candidate.selected === true }));
    return candidates.map((candidate) => ({
        ...candidate,
        selected: candidate.id === selectedId || candidate.resourceId === selectedId,
    }));
}

/**
 * 合入服务端返回的槽位建议 / 候选素材与选中态，同时保留本地尚未保存的分镜文案编辑。
 */
export function mergeServerSlotAssets(
    localShots: CommerceStoryboardShot[],
    serverShots: CommerceStoryboardShot[],
): CommerceStoryboardShot[] {
    const byId = new Map(serverShots.map((shot) => [shot.id, shot]));
    return localShots.map((shot) => {
        const server = byId.get(shot.id);
        if (!server) return shot;
        const selectedAssetId = shot.selectedAssetId.trim() || server.selectedAssetId.trim();
        const serverCandidates = Array.isArray(server.candidates) ? server.candidates : shot.candidates;
        const suggestions = server.aiSuggestions?.length ? server.aiSuggestions : shot.aiSuggestions;
        return {
            ...shot,
            aiSuggestions: suggestions,
            candidates: markCandidatesSelected(serverCandidates, selectedAssetId),
            selectedAssetId,
        };
    });
}

export function hasPendingSlotCandidates(shots: CommerceStoryboardShot[]): boolean {
    return shots.some((shot) =>
        shot.candidates.some((candidate) => candidate.status === "queued" || candidate.status === "running"),
    );
}

export type HookCandidateEntry = {
    shotId: string;
    shotLabel: string;
    candidate: CommerceSlotCandidate;
};

export function collectHookCandidates(shots: CommerceStoryboardShot[]): HookCandidateEntry[] {
    const seen = new Set<string>();
    const result: HookCandidateEntry[] = [];
    for (const shot of sortStoryboardShots(shots)) {
        if (shot.section !== "hook") continue;
        for (const candidate of shot.candidates ?? []) {
            if (candidate.status !== "succeeded" || !candidate.resourceId) continue;
            const key = candidate.id || candidate.resourceId;
            if (seen.has(key)) continue;
            seen.add(key);
            result.push({
                shotId: shot.id,
                shotLabel: shot.label?.trim() || "开头钩子",
                candidate,
            });
        }
    }
    return result;
}

export function resolveSelectedScriptVersion(
    plan: CommerceScriptPlan | null | undefined,
    selectedVersionId?: string | null,
): CommerceScriptVersion | null {
    const versions = plan?.versions ?? [];
    if (versions.length === 0) return null;
    const selectedId = (selectedVersionId ?? "").trim();
    return versions.find((version) => version.id === selectedId) ?? versions[0];
}

export function normalizeSlotDurationSec(value?: number | null): number {
    if (typeof value !== "number" || !Number.isFinite(value) || value <= 0) return 3;
    return Math.max(1, Math.min(180, Math.round(value)));
}

export function formatScriptTimeRange(startSec: number, durationSec: number): string {
    const start = Math.max(0, Math.round(Number.isFinite(startSec) ? startSec : 0));
    const duration = normalizeSlotDurationSec(durationSec);
    const end = start + duration;
    const pad = (value: number) => String(value).padStart(2, "0");
    return `${pad(Math.floor(start / 60))}:${pad(start % 60)}-${pad(Math.floor(end / 60))}:${pad(end % 60)}`;
}

export function sectionForShotIndex(index: number, total: number): CommerceStoryboardSection {
    if (total <= 1 || index === 0) return "hook";
    if (index === total - 1) return "cta";
    if (total >= 4 && index === 1) return "intro";
    return "proof";
}

export function normalizeScriptSectionValue(
    raw: string | null | undefined,
    index: number,
    total: number,
): CommerceStoryboardSection {
    const value = (raw ?? "").trim().toLowerCase();
    if ((COMMERCE_SECTION_ORDER as string[]).includes(value)) return value as CommerceStoryboardSection;
    return sectionForShotIndex(index, total);
}

export function normalizeScriptSlotTypeValue(
    raw: string | null | undefined,
    _section?: string | null,
): CommerceStoryboardSlotType {
    const value = (raw ?? "").trim().toLowerCase();
    if (value === "live_action" || value === "ai_generated" || value === "product_pip") return value;
    return "live_action";
}

export function normalizeMediaKindValue(raw: string | null | undefined): CommerceMediaKind | "" {
    const value = (raw ?? "").trim().toLowerCase();
    if (value === "image" || value === "video") return value;
    return "";
}

export function defaultAIStyleForSection(section: string | null | undefined): string {
    switch ((section ?? "").trim().toLowerCase()) {
        case "hook":
            return "live_contrast";
        case "proof":
            return "3d_visual";
        case "cta":
            return "promo_hook";
        default:
            return "anime";
    }
}

export function defaultAIPositionForSection(section: string | null | undefined): { position: string; positionLabel: string } {
    switch ((section ?? "").trim().toLowerCase()) {
        case "hook":
            return { position: "opening_hook", positionLabel: "开头钩子" };
        case "proof":
            return { position: "proof", positionLabel: "卖点证明" };
        case "cta":
            return { position: "promo_hook", positionLabel: "促销钩子" };
        case "intro":
            return { position: "selling_point", positionLabel: "卖点可视化" };
        default:
            return { position: "custom", positionLabel: "自定义植入" };
    }
}

export function aiPositionLabel(position: string | null | undefined): string {
    const key = (position ?? "").trim();
    return COMMERCE_AI_POSITION_OPTIONS.find((option) => option.value === key)?.label ?? "自定义植入";
}

export function defaultAIPromptForSlot(slot: Pick<CommerceVideoSlot, "title" | "description" | "section">): string {
    const meta = commerceSectionMeta(slot.section);
    const title = slot.title.trim() || `${meta.shortLabel}画面`;
    const description = slot.description.trim() || title;
    return `竖屏 9:16 抖音带货短视频画面：${title}。${description}。画面主体清晰、节奏紧凑，符合「${meta.shortLabel}」段落情绪。`;
}

export function buildAIInsertionFromSlot(
    slot: CommerceVideoSlot,
    existing: CommerceAIInsertion[] = [],
): CommerceAIInsertion {
    const positionInfo = defaultAIPositionForSection(slot.section);
    const style = slot.aiStyle.trim() || defaultAIStyleForSection(slot.section);
    const existingIds = new Set(existing.map((item) => item.id));
    let id = `ai-${slot.id}`;
    let suffix = 2;
    while (existingIds.has(id)) {
        id = `ai-${slot.id}-${suffix}`;
        suffix += 1;
    }
    return {
        id,
        slotId: slot.id,
        shotNo: slot.shotNo,
        position: positionInfo.position,
        positionLabel: positionInfo.positionLabel,
        style,
        styleLabel: formatHookStyleLabel(style),
        title: `AI ${positionInfo.positionLabel}`,
        reason: `在「${slot.title.trim() || commerceSectionMeta(slot.section).shortLabel}」槽位插入 AI 生成画面，强化停留与卖点表达。`,
        prompt: slot.aiPrompt.trim(),
        mediaKind: normalizeMediaKindValue(slot.mediaKind) || "video",
        durationSec: normalizeSlotDurationSec(slot.durationSec),
    };
}

export function deriveVideoSlotsFromShots(version: CommerceScriptVersion): CommerceVideoSlot[] {
    const shots = version.shots ?? [];
    let cursor = 0;
    return shots.map((shot, index) => {
        const section = normalizeScriptSectionValue(shot.section, index, shots.length);
        const slotType = normalizeScriptSlotTypeValue(shot.slotType, section);
        const duration = normalizeSlotDurationSec(shot.durationSec);
        const startSec = cursor;
        cursor += duration;
        const title = shot.action?.trim() || shot.camera?.trim() || `${commerceSectionMeta(section).shortLabel}镜头`;
        const description = [shot.camera?.trim(), shot.action?.trim()].filter(Boolean).join(" · ");
        const slot: CommerceVideoSlot = {
            id: `slot-${index + 1}`,
            order: index + 1,
            shotNo: shot.shotNo?.trim() || String(index + 1).padStart(2, "0"),
            section,
            startSec,
            endSec: cursor,
            timeRange: formatScriptTimeRange(startSec, duration),
            durationSec: duration,
            slotType,
            title,
            description,
            spokenText: shot.spokenText ?? "",
            overlayText: shot.overlayHint ?? "",
            mediaKind: slotType === "ai_generated" ? "video" : "",
            aiStyle: "",
            aiPrompt: "",
        };
        if (slotType === "ai_generated") {
            slot.aiStyle = shot.aiStyle?.trim() || defaultAIStyleForSection(section);
            slot.aiPrompt = shot.aiPrompt?.trim() || defaultAIPromptForSlot(slot);
        }
        return slot;
    });
}

export function versionVideoSlots(version: CommerceScriptVersion): CommerceVideoSlot[] {
    const rawSlots = version.videoSlots ?? [];
    if (rawSlots.length === 0) return deriveVideoSlotsFromShots(version);
    const shots = version.shots ?? [];
    const usedIds = new Set<string>();
    let cursor = 0;
    return rawSlots.map((rawSlot, index) => {
        const shot = shots.find((item) => item.shotNo && item.shotNo === rawSlot.shotNo) ?? shots[index];
        const section = normalizeScriptSectionValue(rawSlot.section || shot?.section, index, rawSlots.length);
        const slotType = normalizeScriptSlotTypeValue(rawSlot.slotType || shot?.slotType, section);
        const duration = normalizeSlotDurationSec(rawSlot.durationSec || shot?.durationSec);
        const startSec = cursor;
        cursor += duration;
        let id = rawSlot.id?.trim() || `slot-${index + 1}`;
        let suffix = 2;
        while (usedIds.has(id)) {
            id = `${rawSlot.id?.trim() || `slot-${index + 1}`}-${suffix}`;
            suffix += 1;
        }
        usedIds.add(id);
        const title =
            rawSlot.title?.trim() ||
            shot?.action?.trim() ||
            shot?.camera?.trim() ||
            `${commerceSectionMeta(section).shortLabel}镜头`;
        const description =
            rawSlot.description?.trim() ||
            [shot?.camera?.trim(), shot?.action?.trim()].filter(Boolean).join(" · ");
        const slot: CommerceVideoSlot = {
            id,
            order: index + 1,
            shotNo: rawSlot.shotNo?.trim() || shot?.shotNo?.trim() || String(index + 1).padStart(2, "0"),
            section,
            startSec,
            endSec: cursor,
            timeRange: formatScriptTimeRange(startSec, duration),
            durationSec: duration,
            slotType,
            title,
            description,
            spokenText: rawSlot.spokenText ?? shot?.spokenText ?? "",
            overlayText: rawSlot.overlayText ?? shot?.overlayHint ?? "",
            mediaKind: slotType === "ai_generated" ? normalizeMediaKindValue(rawSlot.mediaKind) || "video" : "",
            aiStyle: "",
            aiPrompt: "",
        };
        if (slotType === "ai_generated") {
            slot.aiStyle = rawSlot.aiStyle?.trim() || shot?.aiStyle?.trim() || defaultAIStyleForSection(section);
            slot.aiPrompt = rawSlot.aiPrompt?.trim() || shot?.aiPrompt?.trim() || "";
        }
        return slot;
    });
}

export function versionOralScript(version: CommerceScriptVersion): string {
    const text = version.oralScript?.trim();
    if (text) return text;
    return (version.shots ?? [])
        .map((shot) => shot.spokenText?.trim() ?? "")
        .filter(Boolean)
        .join("\n");
}

export function versionAIInsertions(version: CommerceScriptVersion): CommerceAIInsertion[] {
    const slots = versionVideoSlots(version);
    const rawInsertions = version.aiInsertions ?? [];
    if (rawInsertions.length > 0) {
        return rawInsertions.map((insertion, index) => {
            const slot =
                slots.find((item) => item.id === insertion.slotId) ??
                slots.find((item) => item.shotNo === insertion.shotNo) ??
                slots[index];
            const section = slot?.section ?? "proof";
            const style = (insertion.style || slot?.aiStyle || "").trim() || defaultAIStyleForSection(section);
            const position = (insertion.position || defaultAIPositionForSection(section).position).trim();
            const positionLabel =
                insertion.positionLabel?.trim() || aiPositionLabel(position);
            return {
                ...insertion,
                slotId: insertion.slotId || slot?.id || "",
                shotNo: insertion.shotNo || slot?.shotNo || "",
                position,
                positionLabel,
                style,
                styleLabel: insertion.styleLabel?.trim() || formatHookStyleLabel(style),
                title: insertion.title?.trim() || `AI ${positionLabel}`,
                reason: insertion.reason?.trim() || "",
                prompt: insertion.prompt?.trim() || slot?.aiPrompt?.trim() || "",
                mediaKind:
                    normalizeMediaKindValue(insertion.mediaKind) ||
                    normalizeMediaKindValue(slot?.mediaKind) ||
                    "video",
                durationSec: normalizeSlotDurationSec(insertion.durationSec || slot?.durationSec),
            };
        });
    }
    const derived: CommerceAIInsertion[] = [];
    for (const slot of slots) {
        if (slot.slotType !== "ai_generated") continue;
        derived.push(buildAIInsertionFromSlot(slot, derived));
    }
    return derived;
}

export function scriptShotsToStoryboardShots(version: CommerceScriptVersion): CommerceStoryboardShot[] {
    const shots = version.shots ?? [];
    return shots.map((shot, index) => {
        const section = normalizeScriptSectionValue(shot.section, index, shots.length);
        const slotType = normalizeScriptSlotTypeValue(shot.slotType, section);
        return {
            id: `${version.id}-shot-${index + 1}`,
            order: index + 1,
            section,
            label: [shot.shotNo, shot.timeRange].filter((part) => part && part.trim()).join(" · ") || `镜头 ${index + 1}`,
            durationSec: shot.durationSec,
            cameraNote: shot.camera,
            actionNote: shot.action,
            spokenText: shot.spokenText,
            overlayText: shot.overlayHint,
            soundEffect: shot.soundEffect ?? "",
            slotType,
            aiSuggestions: [],
            candidates: [],
            selectedAssetId: "",
            productImageResourceId: "",
        };
    });
}

/** 阶段 2 提词器复用分镜提词器规则（时长估算、语速、字数统计同源）。 */
export function buildVersionTeleprompterScript(version: CommerceScriptVersion | null | undefined): TeleprompterScript {
    if (!version) return buildTeleprompterScript([]);
    return buildTeleprompterScript(scriptShotsToStoryboardShots(version));
}

export function scriptPlanSummary(plan: CommerceScriptPlan): string {
    return (plan.summary ?? "").trim();
}

export function scriptPlanOralScript(plan: CommerceScriptPlan): string {
    return (plan.oralScript ?? "").trim();
}

export function scriptPlanPublishCopies(plan: CommerceScriptPlan): string[] {
    return (plan.publishCopies ?? []).map((item) => item.trim()).filter(Boolean);
}

export function scriptPlanTopics(plan: CommerceScriptPlan): { required: string[]; optional: string[] } {
    const required = (plan.topics?.required ?? []).map((item) => item.trim()).filter(Boolean);
    const optional = (plan.topics?.optional ?? []).map((item) => item.trim()).filter(Boolean);
    return { required, optional };
}

export function buildScriptExportBaseName(version: CommerceScriptVersion | null | undefined): string {
    const raw = (version?.name ?? "带货脚本").trim().replace(/[\\/:*?"<>|\s]+/gu, "-").replace(/^-+|-+$/g, "");
    return raw || "带货脚本";
}

export function buildScriptPlainText(plan: CommerceScriptPlan, version: CommerceScriptVersion): string {
    const lines: string[] = [];
    lines.push(version.name || "带货脚本");
    if (version.angle.trim()) lines.push(`切入角度：${version.angle.trim()}`);
    if (version.summary.trim()) lines.push(`版本摘要：${version.summary.trim()}`);
    lines.push(`预计总时长：约 ${version.durationSec || 0} 秒`, "");
    const summary = scriptPlanSummary(plan);
    if (summary) lines.push("【文档总结】", summary, "");
    const oral = scriptPlanOralScript(plan);
    if (oral) lines.push("【一段式口播稿】", oral, "");
    if (plan.strategySummary.trim()) lines.push("【策略总览】", plan.strategySummary.trim(), "");
    const prep = plan.shootPrep;
    const prepLines = [
        prep.scene.trim() && `场景：${prep.scene.trim()}`,
        prep.outfit.trim() && `穿搭：${prep.outfit.trim()}`,
        prep.lighting.trim() && `灯光参数：${prep.lighting.trim()}`,
        prep.cameraParams.trim() && `手机参数：${prep.cameraParams.trim()}`,
        prep.audioNote.trim() && `收音：${prep.audioNote.trim()}`,
        prep.props.length > 0 && `道具：${prep.props.join("、")}`,
    ].filter(Boolean) as string[];
    if (prepLines.length > 0) lines.push("【拍摄准备】", ...prepLines, "");
    if (plan.complianceTips.length > 0) lines.push("【合规避坑】", ...plan.complianceTips.map((tip) => `- ${tip}`), "");
    const copies = scriptPlanPublishCopies(plan);
    if (copies.length > 0) {
        lines.push("【发布文案】", ...copies.map((copy, index) => `${index + 1}. ${copy}`), "");
    }
    const topics = scriptPlanTopics(plan);
    if (topics.required.length > 0 || topics.optional.length > 0) {
        lines.push("【话题】");
        if (topics.required.length > 0) lines.push(`必带：${topics.required.join(" ")}`);
        if (topics.optional.length > 0) lines.push(`可选：${topics.optional.join(" ")}`);
        lines.push("");
    }
    lines.push("【分镜脚本】");
    for (const shot of version.shots) {
        lines.push(
            `【${shot.shotNo}】${shot.timeRange || `${shot.durationSec}s`}（${shot.durationSec} 秒）`,
            `景别运镜：${shot.camera || "—"}`,
            `画面动作：${shot.action || "—"}`,
            `口播文案：${shot.spokenText || "—"}`,
            `花字/音效：${[shot.overlayHint, shot.soundEffect].map((part) => (part ?? "").trim()).filter(Boolean).join(" / ") || "—"}`,
            `证书位置：${(shot.certificateNote ?? "").trim() || "—"}`,
            "",
        );
    }
    return lines.join("\n").trim();
}

function buildBriefDigestLines(plan: CommerceScriptPlan): string[] {
    const digest = plan.briefDigest;
    if (!digest) return [];
    const lines: string[] = [];
    if (digest.brandName.trim()) lines.push(`- 品牌：${digest.brandName.trim()}`);
    if (digest.productName.trim()) lines.push(`- 商品：${digest.productName.trim()}`);
    if (digest.productLink.trim()) lines.push(`- 商品链接：${digest.productLink.trim()}`);
    const listLines: Array<[string, string[]]> = [
        ["必讲卖点", digest.requiredSellingPoints],
        ["可选卖点", digest.optionalSellingPoints],
        ["必拍镜头", digest.mustShootShots],
        ["创作方向", digest.directions],
        ["发布要求", digest.publishNotes],
        ["格式规格", digest.formatSpecs],
        ["合规要求", digest.complianceRules],
    ];
    for (const [label, items] of listLines) {
        const values = (items ?? []).map((item) => item.trim()).filter(Boolean);
        if (values.length > 0) lines.push(`- ${label}：${values.join("；")}`);
    }
    return lines;
}

export function buildScriptMarkdown(plan: CommerceScriptPlan, version: CommerceScriptVersion): string {
    const lines: string[] = [];
    lines.push(`# ${version.name}`, "");
    if (version.angle.trim()) lines.push(`切入角度：${version.angle.trim()}`);
    if (version.summary.trim()) lines.push(`版本摘要：${version.summary.trim()}`);
    lines.push(`预计总时长：约 ${version.durationSec || 0} 秒`, "");
    const briefLines = buildBriefDigestLines(plan);
    if (briefLines.length > 0) lines.push("## 商品 Brief 提炼", ...briefLines, "");
    const summary = scriptPlanSummary(plan);
    if (summary) lines.push("## 文档总结", summary, "");
    const oral = scriptPlanOralScript(plan);
    if (oral) lines.push("## 一段式口播稿", oral, "");
    if (plan.strategySummary.trim()) lines.push("## 策略总览", plan.strategySummary.trim(), "");
    const prep = plan.shootPrep;
    const prepLines = [
        prep.scene.trim() && `场景：${prep.scene.trim()}`,
        prep.outfit.trim() && `穿搭：${prep.outfit.trim()}`,
        prep.lighting.trim() && `灯光参数：${prep.lighting.trim()}`,
        prep.cameraParams.trim() && `手机参数：${prep.cameraParams.trim()}`,
        prep.audioNote.trim() && `收音：${prep.audioNote.trim()}`,
        prep.props.length > 0 && `道具：${prep.props.join("、")}`,
    ].filter(Boolean) as string[];
    if (prepLines.length > 0) lines.push("## 拍摄准备", ...prepLines, "");
    if (plan.complianceTips.length > 0) lines.push("## 合规避坑", ...plan.complianceTips.map((tip) => `- ${tip}`), "");
    const copies = scriptPlanPublishCopies(plan);
    if (copies.length > 0) lines.push("## 发布文案", ...copies.map((copy, index) => `${index + 1}. ${copy}`), "");
    const topics = scriptPlanTopics(plan);
    if (topics.required.length > 0 || topics.optional.length > 0) {
        lines.push("## 话题");
        if (topics.required.length > 0) lines.push(`- 必带：${topics.required.join(" ")}`);
        if (topics.optional.length > 0) lines.push(`- 可选：${topics.optional.join(" ")}`);
        lines.push("");
    }
    const oralScript = versionOralScript(version);
    lines.push("## 一、达人口播文案脚本", oralScript.trim() || oral || "—", "");
    lines.push("## 二、达人拍摄视频执行脚本", "### 分镜安排");
    version.shots.forEach((shot, index) => {
        const section = commerceSectionMeta(
            normalizeScriptSectionValue(shot.section, index, version.shots.length),
        ).shortLabel;
        lines.push(
            `【${shot.shotNo}】${shot.timeRange || `${shot.durationSec}s`}（${shot.durationSec} 秒｜${section}）`,
            `景别运镜：${shot.camera || "—"}`,
            `画面动作：${shot.action || "—"}`,
            `口播文案：${shot.spokenText || "—"}`,
            `花字/音效：${[shot.overlayHint, shot.soundEffect].map((part) => (part ?? "").trim()).filter(Boolean).join(" / ") || "—"}`,
            `证书位置：${(shot.certificateNote ?? "").trim() || "—"}`,
            "",
        );
    });
    const slots = versionVideoSlots(version);
    lines.push("### 槽位规划（时间轴）");
    if (slots.length > 0) {
        for (const slot of slots) {
            const meta = commerceSectionMeta(slot.section);
            const slotLabel = COMMERCE_SLOT_TYPE_OPTIONS.find((option) => option.value === slot.slotType)?.label ?? slot.slotType;
            lines.push(
                `- ${slot.timeRange}｜镜号 ${slot.shotNo}｜${meta.shortLabel}｜${slotLabel}｜${slot.title || "—"}${slot.description ? ` — ${slot.description}` : ""}`,
            );
        }
    } else {
        lines.push("（暂无槽位规划）");
    }
    lines.push("");
    const insertions = versionAIInsertions(version);
    lines.push("### AI 元素植入");
    if (insertions.length > 0) {
        for (const insertion of insertions) {
            lines.push(
                `- ${insertion.positionLabel}｜${insertion.styleLabel}｜${insertion.title}｜约 ${insertion.durationSec} 秒`,
                `  原因：${insertion.reason || "—"}`,
                `  提示词：${insertion.prompt || "—"}`,
            );
        }
    } else {
        lines.push("（本方案未规划 AI 元素植入）");
    }
    return lines.join("\n").trim();
}

export function downloadTextFile(filename: string, content: string, mimeType: string): void {
    if (typeof document === "undefined" || typeof URL === "undefined") {
        throw new Error("download_unavailable");
    }
    const blob = new Blob([content], { type: `${mimeType};charset=utf-8` });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = filename;
    anchor.rel = "noopener";
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    URL.revokeObjectURL(url);
}

export function formatHookStyle(style?: string | null): string {
    return formatHookStyleLabel(style);
}

export function updateEDLItem(
    edl: CommerceEDL,
    itemId: string,
    patch: Partial<CommerceEDLItem>,
): CommerceEDL {
    return {
        ...edl,
        items: edl.items.map((item) => (item.id === itemId ? { ...item, ...patch } : item)),
    };
}

export function findShotForEDLItem(item: CommerceEDLItem, shots: CommerceStoryboardShot[]): CommerceStoryboardShot | null {
    return shots.find((shot) => shot.id === item.shotId) ?? null;
}

export function edlItemTitle(item: CommerceEDLItem, shots: CommerceStoryboardShot[]): string {
    const shot = findShotForEDLItem(item, shots);
    const section = commerceSectionMeta(item.section).shortLabel;
    const label = shot?.label?.trim();
    return label ? `${section} · ${label}` : section;
}
