import { Check, Loader2, Plus, Save } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import type {
    CommerceHookSuggestion,
    CommerceSlotCandidate,
    CommerceStoryboardSection,
    CommerceStoryboardShot,
} from "@/services/api/creative-commerce";
import { useStageRequest } from "./commerce-stage-hooks";
import { CommerceStoryboardShotCard } from "./commerce-storyboard-shot-card";
import {
    applyShotSuggestions,
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    COMMERCE_SECTION_BADGE_CLASS,
    COMMERCE_SECTIONS,
    commerceErrorMessage,
    commerceSectionMeta,
    createStoryboardShot,
    hasPendingSlotCandidates,
    isAbortError,
    mergeServerSlotAssets,
    moveStoryboardShot,
    removeStoryboardShot,
    renumberStoryboardShots,
    selectSlotCandidate,
    sortStoryboardShots,
    updateStoryboardShot,
    type CommerceStageProps,
} from "./commerce-workbench-shared";
import {
    generateSlotAssetForShot,
    saveStoryboardForProject,
    suggestHooksForShot,
    syncSlotTasksForProject,
} from "./commerce-workbench-actions";

type Feedback = { tone: "info" | "success" | "warning" | "error"; text: string };

function cloneStoryboard(shots: CommerceStoryboardShot[]): CommerceStoryboardShot[] {
    return sortStoryboardShots(shots).map((shot) => ({
        ...shot,
        aiSuggestions: [...(shot.aiSuggestions ?? [])],
        candidates: [...(shot.candidates ?? [])],
    }));
}

