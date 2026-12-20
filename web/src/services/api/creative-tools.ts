import { http } from "@/services/api/request";

/** 本地媒体处理（ffmpeg / ASR / 视觉拆解）可能耗时较长，统一使用宽松超时。 */
export const CREATIVE_TOOLS_TIMEOUT_MS = 180_000;

const TOOLS_BASE = "/creative-tools";

export type ReferencePrompt = { productNote: string; extraNote: string };
export type ReferencePromptRequest = ReferencePrompt & { referenceVideo: string; productRefs: string[] };

export function optimizeReferencePrompt(payload: ReferencePromptRequest, signal?: AbortSignal) {
    return http.post<ReferencePrompt>(`${TOOLS_BASE}/reference-prompt`, payload, {
        signal,
        timeout: CREATIVE_TOOLS_TIMEOUT_MS,
    });
}

export type CreativeToolsCapabilities = {
    ffmpeg: boolean;
    asrConfigured: boolean;
    asrModel?: string;
    asrSource?: "stage_model" | "env" | "";
    visionConfigured: boolean;
    scriptBreakdownConfigured: boolean;
};

export type CreativeKeyframeMode = "scene" | "interval";

export type CreativeKeyframeRequest = {
    resourceId: string;
    mode: CreativeKeyframeMode;
    maxFrames: number;
    threshold?: number;
    intervalSeconds?: number;
};

export type CreativeKeyframeFrame = {
    index: number;
    resourceId: string;
    url: string;
    storageKey: string;
    width: number;
    height: number;
    bytes: number;
};

export type CreativeKeyframeResult = {
    source: {
        width: number;
        height: number;
        durationMs: number;
    };
    frames: CreativeKeyframeFrame[];
};

export type CreativeReframeRatio = "9:16" | "16:9" | "1:1" | "3:4" | "4:3";
export type CreativeReframeFit = "pad_blur" | "crop" | "pad_black";

export type CreativeReframeRequest = {
    resourceId: string;
    ratio: CreativeReframeRatio;
    fit: CreativeReframeFit;
};

export type CreativeReframeResult = {
    resourceId: string;
    url: string;
    storageKey: string;
    width: number;
    height: number;
    durationMs: number;
    bytes: number;
};

export type CreativeTranscribeRequest = {
    resourceId: string;
    language?: string;
};

export type CreativeTranscribeSegment = {
    start: number;
    end: number;
    text: string;
};

export type CreativeTranscribeResult = {
    text: string;
    language?: string;
    durationSeconds?: number;
    srt: string;
    segments: CreativeTranscribeSegment[];
};

export type CreativeScriptBreakdownCharacter = {
    name: string;
    description: string;
};

export type CreativeScriptBreakdownScene = {
    index: number;
    timeRange?: string;
    visual: string;
    dialogue: string;
    camera?: string;
    frameResourceId?: string;
};

export type CreativeScriptBreakdownFrame = {
    resourceId: string;
    url: string;
};

export type CreativeScriptBreakdownRequest = {
    resourceId: string;
    style?: string;
    maxFrames?: number;
};

export type CreativeScriptBreakdownResult = {
    title: string;
    summary: string;
    hook: string;
    characters: CreativeScriptBreakdownCharacter[];
    scenes: CreativeScriptBreakdownScene[];
    transcript?: string;
    frames: CreativeScriptBreakdownFrame[];
};

export function getCreativeToolsCapabilities(signal?: AbortSignal) {
    return http.get<CreativeToolsCapabilities>(`${TOOLS_BASE}/capabilities`, {
        signal,
        timeout: CREATIVE_TOOLS_TIMEOUT_MS,
    });
}

export function extractVideoKeyframes(payload: CreativeKeyframeRequest, signal?: AbortSignal) {
    return http.post<CreativeKeyframeResult>(`${TOOLS_BASE}/keyframes`, payload, {
        signal,
        timeout: CREATIVE_TOOLS_TIMEOUT_MS,
    });
}

export function reframeCreativeVideo(payload: CreativeReframeRequest, signal?: AbortSignal) {
    return http.post<CreativeReframeResult>(`${TOOLS_BASE}/reframe`, payload, {
        signal,
        timeout: CREATIVE_TOOLS_TIMEOUT_MS,
    });
}

export function transcribeCreativeMedia(payload: CreativeTranscribeRequest, signal?: AbortSignal) {
    return http.post<CreativeTranscribeResult>(`${TOOLS_BASE}/transcribe`, payload, {
        signal,
        timeout: CREATIVE_TOOLS_TIMEOUT_MS,
    });
}

export function breakdownCreativeScript(payload: CreativeScriptBreakdownRequest, signal?: AbortSignal) {
    return http.post<CreativeScriptBreakdownResult>(`${TOOLS_BASE}/script-breakdown`, payload, {
        signal,
        timeout: CREATIVE_TOOLS_TIMEOUT_MS,
    });
}
