import { Sparkles } from "lucide-react";

import { cn } from "@/lib/utils";
import type { CommerceAIInsertion, CommerceScriptVersion, CommerceVideoSlot } from "@/services/api/creative-commerce";
import {
    commerceSectionMeta,
    COMMERCE_SLOT_TYPE_OPTIONS,
    formatScriptTimeRange,
    formatSeconds,
    versionAIInsertions,
    versionVideoSlots,
} from "./commerce-workbench-shared";

const SLOT_BAR_CLASS: Record<string, string> = {
    live_action: "border-primary/45 bg-primary/20 text-primary",
    ai_generated: "border-status-warning/55 bg-status-warning/25 text-status-warning",
    product_pip: "border-status-success/55 bg-status-success/25 text-status-success",
};

const SLOT_BADGE_CLASS: Record<string, string> = {
    live_action: "border-border bg-surface-secondary text-foreground",
    ai_generated: "border-status-warning/45 bg-status-warning/10 text-status-warning",
    product_pip: "border-status-success/45 bg-status-success/10 text-status-success",
};

function slotTypeLabel(slotType: string): string {
    return COMMERCE_SLOT_TYPE_OPTIONS.find((option) => option.value === slotType)?.label ?? slotType;
}

function findInsertionForSlot(
    slot: CommerceVideoSlot,
    insertions: CommerceAIInsertion[],
): CommerceAIInsertion | null {
    return (
        insertions.find((insertion) => insertion.slotId && insertion.slotId === slot.id) ??
        insertions.find((insertion) => insertion.shotNo && insertion.shotNo === slot.shotNo) ??
        null
    );
}

export type CommercePlanTimelineProps = {
    version: CommerceScriptVersion;
    className?: string;
    hideHeader?: boolean;
};

