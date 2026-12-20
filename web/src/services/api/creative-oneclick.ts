import { compactApiParams, http, serializeApiParams } from "@/services/api/request";

export type OneClickKind = "marketing-studio" | "drama-studio" | "ad-reference" | "ad-skit" | "voice-only" | "mediakit";
export type CoreStudioKind = "marketing-studio" | "drama-studio" | "ad-skit" | "ad-reference";

export type OneClickJob = {
    toolLabel?: string;
    id: string;
    kind: OneClickKind;
    status: string;
    stage?: string;
    title?: string;
    summary?: string;
    mode?: string;
    durationSec?: number;
    ratio?: string;
    creditTotal?: number;
    coverResourceId?: string;
    createdAt: string;
    updatedAt: string;
    error?: string;
};

export type OneClickQuote = {
    id: string;
    kind?: OneClickKind;
    total: number;
    status?: string;
    expiresAt: string;
};

export type OneClickQuoteLine = {
    name?: string;
    stage: string;
    price: number;
    model?: string;
};

export type TrialSettings = {
    mode: "reference" | "edit";
    keyframes: 0 | 2 | 3;
    note: string;
    captions: boolean;
};

export type ReplicaShot = Partial<TrialSettings> & {
    sourceIndex?: number;
    kind: "pass" | "still" | "video";
    startFrame: number;
    endFrame: number;
    seconds: number;
    index?: number;
};

export type ReplicaAsset = {
    step: string;
    resourceId: string;
    captionedResourceId?: string;
    versions?: string[];
    redoTotal?: number;
    restoreTotal?: number;
};

export type ReplicaRevision = {
    replicaStep: string;
    expectedResourceId: string;
    version?: string;
    maxCredits: number;
};

export type OneClickQuoteBundle = {
    supportsReplicaLimit?: boolean;
    replicaShots?: ReplicaShot[] | null;
    quote: OneClickQuote;
    lines: OneClickQuoteLine[];
    editSegments?: { startSec: number; endSec: number }[];
};

export type DramaCharacter = {
    key: string;
    name: string;
    appearance: string;
    persona: string;
};

export type DramaSegment = {
    scene: string;
    action: string;
    dialogue: string;
    cast: string[];
    product: boolean;
    durationSec: number;
};

export type DramaScript = {
    title: string;
    setting: string;
    sceneImagePrompt: string;
    characters: DramaCharacter[];
    segments: DramaSegment[];
};

export type DramaExisting = {
    characters?: Record<string, string>;
    scene?: string;
    shots?: string[];
};

export type DramaOperation = "all" | "assets" | "character" | "scene" | "shot" | "compose";

export type SkitPlan = {
    idea: string;
    productImagePrompt: string;
    videoPrompt: string;
    caption?: string;
};

export type OneClickJobResult = {
    media?: import("./creative-media-tools").MediaReport;
    script?: unknown;
    videoResourceId?: string;
    audioResourceId?: string;
    characters?: Record<string, string>;
    sceneResourceId?: string;
    shotResourceIds?: string[];
};

export type OneClickInputSummary = {
    mode?: string;
    ratio?: string;
    duration?: number;
    resolution?: string;
    productNote?: string;
    extraNote?: string;
    videoPrompt?: string;
    promptOverride?: string;
    productImagePrompt?: string;
    planIdea?: string;
    text?: string;
    style?: string;
    voiceText?: string;
    newVoice?: boolean;
    scriptTitle?: string;
    operation?: string;
    target?: string;
    productRefCount?: number;
    avatarRefCount?: number;
    referenceVideoCount?: number;
    audioRefCount?: number;
    editImageCount?: number;
    hasEditVideo?: boolean;
};

export type OneClickResumeLine = {
    name?: string;
    stage: string;
    price: number;
    model?: string;
};

export type OneClickJobResume = {
    available: boolean;
    total: number;
    lines?: OneClickResumeLine[];
};

export type OneClickJobDetail = {
    replicaShots?: ReplicaShot[] | null;
    replicaAssets?: ReplicaAsset[] | null;
    job: OneClickJob;
    result?: OneClickJobResult | null;
    inputSummary?: OneClickInputSummary;
    resume?: OneClickJobResume;
};

