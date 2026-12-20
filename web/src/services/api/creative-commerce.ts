import { http } from "@/services/api/request";

/** 带货工作台外部抓取（商品解析 / 飞书文档）可能串联多个上游接口。 */
export const COMMERCE_FETCH_TIMEOUT_MS = 120_000;
/** AI 规划、钩子建议与素材生成提交可能等待模型响应。 */
export const COMMERCE_AI_TIMEOUT_MS = 180_000;
/** 原始素材语音识别与画面分析耗时较长。 */
export const COMMERCE_ANALYZE_TIMEOUT_MS = 300_000;
/** 多版本成片合成（ffmpeg）耗时最长。 */
export const COMMERCE_RENDER_TIMEOUT_MS = 600_000;

const COMMERCE_BASE = "/commerce";
const commerceProjectsPath = `${COMMERCE_BASE}/projects`;
const commerceProjectPath = (id: string) => `${commerceProjectsPath}/${encodeURIComponent(id)}`;

export type CommerceMediaKind = "image" | "video";

export type CommerceGoodsSKU = {
    skuId: string;
    name: string;
    price: number;
    dealPrice: number;
};

export type CommerceGoodsInfo = {
    productId: string;
    promotionId: string;
    shopId: string;
    title: string;
    shortTitle: string;
    category: string;
    price: number;
    originalPrice: number;
    sold: number;
    anchorSuffix: string;
    shopName: string;
    shopScore: number;
    commentCount: number;
    commentTags: string[];
    services: string[];
    logistics: string[];
    attributes: Record<string, string[]>;
    skus: CommerceGoodsSKU[];
    images: string[];
    detailImages: string[];
    importedImageResourceIds: string[];
    videoDesc: string;
    authorName: string;
    partial: boolean;
    notice: string;
};

export type CommerceBriefProfile = {
    productName: string;
    targetAudience: string;
    coreSellingPoints: string[];
    promoMechanism: string;
    creatorPersona: string;
    avoidWords: string[];
};

export type CommerceShootPrep = {
    scene: string;
    outfit: string;
    lighting: string;
    cameraParams: string;
    audioNote: string;
    props: string[];
};

export type CommerceScriptSlotType = "live_action" | "product_pip" | "ai_generated";

export type CommerceScriptSection = "hook" | "intro" | "proof" | "cta";

export type CommerceBriefDigest = {
    brandName: string;
    productName: string;
    productLink: string;
    requiredSellingPoints: string[];
    optionalSellingPoints: string[];
    mustShootShots: string[];
    directions: string[];
    publishNotes: string[];
    formatSpecs: string[];
    complianceRules: string[];
};

export type CommerceScriptShot = {
    shotNo: string;
    timeRange: string;
    durationSec: number;
    camera: string;
    action: string;
    spokenText: string;
    overlayHint: string;
    soundEffect?: string;
    certificateNote?: string;
    section?: CommerceScriptSection | (string & {});
    slotType?: CommerceScriptSlotType | (string & {});
    aiStyle?: string;
    aiPrompt?: string;
};

export type CommerceVideoSlot = {
    id: string;
    order: number;
    shotNo: string;
    section: string;
    startSec: number;
    endSec: number;
    timeRange: string;
    durationSec: number;
    slotType: CommerceScriptSlotType | (string & {});
    title: string;
    description: string;
    spokenText: string;
    overlayText: string;
    mediaKind: CommerceMediaKind | "";
    aiStyle: string;
    aiPrompt: string;
};

export type CommerceAIInsertion = {
    id: string;
    slotId: string;
    shotNo: string;
    position: string;
    positionLabel: string;
    style: CommerceHookStyle;
    styleLabel: string;
    title: string;
    reason: string;
    prompt: string;
    mediaKind: CommerceMediaKind;
    durationSec: number;
};

export type CommerceScriptVersion = {
    id: string;
    name: string;
    angle: string;
    summary: string;
    durationSec: number;
    oralScript?: string;
    shots: CommerceScriptShot[];
    videoSlots?: CommerceVideoSlot[];
    aiInsertions?: CommerceAIInsertion[];
};

export type CommerceScriptTopics = {
    required: string[];
    optional: string[];
};

export type CommerceScriptPlan = {
    summary?: string;
    oralScript?: string;
    briefDigest?: CommerceBriefDigest;
    strategySummary: string;
    shootPrep: CommerceShootPrep;
    complianceTips: string[];
    publishCopies?: string[];
    topics?: CommerceScriptTopics;
    versions: CommerceScriptVersion[];
};

export type CommerceHookStyle = "anime" | "live_contrast" | "3d_visual" | "promo_hook" | (string & {});

