import { serializeSrtEntries } from "./srt-parser";
import type { TimelineClip, TimelineProject } from "@/types/timeline";

export type TimelineRenderSource = {
    nodeId: string;
    fileName: string;
    durationMs: number;
    hasAudio?: boolean;
    storageKey?: string;
    url?: string;
};

export const SUBTITLE_FILE = "timeline.srt";

export function getExportClips(timeline: TimelineProject): TimelineClip[] {
    return timeline.clips.filter((clip) => {
        const track = timeline.tracks.find((item) => item.id === clip.trackId);
        return track?.visible !== false && !(clip.kind === "audio" && track?.muted);
    });
}

/** Visible video/image/audio clips, including muted audio that the plan still mixes at volume 0. */
export function getVisibleMediaClips(timeline: TimelineProject): TimelineClip[] {
    return timeline.clips.filter((clip) => {
        const track = timeline.tracks.find((item) => item.id === clip.trackId);
        return track?.visible !== false && (clip.kind === "video" || clip.kind === "image" || clip.kind === "audio");
    });
}

export function getOrderedVideoClips(timeline: TimelineProject): TimelineClip[] {
    return getExportClips(timeline)
        .filter((clip) => clip.kind === "video")
        .slice()
        .sort((a, b) => a.startMs - b.startMs || a.trackId.localeCompare(b.trackId));
}

export function getOrderedSubtitleClips(timeline: TimelineProject): TimelineClip[] {
    return getExportClips(timeline)
        .filter((clip) => clip.kind === "subtitle")
        .slice()
        .sort((a, b) => a.startMs - b.startMs || a.trackId.localeCompare(b.trackId));
}

export { formatSrtTimestamp } from "./srt-parser";

/** 字幕轨片段 → SRT 文件内容（时间线全局时间） */
export function buildSubtitleSrt(clips: TimelineClip[]): string {
    const entries = getOrderedSubtitleClips({ version: 2, tracks: [], clips, durationMs: 0 })
        .filter((clip) => clip.text && clip.durationMs > 0)
        .map((clip, index) => ({
            index: index + 1,
            startMs: clip.startMs,
            endMs: clip.startMs + clip.durationMs,
            text: (clip.text || "").replace(/\r?\n/g, " ").trim(),
        }));
    return serializeSrtEntries(entries).slice(0, -1);
}