export type OneClickJobListResult = {
    jobs: OneClickJob[];
    total: number;
    page: number;
    pageSize: number;
    hasNext: boolean;
};

export type OneClickJobListQuery = {
    hidden?: boolean;
    kind?: OneClickKind;
    status?: string;
    q?: string;
    archived?: boolean;
    page?: number;
    pageSize?: number;
    signal?: AbortSignal;
};

export type OneClickHistoryEvent = {
    id: string;
    stage: string;
    status: string;
    createdAt: string;
    message?: string;
};

export type OneClickStepHistory = {
    name: string;
    status: string;
    startedAt: string;
    submissionRecordedAt?: string;
    finishedAt?: string;
    elapsedMillis?: number;
};

export type OneClickJobHistory = {
    events?: OneClickHistoryEvent[];
    steps?: OneClickStepHistory[];
};

export type SavedScriptOption<T> = {
    job: OneClickJob;
    title: string;
    value: T;
};

async function rawRequest<T>(url: string, method: "GET" | "POST" = "GET", data?: unknown, signal?: AbortSignal, timeout?: number): Promise<T> {
    const response = await http.raw<T>({ url, method, data, signal, ...(timeout ? { timeout } : {}) });
    return response.data;
}

export async function getOneClickCapabilities(signal?: AbortSignal): Promise<Record<string, boolean>> {
    const data = await rawRequest<{ available?: Record<string, boolean> }>("/oneclick/jobs/capabilities", "GET", undefined, signal);
    return data.available ?? {};
}

export async function listOneClickJobsPage(options: OneClickJobListQuery = {}): Promise<OneClickJobListResult> {
    const params = serializeApiParams(
        compactApiParams({
            kind: options.kind,
            status: options.status,
            q: options.q?.trim() || undefined,
            archived: options.archived ? 1 : undefined,
            page: options.page,
            pageSize: options.pageSize,
        }),
    ).toString();
    const base = options.hidden ? "/oneclick/jobs/hidden" : "/oneclick/jobs";
    const data = await rawRequest<Partial<OneClickJobListResult>>(`${base}${params ? `?${params}` : ""}`, "GET", undefined, options.signal);
    const jobs = data.jobs ?? [];
    const page = data.page ?? options.page ?? 1;
    const pageSize = data.pageSize ?? options.pageSize ?? Math.max(1, jobs.length);
    const total = data.total ?? jobs.length;
    return {
        jobs,
        total,
        page,
        pageSize,
        hasNext: data.hasNext ?? (page - 1) * pageSize + jobs.length < total,
    };
}

export async function listOneClickJobs(options?: { hidden?: boolean; signal?: AbortSignal }): Promise<OneClickJob[]> {
    const result = await listOneClickJobsPage({ hidden: options?.hidden, signal: options?.signal });
    return result.jobs;
}

export async function getOneClickJobDetail(id: string, signal?: AbortSignal): Promise<OneClickJobDetail> {
    return rawRequest<OneClickJobDetail>(`/oneclick/jobs/${encodeURIComponent(id)}`, "GET", undefined, signal);
}

export async function getOneClickJobHistory(id: string, signal?: AbortSignal): Promise<OneClickJobHistory> {
    return rawRequest<OneClickJobHistory>(`/oneclick/jobs/${encodeURIComponent(id)}/history`, "GET", undefined, signal);
}

// 首次报价会触发原视频画面分析（视觉模型抽帧识别命中片段），需要比普通请求更长的等待时间。
const ONE_CLICK_QUOTE_TIMEOUT_MS = 180_000;

export async function createOneClickQuote(kind: OneClickKind, input: unknown): Promise<OneClickQuoteBundle> {
    return rawRequest<OneClickQuoteBundle>("/oneclick/jobs/quotes", "POST", { kind, input }, undefined, ONE_CLICK_QUOTE_TIMEOUT_MS);
}

export async function getOneClickQuote(quoteId: string, signal?: AbortSignal): Promise<OneClickQuoteBundle> {
    return rawRequest<OneClickQuoteBundle>(`/oneclick/jobs/quotes/${encodeURIComponent(quoteId)}`, "GET", undefined, signal);
}