export type CommerceHookSuggestion = {
    id: string;
    style: CommerceHookStyle;
    styleLabel: string;
    title: string;
    reason: string;
    mediaKind: CommerceMediaKind;
    prompt: string;
    durationSec: number;
};

export type CommerceSlotCandidateStatus = "queued" | "running" | "succeeded" | "failed";

export type CommerceSlotCandidate = {
    id: string;
    taskId: string;
    resourceId: string;
    mediaKind: CommerceMediaKind;
    style: string;
    label: string;
    status: CommerceSlotCandidateStatus;
    selected: boolean;
    error?: string;
};

export type CommerceStoryboardSection = "hook" | "intro" | "proof" | "cta";

export type CommerceStoryboardSlotType = "live_action" | "ai_generated" | "product_pip";

export type CommerceStoryboardShot = {
    id: string;
    order: number;
    section: CommerceStoryboardSection;
    label: string;
    durationSec: number;
    cameraNote: string;
    actionNote: string;
    spokenText: string;
    overlayText: string;
    soundEffect: string;
    slotType: CommerceStoryboardSlotType;
    aiSuggestions: CommerceHookSuggestion[];
    candidates: CommerceSlotCandidate[];
    selectedAssetId: string;
    productImageResourceId: string;
};

export type CommerceEDLRemovedSegment = {
    sourceResourceId: string;
    startMs: number;
    endMs: number;
    reason: string;
    text: string;
};

/**
 * EDL 片段。`startMs` / `endMs` 指向 `sourceResourceId` 源素材内的裁剪区间，
 * 启用的片段按数组顺序在成片时间线上依次排列，实际时长 = (endMs - startMs) / speed。
 */
export type CommerceEDLItem = {
    id: string;
    shotId: string;
    section: CommerceStoryboardSection;
    kind: "ai_clip" | "live_clip" | "image_clip";
    sourceResourceId: string;
    startMs: number;
    endMs: number;
    speed: number;
    enabled: boolean;
    /** 原片时间；与片段一起裁剪、变速、停用，保留复选所需信息。 */
    sourceSubtitles?: CommerceEDLSubtitle[];
    spokenText: string;
    overlayText: string;
    pipResourceId: string;
    pipPosition: string;
};

/** 字幕/花字提示点，`startMs` / `endMs` 为成片时间线毫秒坐标；`highlight` 为 true 表示花字。 */
export type CommerceEDLSubtitle = {
    startMs: number;
    endMs: number;
    text: string;
    highlight: boolean;
};

export type CommerceEDL = {
    aspectRatio: string;
    targetFps: number;
    removedSegments: CommerceEDLRemovedSegment[];
    items: CommerceEDLItem[];
    subtitles: CommerceEDLSubtitle[];
    updatedAt: string;
};

export type CommerceOutputVideo = {
    id: string;
    variantLabel: string;
    hookCandidateId: string;
    resourceId: string;
    durationMs: number;
    width: number;
    height: number;
    burnedSubs: boolean;
    createdAt: string;
};

export type CommerceProject = {
    id: string;
    title: string;
    status: string;
    shareText: string;
    productId: string;
    goods: CommerceGoodsInfo | null;
    feishuUrl: string;
    briefText: string;
    profile: CommerceBriefProfile | null;
    scriptPlan: CommerceScriptPlan | null;
    selectedVersionId: string;
    storyboard: CommerceStoryboardShot[];
    rawVideoIds: string[];
    edl: CommerceEDL | null;
    outputs: CommerceOutputVideo[];
    shareToken?: string;
    createdAt: string;
    updatedAt: string;
};

export type CommerceProjectSummary = {
    id: string;
    title: string;
    status: string;
    productTitle: string;
    coverResourceId: string;
    outputCount: number;
    updatedAt: string;
};

export type CommerceCapabilities = {
    tikhubConfigured: boolean;
    justoneConfigured: boolean;
    asrConfigured: boolean;
    asrModel: string;
    ffmpeg: boolean;
    visionConfigured: boolean;
    videoModelConfigured: boolean;
    imageModelConfigured: boolean;
};

export type CommerceCreateProjectPayload = { title?: string };

export type CommerceUpdateProjectPayload = Partial<{
    title: string;
    status: string;
    shareText: string;
    productId: string;
    goods: CommerceGoodsInfo | null;
    feishuUrl: string;
    briefText: string;
    profile: CommerceBriefProfile | null;
    scriptPlan: CommerceScriptPlan | null;
    selectedVersionId: string;
    storyboard: CommerceStoryboardShot[];
    rawVideoIds: string[];
    edl: CommerceEDL | null;
}>;

