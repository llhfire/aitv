import {
    analyzeCommerceRawVideos,
    createCommerceProject,
    createCommerceShare,
    deleteCommerceProject,
    fetchCommerceFeishuDoc,
    generateCommercePlan,
    generateCommerceSlotAsset,
    getCommerceProject,
    listCommerceProjects,
    parseCommerceGoods,
    renderCommerceVideos,
    revokeCommerceShare,
    saveCommerceEDL,
    saveCommerceStoryboard,
    selectCommerceScriptVersion,
    suggestCommerceHooks,
    syncCommerceSlotTasks,
    updateCommerceProject,
    type CommerceEDL,
    type CommerceGenerateSlotPayload,
    type CommerceProject,
    type CommerceRenderPayload,
    type CommerceScriptPlan,
    type CommerceUpdateProjectPayload,
} from "@/services/api/creative-commerce";
import { apiBaseURL } from "@/services/api/request";

function requiredText(value: string | undefined | null, message: string): string {
    const text = (value ?? "").trim();
    if (!text) throw new Error(message);
    return text;
}

export function createCommerceProjectFromTitle(title: string, signal?: AbortSignal): Promise<CommerceProject> {
    const normalized = (title ?? "").trim() || "未命名带货项目";
    return createCommerceProject({ title: normalized }, signal);
}

export function fetchCommerceProjectList(signal?: AbortSignal) {
    return listCommerceProjects(signal);
}

export function fetchCommerceProjectDetail(projectId: string, signal?: AbortSignal): Promise<CommerceProject> {
    return getCommerceProject(requiredText(projectId, "缺少带货项目 ID"), signal);
}

export function renameCommerceProject(projectId: string, title: string, signal?: AbortSignal): Promise<CommerceProject> {
    const nextTitle = requiredText(title, "项目名称不能为空");
    return updateCommerceProject(projectId, { title: nextTitle }, signal);
}

export function deleteCommerceProjectById(projectId: string, signal?: AbortSignal) {
    return deleteCommerceProject(requiredText(projectId, "缺少带货项目 ID"), signal);
}

export function parseGoodsForProject(projectId: string, shareText: string, signal?: AbortSignal): Promise<CommerceProject> {
    const text = requiredText(shareText, "请粘贴抖音分享文案、视频/商品链接或商品 ID");
    return parseCommerceGoods(projectId, { shareText: text }, signal);
}

export function importFeishuDocForProject(projectId: string, url: string, signal?: AbortSignal): Promise<CommerceProject> {
    const link = requiredText(url, "请填写公开飞书文档链接");
    return fetchCommerceFeishuDoc(projectId, { url: link }, signal);
}

export function saveBriefArchiveForProject(
    projectId: string,
    payload: CommerceUpdateProjectPayload,
    signal?: AbortSignal,
): Promise<CommerceProject> {
    return updateCommerceProject(projectId, payload, signal);
}

export function generatePlanForProject(projectId: string, extraRequirements: string, signal?: AbortSignal): Promise<CommerceProject> {
    const extra = (extraRequirements ?? "").trim();
    return generateCommercePlan(projectId, extra ? { extraRequirements: extra } : {}, signal);
}

export function selectScriptVersionForProject(projectId: string, versionId: string, signal?: AbortSignal): Promise<CommerceProject> {
    const id = requiredText(versionId, "请先选择一个脚本版本");
    return selectCommerceScriptVersion(projectId, { versionId: id }, signal);
}

export function saveScriptPlanForProject(
    projectId: string,
    scriptPlan: CommerceScriptPlan,
    signal?: AbortSignal,
): Promise<CommerceProject> {
    return updateCommerceProject(requiredText(projectId, "缺少带货项目 ID"), { scriptPlan }, signal);
}

export function createShareLinkForProject(projectId: string, signal?: AbortSignal): Promise<CommerceProject> {
    return createCommerceShare(requiredText(projectId, "缺少带货项目 ID"), signal);
}

export function revokeShareLinkForProject(projectId: string, signal?: AbortSignal): Promise<CommerceProject> {
    return revokeCommerceShare(requiredText(projectId, "缺少带货项目 ID"), signal);
}