export async function confirmOneClickQuote(quoteId: string, maxCredits?: number): Promise<{ job: OneClickJob }> {
    const base = `/oneclick/jobs/quotes/${encodeURIComponent(quoteId)}`;
    return maxCredits === undefined
        ? rawRequest<{ job: OneClickJob }>(`${base}/confirm`, "POST")
        : rawRequest<{ job: OneClickJob }>(`${base}/confirm-limited`, "POST", { maxCredits });
}

export async function recoverOneClickJob(jobId: string): Promise<{ status: string }> {
    return rawRequest<{ status: string }>(`/oneclick/jobs/${encodeURIComponent(jobId)}/recover`, "POST");
}

export type ReferenceReviewAssets = { editMask: string; editCorrection: string };

export type ReplicaResume = ReplicaRevision | { maxCredits: number; approvedImages?: string[] };
export type ResumeOptions = ReferenceReviewAssets | ReplicaResume;

export async function resumeOneClickJob(jobId: string, assets?: ResumeOptions): Promise<{ job: OneClickJob }> {
    return rawRequest<{ job: OneClickJob }>(`/oneclick/jobs/${encodeURIComponent(jobId)}/resume`, "POST", assets);
}

export async function hideOneClickJob(jobId: string): Promise<{ hidden: boolean }> {
    return rawRequest<{ hidden: boolean }>(`/oneclick/jobs/${encodeURIComponent(jobId)}/hide`, "POST");
}

export async function restoreOneClickJob(jobId: string): Promise<{ hidden: boolean }> {
    return rawRequest<{ hidden: boolean }>(`/oneclick/jobs/${encodeURIComponent(jobId)}/restore`, "POST");
}

function asRecord(value: unknown): Record<string, unknown> | null {
    return value && typeof value === "object" && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
}

function asText(value: unknown, fallback = ""): string {
    return typeof value === "string" ? value : fallback;
}

export function normalizeDramaScript(raw: unknown): DramaScript | null {
    const record = asRecord(raw);
    if (!record) return null;
    const rawSegments = Array.isArray(record.segments) ? record.segments : [];
    if (rawSegments.length === 0) return null;
    const rawCharacters = Array.isArray(record.characters) ? record.characters : [];
    const characters: DramaCharacter[] = rawCharacters
        .map((item, index) => {
            const c = asRecord(item);
            if (!c) return null;
            const key = asText(c.key).trim() || `char_${index + 1}`;
            return {
                key,
                name: asText(c.name).trim() || `角色 ${index + 1}`,
                appearance: asText(c.appearance),
                persona: asText(c.persona),
            };
        })
        .filter((item): item is DramaCharacter => item !== null);
    const validKeys = new Set(characters.map((c) => c.key));
    const segments: DramaSegment[] = rawSegments
        .map((item) => {
            const s = asRecord(item);
            if (!s) return null;
            const duration = Number(s.durationSec ?? s.duration ?? 8);
            const cast = Array.isArray(s.cast)
                ? s.cast.filter((key): key is string => typeof key === "string" && validKeys.has(key))
                : [];
            return {
                scene: asText(s.scene),
                action: asText(s.action),
                dialogue: asText(s.dialogue),
                cast,
                product: Boolean(s.product),
                durationSec: Number.isFinite(duration) ? Math.min(15, Math.max(4, Math.round(duration))) : 8,
            };
        })
        .filter((item): item is DramaSegment => item !== null);
    if (segments.length === 0) return null;
    return {
        title: asText(record.title).trim() || "未命名短剧",
        setting: asText(record.setting),
        sceneImagePrompt: asText(record.sceneImagePrompt),
        characters,
        segments,
    };
}

export function normalizeSkitPlan(raw: unknown): SkitPlan | null {
    const record = asRecord(raw);
    if (!record) return null;
    const videoPrompt = asText(record.videoPrompt);
    const productImagePrompt = asText(record.productImagePrompt);
    const idea = asText(record.idea);
    if (!videoPrompt.trim() && !idea.trim()) return null;
    return {
        idea: idea.trim() || "未命名搞笑小剧场",
        productImagePrompt,
        videoPrompt,
        caption: asText(record.caption),
    };
}

export function isActiveOneClickStatus(status?: string): boolean {
    return status === "queued" || status === "running" || status === "submitting";
}

export function errorMessageOf(error: unknown, fallback = "操作失败，请稍后重试"): string {
    if (error instanceof Error && error.message.trim()) return error.message;
    return fallback;
}