export function CommercePlanTimeline({ version, className, hideHeader = false }: CommercePlanTimelineProps) {
    const slots = versionVideoSlots(version);
    const insertions = versionAIInsertions(version);
    const totalDuration = slots.reduce((sum, slot) => sum + slot.durationSec, 0);
    const endClock = formatScriptTimeRange(0, Math.max(1, totalDuration)).split("-")[1] ?? "00:00";

    if (slots.length === 0) {
        return (
            <div className={cn("rounded-lg border border-dashed border-border p-4 text-[var(--fs-caption)] text-muted-foreground", className)}>
                该方案尚未规划视频槽位。
            </div>
        );
    }

    return (
        <div className={cn("space-y-3", className)}>
            {!hideHeader ? (
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="text-[var(--fs-body)] font-medium text-foreground">视频槽位时间轴</div>
                    <div className="flex flex-wrap items-center gap-2 text-[var(--fs-caption)] text-muted-foreground">
                        <span className="tabular-nums">共 {slots.length} 个槽位</span>
                        <span className="tabular-nums">总时长 {formatSeconds(totalDuration)}</span>
                        <span className="tabular-nums">AI 元素 {insertions.length} 处</span>
                    </div>
                </div>
            ) : null}

            <div className="space-y-1.5">
                <div
                    className="flex h-9 w-full overflow-hidden rounded-lg border border-border bg-surface-secondary"
                    role="list"
                    aria-label="视频槽位时间轴"
                >
                    {slots.map((slot) => {
                        const widthPercent = totalDuration > 0 ? (slot.durationSec / totalDuration) * 100 : 0;
                        return (
                            <div
                                key={slot.id}
                                role="listitem"
                                title={`${slot.timeRange}｜${slotTypeLabel(slot.slotType)}｜${slot.title}`}
                                className={cn(
                                    "flex min-w-0 items-center justify-center border-r border-border/70 px-1 text-[var(--fs-caption)] font-medium last:border-r-0",
                                    SLOT_BAR_CLASS[slot.slotType] ?? SLOT_BAR_CLASS.live_action,
                                )}
                                style={{ width: `${Math.max(widthPercent, 4)}%`, flexGrow: widthPercent }}
                            >
                                <span className="truncate">{slot.shotNo || String(slot.order).padStart(2, "0")}</span>
                            </div>
                        );
                    })}
                </div>
                <div className="flex items-center justify-between text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                    <span>00:00</span>
                    <span>{endClock}</span>
                </div>
            </div>

            <ol className="space-y-2">
                {slots.map((slot) => {
                    const meta = commerceSectionMeta(slot.section);
                    const insertion = slot.slotType === "ai_generated" ? findInsertionForSlot(slot, insertions) : null;
                    return (
                        <li
                            key={slot.id}
                            className={cn(
                                "rounded-lg border p-3",
                                slot.slotType === "ai_generated"
                                    ? "border-status-warning/40 bg-status-warning/5"
                                    : "border-border bg-surface-secondary",
                            )}
                        >
                            <div className="flex flex-wrap items-center gap-2">
                                <span className="rounded-md border border-border bg-surface px-1.5 py-0.5 text-[var(--fs-caption)] font-medium tabular-nums text-foreground">
                                    {slot.timeRange}
                                </span>
                                <span className="text-[var(--fs-caption)] font-medium tabular-nums text-muted-foreground">
                                    槽位 {slot.order} · 镜号 {slot.shotNo}
                                </span>
                                <span className={cn("inline-flex items-center rounded-md border px-1.5 py-0.5 text-[var(--fs-caption)] font-medium", meta.badgeClass)}>
                                    {meta.shortLabel}
                                </span>
                                <span
                                    className={cn(
                                        "inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[var(--fs-caption)] font-medium",
                                        SLOT_BADGE_CLASS[slot.slotType] ?? SLOT_BADGE_CLASS.live_action,
                                    )}
                                >
                                    {slot.slotType === "ai_generated" ? <Sparkles className="size-3" aria-hidden /> : null}
                                    {slotTypeLabel(slot.slotType)}
                                </span>
                                <span className="ml-auto text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                    {formatSeconds(slot.durationSec)}
                                </span>
                            </div>
                            <div className="mt-1.5 text-[var(--fs-body)] font-medium text-foreground">{slot.title || "未命名槽位"}</div>
                            {slot.description ? (
                                <p className="mt-0.5 whitespace-pre-wrap text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                    {slot.description}
                                </p>
                            ) : null}
                            {slot.spokenText ? (
                                <p className="mt-1 text-[var(--fs-caption)] leading-relaxed text-foreground">
                                    口播：{slot.spokenText}
                                </p>
                            ) : null}
                            {slot.overlayText ? (
                                <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">花字：{slot.overlayText}</p>
                            ) : null}
                            {slot.slotType === "ai_generated" ? (
                                <div className="mt-2 space-y-1 rounded-md border border-status-warning/30 bg-surface p-2 text-[var(--fs-caption)]">
                                    <div className="flex flex-wrap items-center gap-1.5 font-medium text-foreground">
                                        <Sparkles className="size-3.5 text-status-warning" aria-hidden />
                                        <span>AI 元素植入</span>
                                        {insertion ? (
                                            <>
                                                <span className="rounded border border-status-warning/40 px-1.5 py-0.5 text-status-warning">
                                                    {insertion.positionLabel}
                                                </span>
                                                <span>{insertion.styleLabel}</span>
                                                <span className="tabular-nums text-muted-foreground">约 {formatSeconds(insertion.durationSec)}</span>
                                            </>
                                        ) : null}
                                    </div>
                                    {insertion?.title ? <div className="text-foreground">{insertion.title}</div> : null}
                                    {insertion?.reason ? (
                                        <p className="leading-relaxed text-muted-foreground">原因：{insertion.reason}</p>
                                    ) : null}
                                    <p className="whitespace-pre-wrap leading-relaxed text-muted-foreground">
                                        提示词：{insertion?.prompt || slot.aiPrompt || "—"}
                                    </p>
                                </div>
                            ) : null}
                        </li>
                    );
                })}
            </ol>
        </div>
    );
}

export default CommercePlanTimeline;