export type CommerceParseGoodsPayload = { shareText: string };
export type CommerceFetchFeishuPayload = { url: string };
export type CommerceGeneratePlanPayload = { extraRequirements?: string };
export type CommerceSelectVersionPayload = { versionId: string };
export type CommerceSaveStoryboardPayload = { storyboard: CommerceStoryboardShot[] };
export type CommerceSuggestHooksPayload = { shotId: string };
export type CommerceGenerateSlotPayload = {
    shotId: string;
    style: string;
    label: string;
    mediaKind: CommerceMediaKind;
    prompt: string;
    durationSec?: number;
};
export type CommerceAnalyzeRawPayload = { rawVideoIds: string[] };
export type CommerceSaveEDLPayload = { edl: CommerceEDL };
export type CommerceRenderPayload = { hookCandidateIds?: string[]; variantLabel?: string };

export function getCommerceCapabilities(signal?: AbortSignal) {
    return http.get<CommerceCapabilities>(`${COMMERCE_BASE}/capabilities`, { signal });
}

export function listCommerceProjects(signal?: AbortSignal) {
    return http.get<{ projects: CommerceProjectSummary[] }>(commerceProjectsPath, { signal });
}

export function createCommerceProject(payload: CommerceCreateProjectPayload, signal?: AbortSignal) {
    return http.post<CommerceProject>(commerceProjectsPath, payload, { signal });
}

export function getCommerceProject(id: string, signal?: AbortSignal) {
    return http.get<CommerceProject>(commerceProjectPath(id), { signal });
}

export function updateCommerceProject(id: string, patch: CommerceUpdateProjectPayload, signal?: AbortSignal) {
    return http.put<CommerceProject>(commerceProjectPath(id), patch, { signal });
}

export function deleteCommerceProject(id: string, signal?: AbortSignal) {
    return http.delete<{ deleted: boolean }>(commerceProjectPath(id), { signal });
}

export function parseCommerceGoods(id: string, payload: CommerceParseGoodsPayload, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/parse-goods`, payload, {
        signal,
        timeout: COMMERCE_FETCH_TIMEOUT_MS,
    });
}

export function fetchCommerceFeishuDoc(id: string, payload: CommerceFetchFeishuPayload, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/fetch-feishu`, payload, {
        signal,
        timeout: COMMERCE_FETCH_TIMEOUT_MS,
    });
}

export function generateCommercePlan(id: string, payload: CommerceGeneratePlanPayload = {}, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/generate-plan`, payload, {
        signal,
        timeout: COMMERCE_AI_TIMEOUT_MS,
    });
}

export function selectCommerceScriptVersion(id: string, payload: CommerceSelectVersionPayload, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/select-version`, payload, { signal });
}

export function saveCommerceStoryboard(id: string, payload: CommerceSaveStoryboardPayload, signal?: AbortSignal) {
    return http.put<CommerceProject>(`${commerceProjectPath(id)}/storyboard`, payload, { signal });
}

export function suggestCommerceHooks(id: string, payload: CommerceSuggestHooksPayload, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/suggest-hooks`, payload, {
        signal,
        timeout: COMMERCE_AI_TIMEOUT_MS,
    });
}

export function generateCommerceSlotAsset(id: string, payload: CommerceGenerateSlotPayload, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/generate-slot`, payload, {
        signal,
        timeout: COMMERCE_AI_TIMEOUT_MS,
    });
}

export function syncCommerceSlotTasks(id: string, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/sync-slots`, {}, {
        signal,
        timeout: COMMERCE_FETCH_TIMEOUT_MS,
    });
}

export function analyzeCommerceRawVideos(id: string, payload: CommerceAnalyzeRawPayload, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/analyze-raw`, payload, {
        signal,
        timeout: COMMERCE_ANALYZE_TIMEOUT_MS,
    });
}

export function saveCommerceEDL(id: string, payload: CommerceSaveEDLPayload, signal?: AbortSignal) {
    return http.put<CommerceProject>(`${commerceProjectPath(id)}/edl`, payload, { signal });
}

export function renderCommerceVideos(id: string, payload: CommerceRenderPayload = {}, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/render`, payload, {
        signal,
        timeout: COMMERCE_RENDER_TIMEOUT_MS,
    });
}

export function createCommerceShare(id: string, signal?: AbortSignal) {
    return http.post<CommerceProject>(`${commerceProjectPath(id)}/share`, {}, { signal });
}

export function revokeCommerceShare(id: string, signal?: AbortSignal) {
    return http.delete<CommerceProject>(`${commerceProjectPath(id)}/share`, { signal });
}
