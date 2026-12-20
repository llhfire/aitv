import { effectiveClipSpeed } from "./timeline-canonical-plan";

export type SourceWindow = {
    sourceStartMs: number;
    sourceEndMs: number;
    startMs: number;
    speed: number;
};

export function playbackMs(sourceMs: number, speed: number): number {
    return sourceMs > 0 ? Math.max(1, Math.round(sourceMs / effectiveClipSpeed(speed))) : 0;
}

/** Intersect on the source clock first, then move to the output clock. */
export function projectSourceRange(cue: { startMs: number; endMs: number }, window: SourceWindow) {
    const sourceStartMs = Math.max(window.sourceStartMs, cue.startMs);
    const sourceEndMs = Math.min(window.sourceEndMs, cue.endMs);
    if (sourceEndMs <= sourceStartMs) return null;
    const startMs = window.startMs + playbackMs(sourceStartMs - window.sourceStartMs, window.speed);
    const endMs = window.startMs + playbackMs(sourceEndMs - window.sourceStartMs, window.speed);
    return endMs > startMs ? { sourceStartMs, sourceEndMs, startMs, endMs } : null;
}
