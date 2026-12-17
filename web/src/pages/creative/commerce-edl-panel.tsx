import { ChevronDown, ChevronUp, Scissors } from "lucide-react";
import { useState } from "react";

import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import type { CommerceEDL, CommerceEDLItem, CommerceStoryboardShot } from "@/services/api/creative-commerce";
import { resourceThumbnailUrl } from "@/services/api/resources";
import { summarizeEDLStats } from "./commerce-timeline-bridge";
import {
    COMMERCE_EDL_SPEED_OPTIONS,
    COMMERCE_INPUT_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    COMMERCE_SECTION_BADGE_CLASS,
    edlClipKindLabel,
    edlItemTitle,
    findShotForEDLItem,
    formatEdlTime,
    formatSeconds,
    removedSegmentReasonLabel,
    updateEDLItem,
} from "./commerce-workbench-shared";

export type CommerceEdlPanelProps = {
    edl: CommerceEDL;
    shots: CommerceStoryboardShot[];
    onChange: (next: CommerceEDL) => void;
};

function StatTile({ label, value }: { label: string; value: string }) {
    return (
        <div className="rounded-lg border border-border bg-surface-secondary px-3 py-2">
            <div className="text-[var(--fs-caption)] text-muted-foreground">{label}</div>
            <div className="mt-0.5 text-[var(--fs-body)] font-semibold tabular-nums text-foreground">{value}</div>
        </div>
    );
}

