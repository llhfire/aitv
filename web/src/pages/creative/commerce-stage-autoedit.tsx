import { Loader2, Save, Scissors, Sparkles, Wand2, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { CreativeMediaPicker, type CreativeMediaResource } from "@/components/creative/creative-media-picker";
import { Callout } from "@/components/ui/product/callout";
import { listCreativeLibrary } from "@/services/api/creative-library";
import type { CommerceCapabilities, CommerceEDL, CommerceStoryboardShot } from "@/services/api/creative-commerce";
import { resourceFileUrl, resourceThumbnailUrl } from "@/services/api/resources";
import { CommerceEdlPanel } from "./commerce-edl-panel";
import { CommerceOutputsGrid } from "./commerce-outputs-grid";
import { useStageRequest } from "./commerce-stage-hooks";
import { summarizeEDLStats } from "./commerce-timeline-bridge";
import {
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    collectHookCandidates,
    commerceErrorMessage,
    formatHookStyle,
    formatSeconds,
    isAbortError,
    type CommerceFeedback,
    type CommerceStageProps,
} from "./commerce-workbench-shared";
import {
    analyzeRawVideosForProject,
    saveEDLAndRenderForProject,
    saveEDLForProject,
    saveRawVideosForProject,
} from "./commerce-workbench-actions";

function cloneEDL(edl: CommerceEDL): CommerceEDL {
    return {
        ...edl,
        removedSegments: (edl.removedSegments ?? []).map((segment) => ({ ...segment })),
        items: (edl.items ?? []).map((item) => ({ ...item })),
        subtitles: (edl.subtitles ?? []).map((cue) => ({ ...cue })),
    };
}

export type CommerceStageAutoEditProps = Pick<CommerceStageProps, "project" | "onProjectChange"> & {
    capabilities?: CommerceCapabilities | null;
};

export function CommerceStageAutoEdit({ project, onProjectChange, capabilities }: CommerceStageAutoEditProps) {
    const { track } = useStageRequest();
    const [feedback, setFeedback] = useState<CommerceFeedback | null>(null);
    const [busy, setBusy] = useState("");
    const [rawVideoIds, setRawVideoIds] = useState<string[]>(() => [...(project.rawVideoIds ?? [])]);
    const rawVideoIdsRef = useRef(rawVideoIds);
    rawVideoIdsRef.current = rawVideoIds;
    const rawSaveVersion = useRef(0);
    const [edlDraft, setEdlDraft] = useState<CommerceEDL | null>(() => (project.edl ? cloneEDL(project.edl) : null));
    const edlDraftRef = useRef(edlDraft);
    edlDraftRef.current = edlDraft;

    const [resources, setResources] = useState<CreativeMediaResource[]>([]);
    const [resourcePage, setResourcePage] = useState(1);
    const [hasNextResources, setHasNextResources] = useState(false);
    const [libraryError, setLibraryError] = useState("");

    const hookCandidates = useMemo(() => collectHookCandidates(project.storyboard), [project.storyboard]);
    const [selectedHookIds, setSelectedHookIds] = useState<string[]>(() =>
        collectHookCandidates(project.storyboard).map((entry) => entry.candidate.id),
    );

    useEffect(() => {
        const validIds = new Set(hookCandidates.map((entry) => entry.candidate.id));
        setSelectedHookIds((prev) => {
            const kept = prev.filter((id) => validIds.has(id));
            if (kept.length > 0) return kept;
            return hookCandidates.map((entry) => entry.candidate.id);
        });
    }, [hookCandidates]);

    const loadResources = useCallback(async (page: number, signal?: AbortSignal) => {
        const data = await listCreativeLibrary(page, signal);
        setResources((data.resources ?? []) as CreativeMediaResource[]);
        setResourcePage(page);
        setHasNextResources(data.hasNext === true);
        setLibraryError("");
    }, []);

    useEffect(() => {
        const controller = new AbortController();
        void loadResources(1, controller.signal).catch((error) => {
            if (isAbortError(error) || controller.signal.aborted) return;
            setLibraryError(commerceErrorMessage(error, "素材库读取失败，请稍后重试。"));
        });
        return () => controller.abort();
    }, [loadResources]);

    async function handleRawVideosChange(nextIds: string[]) {
        const normalized = nextIds.map((id) => id.trim()).filter(Boolean);
        const previous = rawVideoIdsRef.current;
        if (normalized.length === previous.length && normalized.every((id, index) => id === previous[index])) return;
        rawVideoIdsRef.current = normalized;
        setRawVideoIds(normalized);
        setFeedback(null);
        const version = ++rawSaveVersion.current;
        try {
            const result = await track((signal) => saveRawVideosForProject(project.id, normalized, signal));
            if (result.aborted || version !== rawSaveVersion.current) return;
            onProjectChange(result.value);
        } catch (error) {
            if (version !== rawSaveVersion.current) return;
            rawVideoIdsRef.current = previous;
            setRawVideoIds(previous);
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "口播原片列表保存失败，请稍后重试。") });
        }
    }

    async function handleAnalyze() {
        if (busy) return;
        if (rawVideoIdsRef.current.length === 0) {
            setFeedback({ tone: "warning", text: "请先上传或从素材库选择至少一条口播原片。" });
            return;
        }
        setBusy("analyze");
        setFeedback(null);
        try {
            const result = await track((signal) => analyzeRawVideosForProject(project.id, rawVideoIdsRef.current, signal));
            if (result.aborted) return;
            const updated = result.value;
            onProjectChange(updated);
            if (updated.edl) {
                setEdlDraft(cloneEDL(updated.edl));
                const stats = summarizeEDLStats(updated.edl);
                setFeedback({
                    tone: "success",
                    text: `AI 去气口对齐完成：保留 ${stats.keptClipCount} 段，自动剔除 ${stats.removedSegmentCount} 段气口 / NG，预估成片 ${formatSeconds(stats.totalDurationSec)}。`,
                });
            } else {
                setEdlDraft(null);
                setFeedback({ tone: "warning", text: "对齐请求已完成，但未返回可用的剪辑方案，请检查原片口播内容后重试。" });
            }
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "AI 去气口对齐失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleSaveEDL() {
        if (busy || !edlDraftRef.current) return;
        setBusy("save-edl");
        setFeedback(null);
        try {
            const result = await track((signal) => saveEDLForProject(project.id, edlDraftRef.current as CommerceEDL, signal));
            if (result.aborted) return;
            onProjectChange(result.value);
            if (result.value.edl) setEdlDraft(cloneEDL(result.value.edl));
            setFeedback({ tone: "success", text: "剪辑方案已保存。" });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "保存剪辑方案失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleRender() {
        if (busy || !edlDraftRef.current) return;
        setBusy("render");
        setFeedback(null);
        try {
            const result = await track((signal) =>
                saveEDLAndRenderForProject(project.id, edlDraftRef.current as CommerceEDL, {}, signal),
            );
            if (result.aborted) return;
            const updated = result.value;
            onProjectChange(updated);
            if (updated.edl) setEdlDraft(cloneEDL(updated.edl));
            setFeedback({
                tone: "success",
                text: `已触发成片渲染，当前共有 ${updated.outputs?.length ?? 0} 条成片可预览与下载。`,
            });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "成片渲染失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleBatchRender() {
        if (busy || !edlDraftRef.current) return;
        const targetIds = hookCandidates
            .map((entry) => entry.candidate.id)
            .filter((id) => selectedHookIds.includes(id));
        if (targetIds.length === 0) {
            setFeedback({ tone: "warning", text: "请至少勾选一个 AI 钩子候选后再批量出片。" });
            return;
        }
        setBusy("render-hooks");
        setFeedback(null);
        try {
            const result = await track((signal) =>
                saveEDLAndRenderForProject(project.id, edlDraftRef.current as CommerceEDL, { hookCandidateIds: targetIds }, signal),
            );
            if (result.aborted) return;
            const updated = result.value;
            onProjectChange(updated);
            if (updated.edl) setEdlDraft(cloneEDL(updated.edl));
            setFeedback({
                tone: "success",
                text: `已提交 ${targetIds.length} 个钩子候选的批量测流渲染，当前共有 ${updated.outputs?.length ?? 0} 条成片。`,
            });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "批量换钩子渲染失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    function handleRemoveRawVideo(id: string) {
        void handleRawVideosChange(rawVideoIdsRef.current.filter((item) => item !== id));
    }

    const shots: CommerceStoryboardShot[] = project.storyboard;
    const selectedHooksSet = new Set(selectedHookIds);

    return (
        <div className="space-y-4">
            {feedback ? (
                <Callout tone={feedback.tone} onClose={() => setFeedback(null)}>
                    <span role="status" aria-live="polite">
                        {feedback.text}
                    </span>
                </Callout>
            ) : null}

            {capabilities?.asrConfigured === false ? (
                <Callout tone="warning" title="尚未配置语音转写模型">
                    「AI 去气口对齐编排」依赖语音转写识别口播内容，请前往
                    <a href="/admin/models" className="mx-1 font-medium text-primary underline underline-offset-2">
                        模型配置
                    </a>
                    配置并验证「语音转写」模型。
                </Callout>
            ) : null}

            {capabilities?.ffmpeg === false ? (
                <Callout tone="warning" title="本地 ffmpeg 不可用">
                    视频分析与成片渲染可能失败，请确认运行环境已安装可用的 ffmpeg。
                </Callout>
            ) : null}

            <section className="space-y-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
                <div>
                    <h2 className="text-[var(--fs-heading)] font-semibold text-foreground">口播原片接入</h2>
                    <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                        上传本地口播原片或从素材库多选已有视频，支持关联多条原片后再交给 AI 去气口对齐。
                    </p>
                </div>

                <CreativeMediaPicker
                    label="口播原片（可多条）"
                    hint="支持直接拖拽 / 上传本地视频，或从素材库多选已有口播原片。"
                    mediaKind="video"
                    maxSelect={8}
                    selectedIds={rawVideoIds}
                    onChange={(nextIds) => void handleRawVideosChange(nextIds)}
                    resources={resources}
                    page={resourcePage}
                    hasNext={hasNextResources}
                    onPageChange={(page) => {
                        void loadResources(page).catch((error) =>
                            setLibraryError(commerceErrorMessage(error, "素材列表读取失败，请稍后重试。")),
                        );
                    }}
                    onUploaded={() => loadResources(1)}
                    disabled={Boolean(busy)}
                    emptyText="暂无已关联口播原片，可上传本地视频或从素材库选择。"
                />

                {libraryError ? (
                    <Callout
                        tone="error"
                        action={
                            <button
                                type="button"
                                onClick={() => {
                                    void loadResources(resourcePage).catch((error) =>
                                        setLibraryError(commerceErrorMessage(error, "素材列表读取失败，请稍后重试。")),
                                    );
                                }}
                                className={COMMERCE_SECONDARY_BUTTON_CLASS}
                            >
                                重试
                            </button>
                        }
                    >
                        {libraryError}
                    </Callout>
                ) : null}

                <div className="space-y-2">
                    <h3 className="text-[var(--fs-body)] font-medium text-foreground">已关联原片（{rawVideoIds.length}）</h3>
                    {rawVideoIds.length > 0 ? (
                        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4">
                            {rawVideoIds.map((id, index) => (
                                <div key={id} className="relative overflow-hidden rounded-lg border border-border bg-surface-secondary">
                                    <video
                                        src={resourceFileUrl(id)}
                                        controls
                                        playsInline
                                        preload="metadata"
                                        className="w-full bg-background"
                                        style={{ aspectRatio: "9 / 16", objectFit: "contain" }}
                                        aria-label={`已关联口播原片 ${index + 1}`}
                                    />
                                    <div className="flex items-center justify-between gap-1 px-2 py-1.5">
                                        <span className="truncate font-mono text-[var(--fs-caption)] text-muted-foreground" title={id}>
                                            原片 #{index + 1}
                                        </span>
                                        <button
                                            type="button"
                                            onClick={() => handleRemoveRawVideo(id)}
                                            disabled={Boolean(busy)}
                                            aria-label={`移除原片 ${index + 1}`}
                                            title="移除原片"
                                            className="inline-flex size-6 shrink-0 items-center justify-center rounded-md border border-border bg-surface text-foreground transition-colors hover:bg-surface-hover disabled:opacity-45"
                                        >
                                            <X className="size-3.5" aria-hidden />
                                        </button>
                                    </div>
                                </div>
                            ))}
                        </div>
                    ) : (
                        <p className="rounded-lg border border-dashed border-border px-3 py-3 text-center text-[var(--fs-caption)] text-muted-foreground">
                            尚未关联口播原片，请先点击上方「上传视频」或「从素材库选择」。
                        </p>
                    )}
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3">
                    <span className="text-[var(--fs-caption)] text-muted-foreground">
                        已关联 {rawVideoIds.length} 条原片，将自动识别口播并剔除气口 / NG 片段
                    </span>
                    <button
                        type="button"
                        onClick={() => void handleAnalyze()}
                        disabled={Boolean(busy) || rawVideoIds.length === 0}
                        className={COMMERCE_PRIMARY_BUTTON_CLASS}
                    >
                        {busy === "analyze" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Wand2 className="size-3.5" aria-hidden />}
                        {busy === "analyze" ? "正在分析口播并生成剪辑方案…" : "AI 去气口对齐编排"}
                    </button>
                </div>
            </section>

            {edlDraft ? (
                <>
                    <CommerceEdlPanel edl={edlDraft} shots={shots} onChange={(next) => setEdlDraft(next)} />

                    <div className="sticky bottom-0 z-10 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-surface/95 p-3 shadow-sm backdrop-blur">
                        <span className="text-[var(--fs-caption)] text-muted-foreground">
                            预估成片 {formatSeconds(summarizeEDLStats(edlDraft).totalDurationSec)}
                        </span>
                        <div className="flex flex-wrap items-center gap-2">
                            <button
                                type="button"
                                onClick={() => void handleSaveEDL()}
                                disabled={Boolean(busy)}
                                className={COMMERCE_SECONDARY_BUTTON_CLASS}
                            >
                                {busy === "save-edl" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Save className="size-3.5" aria-hidden />}
                                保存剪辑方案
                            </button>
                            <button
                                type="button"
                                onClick={() => void handleRender()}
                                disabled={Boolean(busy)}
                                className={COMMERCE_PRIMARY_BUTTON_CLASS}
                            >
                                {busy === "render" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Sparkles className="size-3.5" aria-hidden />}
                                {busy === "render" ? "渲染中…" : "一键渲染成片"}
                            </button>
                        </div>
                    </div>

                    {hookCandidates.length >= 2 ? (
                        <section className="space-y-3 rounded-xl border border-border bg-surface p-4 sm:p-5">
                            <div>
                                <h2 className="text-[var(--fs-heading)] font-semibold text-foreground">批量换钩子测流</h2>
                                <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                                    开头 hook 槽位已有 {hookCandidates.length} 个已成功的 AI 钩子候选，勾选多个可一次产出多版 A/B 测流成片。
                                </p>
                            </div>
                            <ul className="space-y-2">
                                {hookCandidates.map((entry) => {
                                    const candidate = entry.candidate;
                                    const checked = selectedHooksSet.has(candidate.id);
                                    const label = candidate.label?.trim() || formatHookStyle(candidate.style) || "AI 钩子";
                                    return (
                                        <li key={candidate.id}>
                                            <label className="flex cursor-pointer items-center gap-2.5 rounded-lg border border-border bg-surface-secondary p-2.5 transition-colors hover:bg-surface-hover">
                                                <input
                                                    type="checkbox"
                                                    checked={checked}
                                                    onChange={(event) =>
                                                        setSelectedHookIds((prev) =>
                                                            event.target.checked
                                                                ? Array.from(new Set([...prev, candidate.id]))
                                                                : prev.filter((id) => id !== candidate.id),
                                                        )
                                                    }
                                                    className="size-4 shrink-0 accent-primary"
                                                />
                                                <img
                                                    src={resourceThumbnailUrl(candidate.resourceId)}
                                                    alt=""
                                                    loading="lazy"
                                                    decoding="async"
                                                    className="h-12 w-12 shrink-0 rounded-md border border-border object-cover"
                                                />
                                                <div className="min-w-0 flex-1">
                                                    <div className="truncate text-[var(--fs-body)] font-medium text-foreground">{label}</div>
                                                    <div className="text-[var(--fs-caption)] text-muted-foreground">
                                                        {entry.shotLabel} · {candidate.mediaKind === "video" ? "视频" : "图片"} · {formatHookStyle(candidate.style)}
                                                    </div>
                                                </div>
                                            </label>
                                        </li>
                                    );
                                })}
                            </ul>
                            <button
                                type="button"
                                onClick={() => void handleBatchRender()}
                                disabled={Boolean(busy) || selectedHookIds.length === 0}
                                className={COMMERCE_PRIMARY_BUTTON_CLASS}
                            >
                                {busy === "render-hooks" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Scissors className="size-3.5" aria-hidden />}
                                {busy === "render-hooks" ? "批量渲染中…" : `批量换钩子出多版成片（已选 ${selectedHookIds.length}）`}
                            </button>
                        </section>
                    ) : null}
                </>
            ) : null}

            <CommerceOutputsGrid project={project} edl={edlDraft} onFeedback={setFeedback} />
        </div>
    );
}

export default CommerceStageAutoEdit;