/** 分享页由后端提供；开发环境通过 Vite 代理同源访问。 */
export function buildCommerceShareUrl(token: string): string {
    const clean = requiredText(token, "分享令牌为空");
    const path = `/s/commerce/${encodeURIComponent(clean)}`;
    let origin = "";
    if (/^https?:\/\//i.test(apiBaseURL)) {
        try {
            origin = new URL(apiBaseURL).origin;
        } catch {
            origin = "";
        }
    }
    if (!origin && typeof window !== "undefined" && window.location?.origin) {
        origin = window.location.origin;
    }
    return origin ? `${origin}${path}` : path;
}

export function saveStoryboardForProject(projectId: string, storyboard: CommerceProject["storyboard"], signal?: AbortSignal) {
    return saveCommerceStoryboard(projectId, { storyboard }, signal);
}

export function suggestHooksForShot(projectId: string, shotId: string, signal?: AbortSignal): Promise<CommerceProject> {
    return suggestCommerceHooks(projectId, { shotId: requiredText(shotId, "缺少镜头 ID") }, signal);
}

export function generateSlotAssetForShot(
    projectId: string,
    payload: CommerceGenerateSlotPayload,
    signal?: AbortSignal,
): Promise<CommerceProject> {
    const prompt = requiredText(payload.prompt, "请填写视觉 Prompt");
    return generateCommerceSlotAsset(
        projectId,
        {
            ...payload,
            prompt,
            label: payload.label?.trim() || payload.style,
        },
        signal,
    );
}

export function syncSlotTasksForProject(projectId: string, signal?: AbortSignal): Promise<CommerceProject> {
    return syncCommerceSlotTasks(projectId, signal);
}

export function analyzeRawVideosForProject(projectId: string, rawVideoIds: string[], signal?: AbortSignal): Promise<CommerceProject> {
    const ids = rawVideoIds.map((id) => id.trim()).filter(Boolean);
    if (ids.length === 0) throw new Error("请先上传或从素材库选择至少一条口播原片");
    return analyzeCommerceRawVideos(projectId, { rawVideoIds: ids }, signal);
}

export function saveEDLForProject(projectId: string, edl: CommerceEDL, signal?: AbortSignal): Promise<CommerceProject> {
    return saveCommerceEDL(projectId, { edl }, signal);
}

export function renderOutputsForProject(
    projectId: string,
    payload: CommerceRenderPayload = {},
    signal?: AbortSignal,
): Promise<CommerceProject> {
    const hookCandidateIds = (payload.hookCandidateIds ?? []).map((id) => id.trim()).filter(Boolean);
    const body: CommerceRenderPayload = {};
    if (hookCandidateIds.length > 0) body.hookCandidateIds = hookCandidateIds;
    const variantLabel = payload.variantLabel?.trim();
    if (variantLabel) body.variantLabel = variantLabel;
    return renderCommerceVideos(projectId, body, signal);
}

/** 先用当前剪辑草稿落库，再触发成片渲染，保证渲染读取的 EDL 与界面审阅一致。 */
export async function saveEDLAndRenderForProject(
    projectId: string,
    edl: CommerceEDL,
    payload: CommerceRenderPayload = {},
    signal?: AbortSignal,
): Promise<CommerceProject> {
    await saveEDLForProject(projectId, edl, signal);
    return renderOutputsForProject(projectId, payload, signal);
}

export async function saveRawVideosForProject(
    projectId: string,
    rawVideoIds: string[],
    signal?: AbortSignal,
): Promise<CommerceProject> {
    const ids = rawVideoIds.map((id) => id.trim()).filter(Boolean);
    return updateCommerceProject(projectId, { rawVideoIds: ids }, signal);
}

export async function readBriefTextFile(file: File): Promise<string> {
    if (!file || typeof file.name !== "string") throw new Error("请选择 .md 或 .txt 文档");
    const lower = file.name.toLowerCase();
    if (!lower.endsWith(".md") && !lower.endsWith(".txt")) {
        throw new Error("仅支持导入 .md 或 .txt 文本文件");
    }
    const text = await file.text();
    if (!text.trim()) throw new Error("文档内容为空，请检查文件后重试");
    return text;
}