export function CommerceEdlPanel({ edl, shots, onChange }: CommerceEdlPanelProps) {
    const [removedOpen, setRemovedOpen] = useState(false);
    const stats = summarizeEDLStats(edl);
    const removedSegments = Array.isArray(edl.removedSegments) ? edl.removedSegments : [];
    const items = Array.isArray(edl.items) ? edl.items : [];

    function updateItem(itemId: string, patch: Partial<CommerceEDLItem>) {
        onChange(updateEDLItem(edl, itemId, patch));
    }

    return (
        <section className="space-y-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
            <div>
                <h2 className="text-[var(--fs-heading)] font-semibold text-foreground">EDL 剪辑审阅</h2>
                <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                    逐条确认保留片段、倍速、花字与画中画，确认后保存剪辑方案或直接渲染成片。
                </p>
            </div>

            <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-5">
                <StatTile label="预估成片时长" value={formatSeconds(stats.totalDurationSec)} />
                <StatTile label="保留片段" value={`${stats.keptClipCount} 段`} />
                <StatTile
                    label="自动剔除气口 / NG"
                    value={`${stats.removedSegmentCount} 段 · 省 ${formatSeconds(stats.removedSavedSec)}`}
                />
                <StatTile label="AI 钩子" value={`${stats.aiHookCount} 段`} />
                <StatTile label="花字提示" value={`${stats.highlightCount} 条`} />
            </div>

            <div className="rounded-lg border border-border bg-surface-secondary">
                <button
                    type="button"
                    aria-expanded={removedOpen}
                    onClick={() => setRemovedOpen((open) => !open)}
                    className="flex w-full items-center justify-between gap-2 px-3 py-2.5 text-left"
                >
                    <span className="inline-flex items-center gap-1.5 text-[var(--fs-caption)] font-medium text-foreground">
                        <Scissors className="size-3.5 text-muted-foreground" aria-hidden />
                        已自动剔除的气口 / NG 片段（{removedSegments.length}）
                    </span>
                    {removedOpen ? (
                        <ChevronUp className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                    ) : (
                        <ChevronDown className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                    )}
                </button>
                {removedOpen ? (
                    removedSegments.length > 0 ? (
                        <ul className="space-y-1.5 border-t border-border px-3 py-2.5">
                            {removedSegments.map((segment, index) => (
                                <li
                                    key={`${segment.sourceResourceId}-${segment.startMs}-${segment.endMs}-${index}`}
                                    className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[var(--fs-caption)]"
                                >
                                    <span className="rounded-md border border-border bg-surface px-1.5 py-0.5 font-medium text-foreground">
                                        {removedSegmentReasonLabel(segment.reason)}
                                    </span>
                                    <span className="tabular-nums text-muted-foreground">
                                        {formatEdlTime(segment.startMs)} – {formatEdlTime(segment.endMs)}
                                    </span>
                                    {segment.text?.trim() ? (
                                        <span className="min-w-0 break-words text-muted-foreground">「{segment.text.trim()}」</span>
                                    ) : null}
                                    {segment.sourceResourceId ? (
                                        <span className="ml-auto truncate font-mono text-[var(--fs-caption)] text-muted-foreground" title={segment.sourceResourceId}>
                                            源素材 {segment.sourceResourceId.slice(0, 8)}
                                        </span>
                                    ) : null}
                                </li>
                            ))}
                        </ul>
                    ) : (
                        <p className="border-t border-border px-3 py-2.5 text-[var(--fs-caption)] text-muted-foreground">
                            本次对齐未剔除任何气口或 NG 片段。
                        </p>
                    )
                ) : null}
            </div>

            {items.length === 0 ? (
                <EmptyState
                    size="compact"
                    icon={Scissors}
                    title="还没有可审阅的剪辑序列"
                    description="上传口播原片后点击「AI 去气口对齐编排」，系统会生成可交互剪辑序列。"
                />
            ) : (
                <ol className="space-y-2.5">
                    {items.map((item, index) => {
                        const shot = findShotForEDLItem(item, shots);
                        const pipFallback = shot?.productImageResourceId?.trim() || "";
                        const pipEnabled = Boolean(item.pipResourceId?.trim());
                        const pipPreviewId = item.pipResourceId?.trim() || pipFallback;
                        const speedOptions: Array<{ value: string; label: string }> = COMMERCE_EDL_SPEED_OPTIONS.map((option) => ({
                            value: option.value,
                            label: option.label,
                        }));
                        if (!speedOptions.some((option) => Number(option.value) === item.speed)) {
                            speedOptions.push({ value: String(item.speed), label: `${item.speed}x` });
                        }
                        return (
                            <li
                                key={item.id}
                                className={cn(
                                    "space-y-2.5 rounded-lg border border-border bg-surface p-3",
                                    !item.enabled && "bg-surface-secondary/60",
                                )}
                            >
                                <div className="flex flex-wrap items-center gap-2">
                                    <span className="inline-flex size-6 shrink-0 items-center justify-center rounded-full bg-surface-secondary text-[var(--fs-caption)] font-medium tabular-nums text-foreground">
                                        {index + 1}
                                    </span>
                                    <span className="min-w-0 truncate text-[var(--fs-body)] font-medium text-foreground" title={edlItemTitle(item, shots)}>
                                        {edlItemTitle(item, shots)}
                                    </span>
                                    <span
                                        className={cn(
                                            COMMERCE_SECTION_BADGE_CLASS,
                                            item.kind === "ai_clip"
                                                ? "border-primary/40 bg-primary/10 text-primary"
                                                : "border-border bg-surface-secondary text-muted-foreground",
                                        )}
                                    >
                                        {edlClipKindLabel(item.kind)}
                                    </span>
                                    <span className="ml-auto text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                        源素材 {formatEdlTime(item.startMs)} → {formatEdlTime(item.endMs)}
                                    </span>
                                </div>

                                {item.spokenText?.trim() ? (
                                    <p className="rounded-md bg-surface-secondary px-2.5 py-1.5 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                        口播：{item.spokenText.trim()}
                                    </p>
                                ) : null}

                                <div className="flex flex-wrap items-center gap-3">
                                    <label className="inline-flex items-center gap-1.5 text-[var(--fs-caption)] text-foreground">
                                        <input
                                            type="checkbox"
                                            checked={item.enabled}
                                            onChange={(event) => updateItem(item.id, { enabled: event.target.checked })}
                                            className="size-3.5 accent-primary"
                                        />
                                        启用片段
                                    </label>

                                    <label className="inline-flex items-center gap-1.5 text-[var(--fs-caption)] text-foreground">
                                        倍速
                                        <select
                                            value={String(item.speed)}
                                            onChange={(event) => updateItem(item.id, { speed: Number(event.target.value) })}
                                            className="h-7 rounded-md border border-input bg-background px-2 text-[var(--fs-caption)] text-foreground focus:border-primary focus:outline-none"
                                            aria-label="片段倍速"
                                        >
                                            {speedOptions.map((option) => (
                                                <option key={option.value} value={option.value}>
                                                    {option.label}
                                                </option>
                                            ))}
                                        </select>
                                    </label>

                                    <label
                                        className={cn(
                                            "inline-flex items-center gap-1.5 text-[var(--fs-caption)] text-foreground",
                                            !pipEnabled && !pipFallback && "text-muted-foreground",
                                        )}
                                        title={!pipEnabled && !pipFallback ? "请先在阶段 3 为该镜头关联商品画中画主图" : undefined}
                                    >
                                        <input
                                            type="checkbox"
                                            checked={pipEnabled}
                                            disabled={!pipEnabled && !pipFallback}
                                            onChange={(event) => {
                                                if (event.target.checked) {
                                                    updateItem(item.id, {
                                                        pipResourceId: pipPreviewId,
                                                        pipPosition: item.pipPosition?.trim() || "top-right",
                                                    });
                                                } else {
                                                    updateItem(item.id, { pipResourceId: "" });
                                                }
                                            }}
                                            className="size-3.5 accent-primary"
                                        />
                                        画中画
                                        {pipEnabled && pipPreviewId ? (
                                            <img
                                                src={resourceThumbnailUrl(pipPreviewId)}
                                                alt="画中画商品图"
                                                loading="lazy"
                                                decoding="async"
                                                className="ml-1 size-6 rounded border border-border object-cover"
                                            />
                                        ) : null}
                                    </label>
                                </div>

                                <div>
                                    <label
                                        htmlFor={`commerce-edl-overlay-${item.id}`}
                                        className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground"
                                    >
                                        花字文案
                                    </label>
                                    <input
                                        id={`commerce-edl-overlay-${item.id}`}
                                        value={item.overlayText ?? ""}
                                        onChange={(event) => updateItem(item.id, { overlayText: event.target.value })}
                                        placeholder="输入本段展示的花字文案"
                                        className={`${COMMERCE_INPUT_CLASS} h-8 py-1`}
                                    />
                                </div>
                            </li>
                        );
                    })}
                </ol>
            )}
        </section>
    );
}

export default CommerceEdlPanel;
