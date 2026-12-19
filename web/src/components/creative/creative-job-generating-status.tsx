import { useEffect, useState } from "react";

import { cn } from "@/lib/utils";
import type { OneClickKind } from "@/services/api/creative-oneclick";
import { ONECLICK_ACTIVE_POLL_INTERVAL_MS } from "./creative-studio-constants";

const VIDEO_GENERATING_PHASES = [
    "正在分析素材与创作需求",
    "正在构思分镜与画面节奏",
    "正在生成关键场景",
    "正在生成人物形象",
    "正在生成动作与镜头语言",
    "正在细化光影与画面质感",
    "正在合成并检查成片",
] as const;

const AUDIO_GENERATING_PHASES = [
    "正在分析文案与配音要求",
    "正在设计语气与节奏",
    "正在生成配音片段",
    "正在调整停顿与情绪",
    "正在合成配音文件",
] as const;

const PHASE_ROTATE_INTERVAL_MS = 3000;

function usePrefersReducedMotion() {
    const [reduced, setReduced] = useState(() =>
        typeof window !== "undefined" && typeof window.matchMedia === "function"
            ? window.matchMedia("(prefers-reduced-motion: reduce)").matches
            : false,
    );
    useEffect(() => {
        if (typeof window.matchMedia !== "function") return;
        const media = window.matchMedia("(prefers-reduced-motion: reduce)");
        const onChange = () => setReduced(media.matches);
        media.addEventListener("change", onChange);
        return () => media.removeEventListener("change", onChange);
    }, []);
    return reduced;
}

/**
 * Active one-click task placeholder. The phases are a visual waiting aid and
 * are intentionally labelled as illustrative; real task state still comes
 * from the backend poll.
 */
export function CreativeJobGeneratingStatus({
    kind,
    compact = false,
    className,
}: {
    kind: OneClickKind;
    compact?: boolean;
    className?: string;
}) {
    const isAudio = kind === "voice-only";
    const phases = isAudio ? AUDIO_GENERATING_PHASES : VIDEO_GENERATING_PHASES;
    const reducedMotion = usePrefersReducedMotion();
    const [phaseIndex, setPhaseIndex] = useState(0);
    const pollSeconds = Math.round(ONECLICK_ACTIVE_POLL_INTERVAL_MS / 1000);

    useEffect(() => {
        setPhaseIndex(0);
    }, [kind]);

    useEffect(() => {
        if (reducedMotion) return;
        const timer = window.setInterval(() => {
            setPhaseIndex((current) => (current + 1) % phases.length);
        }, PHASE_ROTATE_INTERVAL_MS);
        return () => window.clearInterval(timer);
    }, [phases.length, reducedMotion]);

    const phase = phases[phaseIndex] ?? phases[0];
    const statusLabel = isAudio ? "配音任务正在生成中" : "任务正在生成中";

    return (
        <div
            className={cn("creative-job-generating", compact && "creative-job-generating--compact", className)}
            role={compact ? undefined : "status"}
            aria-live={compact ? undefined : "polite"}
            aria-hidden={compact || undefined}
        >
            {compact ? null : (
                <span className="sr-only">
                    {statusLabel}，系统每 {pollSeconds} 秒自动检查一次任务状态。
                </span>
            )}
            <div className="creative-job-generating-visual" aria-hidden="true">
                <div className="creative-job-generating-body">
                    <div className="creative-job-generating-line">
                        <p key={`${kind}-${phaseIndex}`} className="creative-job-generating-text">
                            {phase}
                        </p>
                        <span className="creative-job-generating-dots" aria-hidden="true">
                            <i />
                            <i />
                            <i />
                        </span>
                    </div>
                    <span className="creative-job-generating-track" aria-hidden="true">
                        <span />
                    </span>
                    {compact ? null : (
                        <p className="creative-job-generating-caption">
                            生成阶段为等待示意，系统每 {pollSeconds} 秒自动检查一次任务状态；完成后会自动更新产物预览。
                        </p>
                    )}
                </div>
            </div>
        </div>
    );
}
