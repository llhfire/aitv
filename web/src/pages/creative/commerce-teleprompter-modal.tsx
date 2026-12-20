import { Minus, Pause, Play, Plus, RotateCcw } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { AppModal } from "@/components/ui/product/app-modal";
import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import type { TeleprompterScript } from "./commerce-timeline-bridge";
import { formatSeconds } from "./commerce-workbench-shared";

const FONT_SIZE_VARS = ["var(--fs-title)", "var(--fs-display)", "calc(var(--fs-display) * 1.35)"] as const;
const FONT_SIZE_LABELS = ["小", "中", "大"] as const;
const SCROLL_SPEED_OPTIONS = [
    { value: 0, label: "慢速", pxPerSec: 28 },
    { value: 1, label: "适中", pxPerSec: 46 },
    { value: 2, label: "较快", pxPerSec: 68 },
    { value: 3, label: "快速", pxPerSec: 96 },
] as const;

export type CommerceTeleprompterModalProps = {
    open: boolean;
    title?: string;
    script: TeleprompterScript;
    onClose: () => void;
};

export function CommerceTeleprompterModal({ open, title, script, onClose }: CommerceTeleprompterModalProps) {
    const [fontLevel, setFontLevel] = useState(1);
    const [speedLevel, setSpeedLevel] = useState(1);
    const [running, setRunning] = useState(false);
    const scrollRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!open) setRunning(false);
    }, [open]);

    useEffect(() => {
        if (!open || !running) return;
        if (typeof requestAnimationFrame !== "function") return;
        let frame = 0;
        let lastTick = performance.now();
        const pxPerSec = SCROLL_SPEED_OPTIONS[speedLevel].pxPerSec;
        const tick = (now: number) => {
            const deltaSec = Math.min(0.12, Math.max(0, (now - lastTick) / 1000));
            lastTick = now;
            const element = scrollRef.current;
            if (element) {
                element.scrollTop += pxPerSec * deltaSec;
                if (element.scrollTop + element.clientHeight >= element.scrollHeight - 1) {
                    setRunning(false);
                    return;
                }
            }
            frame = requestAnimationFrame(tick);
        };
        frame = requestAnimationFrame(tick);
        return () => cancelAnimationFrame(frame);
    }, [open, running, speedLevel]);

    function handleReset() {
        setRunning(false);
        if (scrollRef.current) scrollRef.current.scrollTop = 0;
    }

    return (
        <AppModal
            open={open}
            title={title || "全屏提词器"}
            footer={null}
            width={860}
            onCancel={onClose}
            styles={{ body: { paddingTop: 8 } }}
            className="commerce-teleprompter-modal"
        >
            <div className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-secondary px-3 py-2">
                    <div className="flex flex-wrap items-center gap-3 text-[var(--fs-caption)] text-muted-foreground">
                        <span className="tabular-nums">共 {script.segments.length} 镜</span>
                        <span className="tabular-nums">预计 {formatSeconds(script.totalDurationSec)}</span>
                        <span className="tabular-nums">建议语速 {script.suggestedCharsPerSec} 字/秒</span>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                        <div className="flex items-center gap-1" role="group" aria-label="提词器字号">
                            <button
                                type="button"
                                aria-label="减小字号"
                                title="减小字号"
                                disabled={fontLevel <= 0}
                                onClick={() => setFontLevel((level) => Math.max(0, level - 1))}
                                className="inline-flex size-8 items-center justify-center rounded-md border border-border bg-surface text-foreground transition-colors hover:bg-surface-hover disabled:opacity-40 sm:size-7"
                            >
                                <Minus className="size-3.5" aria-hidden />
                            </button>
                            <span className="min-w-10 text-center text-[var(--fs-caption)] tabular-nums text-foreground">
                                {FONT_SIZE_LABELS[fontLevel]}
                            </span>
                            <button
                                type="button"
                                aria-label="增大字号"
                                title="增大字号"
                                disabled={fontLevel >= FONT_SIZE_VARS.length - 1}
                                onClick={() => setFontLevel((level) => Math.min(FONT_SIZE_VARS.length - 1, level + 1))}
                                className="inline-flex size-8 items-center justify-center rounded-md border border-border bg-surface text-foreground transition-colors hover:bg-surface-hover disabled:opacity-40 sm:size-7"
                            >
                                <Plus className="size-3.5" aria-hidden />
                            </button>
                        </div>

                        <label htmlFor="commerce-teleprompter-speed" className="sr-only">
                            滚动速度
                        </label>
                        <select
                            id="commerce-teleprompter-speed"
                            value={speedLevel}
                            onChange={(event) => setSpeedLevel(Number(event.target.value))}
                            className="h-8 rounded-md border border-border bg-surface px-2 text-[var(--fs-caption)] text-foreground focus:border-primary focus:outline-none sm:h-7"
                        >
                            {SCROLL_SPEED_OPTIONS.map((option) => (
                                <option key={option.value} value={option.value}>
                                    {option.label}
                                </option>
                            ))}
                        </select>

                        <button
                            type="button"
                            onClick={() => setRunning((value) => !value)}
                            disabled={script.segments.length === 0}
                            className="inline-flex min-h-8 items-center gap-1.5 rounded-md border border-primary bg-primary px-3 py-1 text-[var(--fs-caption)] font-medium text-primary-foreground transition-colors hover:opacity-90 disabled:opacity-50 sm:min-h-7"
                        >
                            {running ? <Pause className="size-3.5" aria-hidden /> : <Play className="size-3.5" aria-hidden />}
                            {running ? "暂停" : "开始滚动"}
                        </button>
                        <button
                            type="button"
                            onClick={handleReset}
                            className="inline-flex min-h-8 items-center gap-1.5 rounded-md border border-border bg-surface px-2.5 py-1 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover sm:min-h-7"
                        >
                            <RotateCcw className="size-3.5" aria-hidden />
                            重置
                        </button>
                    </div>
                </div>

                <div
                    ref={scrollRef}
                    tabIndex={0}
                    aria-label="提词器内容"
                    className="h-[60dvh] min-h-64 overflow-y-auto overscroll-contain rounded-xl border border-border bg-surface-secondary p-4 touch-pan-y focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring sm:h-[56dvh] sm:p-6"
                >
                    {script.segments.length > 0 ? (
                        <div className="space-y-5">
                            {script.segments.map((segment) => (
                                <section key={segment.shotId} className="space-y-2 border-b border-border pb-4 last:border-b-0 last:pb-0">
                                    <div className="flex flex-wrap items-center gap-2 text-[var(--fs-caption)]">
                                        <span className="rounded-md border border-border bg-surface px-2 py-0.5 font-medium tabular-nums text-foreground">
                                            {segment.shotNo}
                                        </span>
                                        <span className="font-medium text-foreground">{segment.sectionLabel}</span>
                                        <span className="text-muted-foreground">{segment.label}</span>
                                        <span className="ml-auto tabular-nums text-muted-foreground">{formatSeconds(segment.durationSec)}</span>
                                    </div>
                                    <p
                                        className={cn(
                                            "whitespace-pre-wrap break-words font-semibold leading-relaxed text-foreground",
                                            !segment.spokenText && "text-muted-foreground",
                                        )}
                                        style={{ fontSize: FONT_SIZE_VARS[fontLevel] }}
                                    >
                                        {segment.spokenText || "（本镜无口播文案）"}
                                    </p>
                                    {segment.actionHint ? (
                                        <p className="text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                            动作提示：{segment.actionHint}
                                        </p>
                                    ) : null}
                                    {segment.overlayText ? (
                                        <p className="text-[var(--fs-caption)] text-muted-foreground">
                                            花字：<span className="font-medium text-foreground">{segment.overlayText}</span>
                                        </p>
                                    ) : null}
                                </section>
                            ))}
                        </div>
                    ) : (
                        <EmptyState
                            size="compact"
                            title="暂无可提词的口播脚本"
                            description="请先在「选品与建档」保存 Brief 并生成脚本方案，或先选定一个脚本版本。"
                        />
                    )}
                </div>
            </div>
        </AppModal>
    );
}

export default CommerceTeleprompterModal;
