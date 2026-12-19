import type { TimelineClip, TimelineDirectMedia, TimelineProject } from "@/types/timeline";
import { findNearestAvailablePlacement } from "./timeline-placement";

export const DEFAULT_TARGETED_VIDEO_DURATION_MS = 4_000;

export type TimelineVideoUploadTarget = {
    trackId: string;
    atMs: number;
};

export type TargetedVideoInsertion = {
    project: TimelineProject;
    clip: TimelineClip;
};

/**
 * 把上传完成的视频片段放到点击时记录的轨道与时间点。
 * 相邻片段冲突时复用 findNearestAvailablePlacement 的最近空位策略，不覆盖已有片段。
 */
export function insertTargetedVideoMedia(
    project: TimelineProject,
    media: TimelineDirectMedia,
    target: TimelineVideoUploadTarget,
    now = Date.now(),
): TargetedVideoInsertion | null {
    if (media.kind !== "video") return null;
    const track = project.tracks.find((item) => item.id === target.trackId);
    if (!track || track.kind !== "video" || track.locked) return null;
    const durationMs = media.durationMs && media.durationMs > 0
        ? Math.round(media.durationMs)
        : DEFAULT_TARGETED_VIDEO_DURATION_MS;
    const targetStartMs = Math.max(0, Math.round(target.atMs));
    const placement = findNearestAvailablePlacement({
        targetStartMs,
        durationMs,
        trackId: track.id,
        clips: project.clips,
    });
    const startMs = placement.fits
        ? placement.startMs
        : project.clips
            .filter((item) => item.trackId === track.id)
            .reduce((max, item) => Math.max(max, item.startMs + item.durationMs), 0);
    const title = media.title || "视频片段";
    const clip: TimelineClip = {
        id: `clip-media-${media.id}-${now}-0`,
        kind: "video",
        nodeId: `timeline-media-${media.id}-${now}-0`,
        trackId: track.id,
        startMs,
        durationMs,
        title,
        directMedia: media,
        sourceStartMs: 0,
        sourceDurationMs: durationMs,
        volume: 1,
        fadeInMs: 0,
        fadeOutMs: 0,
    };
    return {
        clip,
        project: {
            ...project,
            clips: [...project.clips, clip],
            durationMs: Math.max(project.durationMs, startMs + durationMs),
        },
    };
}