export function CommerceStageStoryboard({ project, onProjectChange, onNext }: CommerceStageProps) {
    const { track } = useStageRequest();
    const [shots, setShots] = useState<CommerceStoryboardShot[]>(() => cloneStoryboard(project.storyboard));
    const shotsRef = useRef(shots);
    shotsRef.current = shots;
    const [busy, setBusy] = useState("");
    const [feedback, setFeedback] = useState<Feedback | null>(null);

    const pendingSync = useMemo(() => hasPendingSlotCandidates(shots), [shots]);
    const productImageResourceIds = useMemo(() => {
        const seen = new Set<string>();
        const result: string[] = [];
        for (const id of project.goods?.importedImageResourceIds ?? []) {
            const value = id.trim();
            if (!value || seen.has(value)) continue;
            seen.add(value);
            result.push(value);
        }
        return result;
    }, [project.goods]);

    useEffect(() => {
        if (!pendingSync) return;
        let disposed = false;
        let timer: ReturnType<typeof setTimeout> | undefined;
        let controller: AbortController | null = null;

        const release = () => {
            controller?.abort();
            controller = null;
        };
        const schedule = () => {
            if (disposed) return;
            timer = setTimeout(() => void tick(), 4000);
        };
        const tick = async () => {
            if (disposed) return;
            release();
            controller = new AbortController();
            try {
                const updated = await syncSlotTasksForProject(project.id, controller.signal);
                if (disposed || controller?.signal.aborted) return;
                onProjectChange(updated);
                setShots((prev) => mergeServerSlotAssets(prev, updated.storyboard ?? []));
            } catch (error) {
                if (!isAbortError(error)) {
                    // 网络短暂失败时静默等待下个周期重试，避免刷屏打断编排。
                }
            } finally {
                schedule();
            }
        };

        schedule();
        return () => {
            disposed = true;
            if (timer) clearTimeout(timer);
            release();
        };
    }, [pendingSync, project.id, onProjectChange]);

    const handleSuggestHooks = useCallback(
        async (shotId: string) => {
            setFeedback(null);
            try {
                const result = await track((signal) => suggestHooksForShot(project.id, shotId, signal));
                if (result.aborted) return;
                const updated = result.value;
                onProjectChange(updated);
                const serverShot = (updated.storyboard ?? []).find((shot) => shot.id === shotId);
                if (serverShot) {
                    setShots((prev) =>
                        mergeServerSlotAssets(
                            applyShotSuggestions(prev, shotId, serverShot.aiSuggestions ?? []),
                            [serverShot],
                        ),
                    );
                    setFeedback({
                        tone: serverShot.aiSuggestions?.length ? "success" : "info",
                        text: serverShot.aiSuggestions?.length
                            ? `已获取 ${serverShot.aiSuggestions.length} 条 AI 风格化钩子建议。`
                            : "暂未生成新的钩子建议，可调整该镜头口播词后重试。",
                    });
                }
            } catch (error) {
                setFeedback({ tone: "error", text: commerceErrorMessage(error, "获取 AI 钩子建议失败，请稍后重试。") });
            }
        },
        [onProjectChange, project.id, track],
    );

    const handleGenerateSuggestion = useCallback(
        async (shotId: string, suggestion: CommerceHookSuggestion, prompt: string) => {
            setFeedback(null);
            try {
                const result = await track((signal) =>
                    generateSlotAssetForShot(
                        project.id,
                        {
                            shotId,
                            style: suggestion.style,
                            label: suggestion.styleLabel || suggestion.title || suggestion.style,
                            mediaKind: suggestion.mediaKind,
                            prompt,
                            durationSec: suggestion.durationSec,
                        },
                        signal,
                    ),
                );
                if (result.aborted) return;
                const updated = result.value;
                onProjectChange(updated);
                setShots((prev) => {
                    const marked = prev.map((shot) =>
                        shot.id === shotId ? { ...shot, slotType: "ai_generated" as const } : shot,
                    );
                    return mergeServerSlotAssets(marked, updated.storyboard ?? []);
                });
                setFeedback({ tone: "success", text: "已提交 AI 生成任务，候选素材就绪后会自动刷新。" });
            } catch (error) {
                setFeedback({ tone: "error", text: commerceErrorMessage(error, "提交 AI 镜头生成失败，请稍后重试。") });
            }
        },
        [onProjectChange, project.id, track],
    );

    function handleUpdateShot(shotId: string, patch: Partial<CommerceStoryboardShot>) {
        setShots((prev) => updateStoryboardShot(prev, shotId, patch));
    }

    function handleMoveShot(shotId: string, direction: "up" | "down") {
        setShots((prev) => moveStoryboardShot(prev, shotId, direction));
    }

    function handleDeleteShot(shotId: string) {
        setShots((prev) => removeStoryboardShot(prev, shotId));
    }

    function handleAddShot(section: CommerceStoryboardSection) {
        setShots((prev) => renumberStoryboardShots([...prev, createStoryboardShot(prev, section)]));
    }

    function handleSelectCandidate(shotId: string, candidate: CommerceSlotCandidate) {
        if (candidate.status !== "succeeded") return;
        setShots((prev) => prev.map((shot) => (shot.id === shotId ? selectSlotCandidate(shot, candidate) : shot)));
    }

    async function persistStoryboard(): Promise<boolean> {
        const ordered = renumberStoryboardShots(shotsRef.current);
        const result = await track((signal) => saveStoryboardForProject(project.id, ordered, signal));
        if (result.aborted) return false;
        const updated = result.value;
        onProjectChange(updated);
        setShots(cloneStoryboard(updated.storyboard ?? ordered));
        return true;
    }

    async function handleSave() {
        if (busy) return;
        setBusy("save");
        setFeedback(null);
        try {
            const saved = await persistStoryboard();
            if (saved) setFeedback({ tone: "success", text: "镜头编排已保存。" });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "保存编排失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleNext() {
        if (busy || shots.length === 0) return;
        setBusy("next");
        setFeedback(null);
        try {
            const saved = await persistStoryboard();
            if (saved) onNext();
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "保存编排失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    const orderedShots = sortStoryboardShots(shots);

    return (
        <div className="space-y-4">
            {feedback ? (
                <Callout tone={feedback.tone} onClose={() => setFeedback(null)}>
                    <span role="status" aria-live="polite">
                        {feedback.text}
                    </span>
                </Callout>
            ) : null}

            {pendingSync ? (
                <Callout tone="info">
                    <span className="inline-flex items-center gap-1.5">
                        <Loader2 className="size-3.5 animate-spin" aria-hidden />
                        有 AI 候选素材正在生成，系统每 4 秒自动同步最新进度。
                    </span>
                </Callout>
            ) : null}

            {orderedShots.length === 0 ? (
                <Callout tone="info" title="尚无分镜脚本">
                    可先在阶段 2 选定脚本版本自动带入分镜，或在下方各段落手动新增镜头。
                </Callout>
            ) : null}

            <div className="space-y-4">
                {COMMERCE_SECTIONS.map((sectionMeta) => {
                    const sectionShots = orderedShots.filter((shot) => shot.section === sectionMeta.section);
                    return (
                        <section key={sectionMeta.section} className="space-y-2.5 rounded-xl border border-border bg-surface-secondary/50 p-3 sm:p-4">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <div className="flex items-center gap-2">
                                    <span className={cn(COMMERCE_SECTION_BADGE_CLASS, sectionMeta.badgeClass)}>{sectionMeta.label}</span>
                                    <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">{sectionShots.length} 个镜头</span>
                                </div>
                                <button
                                    type="button"
                                    onClick={() => handleAddShot(sectionMeta.section)}
                                    disabled={Boolean(busy)}
                                    className={COMMERCE_SECONDARY_BUTTON_CLASS}
                                >
                                    <Plus className="size-3.5" aria-hidden />
                                    新增镜头
                                </button>
                            </div>

                            {sectionShots.length > 0 ? (
                                <div className="space-y-3">
                                    {sectionShots.map((shot, index) => (
                                        <CommerceStoryboardShotCard
                                            key={shot.id}
                                            shot={shot}
                                            section={commerceSectionMeta(shot.section).section}
                                            productImageResourceIds={productImageResourceIds}
                                            canMoveUp={index > 0}
                                            canMoveDown={index < sectionShots.length - 1}
                                            onUpdate={(patch) => handleUpdateShot(shot.id, patch)}
                                            onMove={(direction) => handleMoveShot(shot.id, direction)}
                                            onDelete={() => handleDeleteShot(shot.id)}
                                            onSelectProductImage={(resourceId) => handleUpdateShot(shot.id, { productImageResourceId: resourceId })}
                                            onSuggestHooks={() => handleSuggestHooks(shot.id)}
                                            onGenerateSuggestion={(suggestion, prompt) => handleGenerateSuggestion(shot.id, suggestion, prompt)}
                                            onSelectCandidate={(candidate) => handleSelectCandidate(shot.id, candidate)}
                                        />
                                    ))}
                                </div>
                            ) : (
                                <EmptyState
                                    size="compact"
                                    icon={Plus}
                                    title={`${sectionMeta.shortLabel}暂无镜头`}
                                    description="点击右上角「新增镜头」添加到该段落。"
                                />
                            )}
                        </section>
                    );
                })}
            </div>

            <div className="sticky bottom-0 z-10 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border bg-surface/95 p-3 shadow-sm backdrop-blur">
                <span className="text-[var(--fs-caption)] text-muted-foreground">
                    共 {orderedShots.length} 个镜头
                    {pendingSync ? " · 候选素材同步中" : ""}
                </span>
                <div className="flex flex-wrap items-center gap-2">
                    <button
                        type="button"
                        onClick={() => void handleSave()}
                        disabled={Boolean(busy)}
                        className={COMMERCE_SECONDARY_BUTTON_CLASS}
                    >
                        {busy === "save" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Save className="size-3.5" aria-hidden />}
                        保存编排
                    </button>
                    <button
                        type="button"
                        onClick={() => void handleNext()}
                        disabled={Boolean(busy) || orderedShots.length === 0}
                        title={orderedShots.length === 0 ? "请先新增至少一个镜头" : undefined}
                        className={COMMERCE_PRIMARY_BUTTON_CLASS}
                    >
                        {busy === "next" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Check className="size-3.5" aria-hidden />}
                        编排就绪，下一步上传口播原片
                    </button>
                </div>
            </div>
        </div>
    );
}

export default CommerceStageStoryboard;
