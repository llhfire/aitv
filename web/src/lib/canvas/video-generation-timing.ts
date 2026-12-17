import type { GenerationTask } from "@/services/api/task-center";

export type VideoGenerationTiming = {
    submittedAt: string;
    startedAt?: string;
    completedAt: string;
    elapsed: string;
};

type TemporalNamespace = typeof import("temporal-polyfill").Temporal;
type DurationFormatter = new (locale: string, options: { style: "short"; seconds: "short"; milliseconds: "numeric"; fractionalDigits: number }) => {
    format: (duration: unknown) => string;
};

/** The elapsed time is measured from submission through durable completion. */
export async function formatVideoGenerationElapsed(submittedAt: string, completedAt: string): Promise<string | null> {
    try {
        const native = (globalThis as typeof globalThis & { Temporal?: TemporalNamespace }).Temporal;
        const temporal = native ?? (await import("temporal-polyfill")).Temporal;
        const start = temporal.Instant.from(submittedAt);
        const end = temporal.Instant.from(completedAt);
        const elapsed = start.until(end, { largestUnit: "hour", smallestUnit: "millisecond" });
        if (elapsed.sign < 0) return null;
        const duration = elapsed.round({ largestUnit: "hour", smallestUnit: "millisecond", roundingIncrement: 100 });
        const Formatter = (Intl as typeof Intl & { DurationFormat?: DurationFormatter }).DurationFormat;
        if (Formatter) {
            try {
                return new Formatter("zh-CN", { style: "short", seconds: "short", milliseconds: "numeric", fractionalDigits: 1 }).format(duration);
            } catch {
                // Some webviews have an incomplete DurationFormat implementation.
            }
        }
        // Older desktop webviews do not implement Intl.DurationFormat.
        const seconds = duration.seconds + duration.milliseconds / 1000;
        return `${duration.hours ? `${duration.hours}小时` : ""}${duration.minutes ? `${duration.minutes}分` : ""}${new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 1 }).format(seconds)}秒`;
    } catch {
        return null;
    }
}

/** Only associate timings with the exact video output of a completed task. */
export async function videoGenerationTiming(task: GenerationTask, resourceId: string): Promise<VideoGenerationTiming | null> {
    if (task.status !== "succeeded" || !resourceId || !task.outputs?.some((output) => output.resourceId === resourceId && output.mediaType === "video")) return null;
    if (!task.createdAt || !task.completedAt) return null;
    const elapsed = await formatVideoGenerationElapsed(task.createdAt, task.completedAt);
    return elapsed ? { submittedAt: task.createdAt, startedAt: task.startedAt, completedAt: task.completedAt, elapsed } : null;
}
