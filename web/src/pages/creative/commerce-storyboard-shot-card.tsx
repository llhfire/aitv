import { ArrowDown, ArrowUp, Check, Image as ImageIcon, Loader2, Sparkles, Trash2, Video } from "lucide-react";
import { useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { cn } from "@/lib/utils";
import { resourceFileUrl, resourceThumbnailUrl } from "@/services/api/resources";
import type {
    CommerceHookSuggestion,
    CommerceSlotCandidate,
    CommerceStoryboardSection,
    CommerceStoryboardShot,
} from "@/services/api/creative-commerce";
import {
    COMMERCE_INPUT_CLASS,
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    COMMERCE_SECTION_BADGE_CLASS,
    COMMERCE_SLOT_TYPE_OPTIONS,
    COMMERCE_TEXTAREA_CLASS,
    commerceSectionMeta,
    formatHookStyle,
    isCandidateSelected,
} from "./commerce-workbench-shared";

export type CommerceStoryboardShotCardProps = {
    shot: CommerceStoryboardShot;
    section: CommerceStoryboardSection;
    productImageResourceIds: string[];
    canMoveUp: boolean;
    canMoveDown: boolean;
    onUpdate: (patch: Partial<CommerceStoryboardShot>) => void;
    onMove: (direction: "up" | "down") => void;
    onDelete: () => void;
    onSelectProductImage: (resourceId: string) => void;
    onSuggestHooks: () => Promise<void>;
    onGenerateSuggestion: (suggestion: CommerceHookSuggestion, prompt: string) => Promise<void>;
    onSelectCandidate: (candidate: CommerceSlotCandidate) => void;
};

const CANDIDATE_STATUS_LABELS: Record<string, string> = {
    queued: "排队中",
    running: "生成中…",
    succeeded: "已生成",
    failed: "生成失败",
};

function CandidateStatusText({ status }: { status: string }) {
    const label = CANDIDATE_STATUS_LABELS[status] ?? status;
    return (
        <span
            className={cn(
                "inline-flex items-center gap-1 rounded-md border border-border px-1.5 py-0.5 text-[var(--fs-caption)] font-medium",
                status === "succeeded" && "text-status-success",
                status === "failed" && "text-status-error",
                status === "running" && "text-status-warning",
                (status === "queued" || !CANDIDATE_STATUS_LABELS[status]) && "text-muted-foreground",
            )}
        >
            {status === "queued" || status === "running" ? <Loader2 className="size-3 animate-spin" aria-hidden /> : null}
            {label}
        </span>
    );
}

export function CommerceStoryboardShotCard({
    shot,
    section,
    productImageResourceIds,
    canMoveUp,
    canMoveDown,
    onUpdate,
    onMove,
    onDelete,
    onSelectProductImage,
    onSuggestHooks,
    onGenerateSuggestion,
    onSelectCandidate,
}: CommerceStoryboardShotCardProps) {
    const [suggesting, setSuggesting] = useState(false);
    const [generatingId, setGeneratingId] = useState("");
    const [promptDrafts, setPromptDrafts] = useState<Record<string, string>>({});
    const meta = commerceSectionMeta(section);
    const suggestions = shot.aiSuggestions ?? [];
    const candidates = shot.candidates ?? [];
    const shotTitle = shot.label?.trim() || "未命名镜头";

    async function handleSuggest() {
        if (suggesting) return;
        setSuggesting(true);
        try {
            await onSuggestHooks();
        } finally {
            setSuggesting(false);
        }
    }

    async function handleGenerate(suggestion: CommerceHookSuggestion) {
        if (generatingId) return;
        const prompt = (promptDrafts[suggestion.id] ?? suggestion.prompt ?? "").trim();
        if (!prompt) return;
        setGeneratingId(suggestion.id);
        try {
            await onGenerateSuggestion(suggestion, prompt);
        } finally {
            setGeneratingId("");
        }
    }

    return (
        <article
            className="space-y-3 rounded-xl border border-border bg-surface p-3.5"
            aria-label={`${meta.shortLabel}镜头：${shotTitle}`}
            data-shot-id={shot.id}
        >
            <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
                    <span className={cn(COMMERCE_SECTION_BADGE_CLASS, meta.badgeClass)}>{meta.shortLabel}</span>
                    <label htmlFor={`commerce-shot-label-${shot.id}`} className="sr-only">
                        镜头名称
                    </label>
                    <input
                        id={`commerce-shot-label-${shot.id}`}
                        value={shot.label}
                        onChange={(event) => onUpdate({ label: event.target.value })}
                        placeholder="镜头名称"
                        className={`${COMMERCE_INPUT_CLASS} h-8 max-w-56 min-w-36 flex-1 py-1`}
                    />
                    <label htmlFor={`commerce-shot-duration-${shot.id}`} className="sr-only">
                        镜头时长（秒）
                    </label>
                    <div className="flex items-center gap-1">
                        <input
                            id={`commerce-shot-duration-${shot.id}`}
                            type="number"
                            min={1}
                            max={120}
                            step={1}
                            value={shot.durationSec}
                            onChange={(event) => {
                                const value = Number(event.target.value);
                                onUpdate({ durationSec: Number.isFinite(value) ? Math.min(120, Math.max(1, Math.round(value))) : 1 });
                            }}
                            className={`${COMMERCE_INPUT_CLASS} h-8 w-16 py-1 tabular-nums`}
                        />
                        <span className="text-[var(--fs-caption)] text-muted-foreground">秒</span>
                    </div>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                    <button
                        type="button"
                        aria-label={`上移 ${shotTitle}`}
                        title="上移"
                        disabled={!canMoveUp}
                        onClick={() => onMove("up")}
                        className="inline-flex size-7 items-center justify-center rounded-md border border-border bg-surface text-foreground transition-colors hover:bg-surface-hover disabled:opacity-35"
                    >
                        <ArrowUp className="size-3.5" aria-hidden />
                    </button>
                    <button
                        type="button"
                        aria-label={`下移 ${shotTitle}`}
                        title="下移"
                        disabled={!canMoveDown}
                        onClick={() => onMove("down")}
                        className="inline-flex size-7 items-center justify-center rounded-md border border-border bg-surface text-foreground transition-colors hover:bg-surface-hover disabled:opacity-35"
                    >
                        <ArrowDown className="size-3.5" aria-hidden />
                    </button>
                    <button
                        type="button"
                        aria-label={`删除 ${shotTitle}`}
                        title="删除镜头"
                        onClick={onDelete}
                        className="inline-flex size-7 items-center justify-center rounded-md border border-border bg-surface text-status-error transition-colors hover:bg-surface-hover"
                    >
                        <Trash2 className="size-3.5" aria-hidden />
                    </button>
                </div>
            </div>

            <div className="space-y-1.5">
                <span className="block text-[var(--fs-caption)] font-medium text-foreground">素材槽位类型</span>
                <SegmentedControl
                    value={shot.slotType}
                    onChange={(value) => onUpdate({ slotType: value })}
                    size="sm"
                    block
                    ariaLabel={`${shotTitle} 素材槽位类型`}
                    options={COMMERCE_SLOT_TYPE_OPTIONS.map((option) => ({ value: option.value, label: option.label }))}
                />
            </div>

            <div className="space-y-1.5">
                <span className="block text-[var(--fs-caption)] font-medium text-foreground">商品画中画主图</span>
                {productImageResourceIds.length > 0 ? (
                    <div className="flex flex-wrap items-center gap-2">
                        {productImageResourceIds.map((resourceId) => {
                            const active = shot.productImageResourceId === resourceId;
                            return (
                                <button
                                    key={resourceId}
                                    type="button"
                                    aria-pressed={active}
                                    aria-label={active ? "取消选择该商品主图" : "设为该镜头的商品画中画主图"}
                                    onClick={() => onSelectProductImage(active ? "" : resourceId)}
                                    className={cn(
                                        "relative size-14 overflow-hidden rounded-lg border bg-surface-secondary transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                                        active ? "border-primary ring-1 ring-primary" : "border-border hover:border-foreground/30",
                                    )}
                                >
                                    <img
                                        src={resourceThumbnailUrl(resourceId)}
                                        alt="商品主图"
                                        loading="lazy"
                                        decoding="async"
                                        className="h-full w-full object-cover"
                                    />
                                    {active ? (
                                        <span className="absolute right-0.5 top-0.5 flex size-4 items-center justify-center rounded-full bg-primary text-primary-foreground">
                                            <Check className="size-2.5" aria-hidden />
                                        </span>
                                    ) : null}
                                </button>
                            );
                        })}
                    </div>
                ) : (
                    <p className="text-[var(--fs-caption)] text-muted-foreground">
                        阶段 1 尚未入库商品主图；解析商品后即可点选作为画中画。
                    </p>
                )}
            </div>

            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                <div className="sm:col-span-2">
                    <label htmlFor={`commerce-shot-spoken-${shot.id}`} className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground">
                        口播词
                    </label>
                    <textarea
                        id={`commerce-shot-spoken-${shot.id}`}
                        rows={2}
                        value={shot.spokenText}
                        onChange={(event) => onUpdate({ spokenText: event.target.value })}
                        placeholder="填写这一镜的口播文案"
                        className={COMMERCE_TEXTAREA_CLASS}
                    />
                </div>
                <div>
                    <label htmlFor={`commerce-shot-overlay-${shot.id}`} className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground">
                        花字文案
                    </label>
                    <input
                        id={`commerce-shot-overlay-${shot.id}`}
                        value={shot.overlayText}
                        onChange={(event) => onUpdate({ overlayText: event.target.value })}
                        placeholder="例如：控油持妆 12h"
                        className={COMMERCE_INPUT_CLASS}
                    />
                </div>
                <div>
                    <label htmlFor={`commerce-shot-camera-${shot.id}`} className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground">
                        景别 / 运镜
                    </label>
                    <input
                        id={`commerce-shot-camera-${shot.id}`}
                        value={shot.cameraNote}
                        onChange={(event) => onUpdate({ cameraNote: event.target.value })}
                        placeholder="例如：近景推镜"
                        className={COMMERCE_INPUT_CLASS}
                    />
                </div>
                <div className="sm:col-span-2">
                    <label htmlFor={`commerce-shot-action-${shot.id}`} className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground">
                        动作指引
                    </label>
                    <textarea
                        id={`commerce-shot-action-${shot.id}`}
                        rows={2}
                        value={shot.actionNote}
                        onChange={(event) => onUpdate({ actionNote: event.target.value })}
                        placeholder="描述出镜动作、产品展示方式与画面衔接"
                        className={COMMERCE_TEXTAREA_CLASS}
                    />
                </div>
                <div className="sm:col-span-2">
                    <label htmlFor={`commerce-shot-sfx-${shot.id}`} className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground">
                        音效 / 配乐提示
                    </label>
                    <input
                        id={`commerce-shot-sfx-${shot.id}`}
                        value={shot.soundEffect}
                        onChange={(event) => onUpdate({ soundEffect: event.target.value })}
                        placeholder="例如：叮一声 + 节奏鼓点"
                        className={COMMERCE_INPUT_CLASS}
                    />
                </div>
            </div>

            <div className="space-y-2 rounded-lg border border-border bg-surface-secondary p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                        <h4 className="text-[var(--fs-caption)] font-medium text-foreground">AI 编排教练 · 钩子建议</h4>
                        <p className="text-[var(--fs-caption)] text-muted-foreground">获取多风格视觉钩子方案，可微调 Prompt 后直接生成素材。</p>
                    </div>
                    <button
                        type="button"
                        onClick={() => void handleSuggest()}
                        disabled={suggesting}
                        className={COMMERCE_SECONDARY_BUTTON_CLASS}
                    >
                        {suggesting ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Sparkles className="size-3.5" aria-hidden />}
                        {suggesting ? "生成建议中…" : suggestions.length > 0 ? "刷新 AI 风格化建议" : "获取 AI 风格化建议"}
                    </button>
                </div>

                {suggestions.length > 0 ? (
                    <div className="space-y-2">
                        {suggestions.map((suggestion) => {
                            const draft = promptDrafts[suggestion.id] ?? suggestion.prompt ?? "";
                            const mediaLabel = suggestion.mediaKind === "video" ? "视频" : "图片";
                            const generating = generatingId === suggestion.id;
                            return (
                                <div key={suggestion.id} className="space-y-2 rounded-lg border border-border bg-surface p-2.5">
                                    <div className="flex flex-wrap items-center gap-2">
                                        <span className="rounded-md border border-border bg-surface-secondary px-1.5 py-0.5 text-[var(--fs-caption)] font-medium text-foreground">
                                            {suggestion.styleLabel || formatHookStyle(suggestion.style)}
                                        </span>
                                        <span className="text-[var(--fs-body)] font-medium text-foreground">{suggestion.title || "钩子方案"}</span>
                                        <span className="ml-auto inline-flex items-center gap-1 text-[var(--fs-caption)] text-muted-foreground">
                                            {suggestion.mediaKind === "video" ? <Video className="size-3.5" aria-hidden /> : <ImageIcon className="size-3.5" aria-hidden />}
                                            {mediaLabel} · {suggestion.durationSec || 4} 秒
                                        </span>
                                    </div>
                                    {suggestion.reason ? (
                                        <p className="text-[var(--fs-caption)] leading-relaxed text-muted-foreground">推荐理由：{suggestion.reason}</p>
                                    ) : null}
                                    <label htmlFor={`commerce-hook-prompt-${shot.id}-${suggestion.id}`} className="block text-[var(--fs-caption)] font-medium text-foreground">
                                        视觉 Prompt（可微调）
                                    </label>
                                    <textarea
                                        id={`commerce-hook-prompt-${shot.id}-${suggestion.id}`}
                                        rows={2}
                                        value={draft}
                                        onChange={(event) =>
                                            setPromptDrafts((prev) => ({ ...prev, [suggestion.id]: event.target.value }))
                                        }
                                        className={COMMERCE_TEXTAREA_CLASS}
                                        disabled={generating}
                                    />
                                    <button
                                        type="button"
                                        onClick={() => void handleGenerate(suggestion)}
                                        disabled={Boolean(generatingId) || !draft.trim()}
                                        className={COMMERCE_PRIMARY_BUTTON_CLASS}
                                    >
                                        {generating ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Sparkles className="size-3.5" aria-hidden />}
                                        {generating ? "已提交生成…" : "用 AI 生成该镜头"}
                                    </button>
                                </div>
                            );
                        })}
                    </div>
                ) : (
                    <p className="text-[var(--fs-caption)] text-muted-foreground">
                        暂无钩子建议，点击「获取 AI 风格化建议」查看动漫风、真人强反差、3D 成分可视化与强促销钩子方案。
                    </p>
                )}
            </div>

            <div className="space-y-2">
                <div className="flex items-center justify-between gap-2">
                    <h4 className="text-[var(--fs-caption)] font-medium text-foreground">候选素材托盘（{candidates.length}）</h4>
                    <span className="text-[var(--fs-caption)] text-muted-foreground">同槽位保留多候选，阶段 4 可批量测流</span>
                </div>
                {candidates.length > 0 ? (
                    <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                        {candidates.map((candidate) => {
                            const selected = isCandidateSelected(shot, candidate);
                            const ready = candidate.status === "succeeded" && Boolean(candidate.resourceId);
                            const label = candidate.label?.trim() || formatHookStyle(candidate.style) || "候选素材";
                            return (
                                <button
                                    key={candidate.id}
                                    type="button"
                                    aria-pressed={selected}
                                    disabled={!ready}
                                    onClick={() => onSelectCandidate(candidate)}
                                    className={cn(
                                        "flex flex-col overflow-hidden rounded-lg border bg-surface text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default",
                                        selected ? "border-primary ring-1 ring-primary" : "border-border",
                                        ready && !selected && "hover:bg-surface-hover",
                                    )}
                                >
                                    <div className="relative flex aspect-video w-full items-center justify-center overflow-hidden bg-surface-secondary">
                                        {ready ? (
                                            candidate.mediaKind === "video" ? (
                                                <video
                                                    src={resourceFileUrl(candidate.resourceId)}
                                                    muted
                                                    playsInline
                                                    preload="metadata"
                                                    className="h-full w-full object-cover"
                                                    aria-label={`候选视频：${label}`}
                                                />
                                            ) : (
                                                <img
                                                    src={resourceThumbnailUrl(candidate.resourceId)}
                                                    alt={`候选图片：${label}`}
                                                    loading="lazy"
                                                    decoding="async"
                                                    className="h-full w-full object-cover"
                                                />
                                            )
                                        ) : candidate.status === "failed" ? (
                                            <span className="px-2 text-center text-[var(--fs-caption)] text-status-error">生成失败</span>
                                        ) : (
                                            <Loader2 className="size-5 animate-spin text-muted-foreground" aria-hidden />
                                        )}
                                        {selected ? (
                                            <span className="absolute right-1 top-1 inline-flex items-center gap-0.5 rounded bg-primary px-1.5 py-0.5 text-[var(--fs-caption)] font-medium text-primary-foreground">
                                                <Check className="size-3" aria-hidden />
                                                当前选用
                                            </span>
                                        ) : null}
                                    </div>
                                    <div className="space-y-1 p-2">
                                        <div className="flex items-center justify-between gap-1">
                                            <span className="truncate text-[var(--fs-caption)] font-medium text-foreground" title={label}>
                                                {label}
                                            </span>
                                            <span className="shrink-0 text-[var(--fs-caption)] text-muted-foreground">
                                                {candidate.mediaKind === "video" ? "视频" : "图片"}
                                            </span>
                                        </div>
                                        <CandidateStatusText status={candidate.status} />
                                        {candidate.error ? (
                                            <p className="line-clamp-2 text-[var(--fs-caption)] text-status-error" title={candidate.error}>
                                                {candidate.error}
                                            </p>
                                        ) : null}
                                    </div>
                                </button>
                            );
                        })}
                    </div>
                ) : (
                    <p className="rounded-lg border border-dashed border-border px-3 py-3 text-center text-[var(--fs-caption)] text-muted-foreground">
                        还没有候选素材，使用上方 AI 钩子建议生成后会出现在这里。
                    </p>
                )}
            </div>
        </article>
    );
}

export default CommerceStoryboardShotCard;
