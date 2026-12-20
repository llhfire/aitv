import { effectiveClipSpeed } from "@/lib/timeline/timeline-canonical-plan";
import { playbackMs, projectSourceRange } from "@/lib/timeline/source-window";
import type { CommerceEDL, CommerceEDLItem, CommerceEDLSubtitle } from "@/services/api/creative-commerce";

/** One pass supplies the preview, timeline export, captions and duration counter. */
export function assembleEDL(edl: CommerceEDL) {
    const items = edl.items ?? [];
    const bound = items.some((item) => item?.sourceSubtitles?.length);
    const subtitles: CommerceEDLSubtitle[] = [];
    let cursor = 0;
    const clips = items.flatMap((item) => {
        if (!item?.enabled) return [];
        const image = item.kind === "image_clip";
        const sourceStartMs = image ? 0 : Math.max(0, Math.round(item.startMs || 0));
        const sourceEndMs = image && !(item.endMs > 0) ? 3000 : Math.round(item.endMs);
        const speed = image ? 1 : effectiveClipSpeed(item.speed);
        const durationMs = playbackMs(sourceEndMs - sourceStartMs, speed);
        if (!Number.isFinite(durationMs) || durationMs <= 0) return [];
        const clip = { sourceStartMs, sourceEndMs, speed, startMs: cursor, endMs: cursor + durationMs, durationMs };
        for (const cue of item.sourceSubtitles ?? []) {
            const range = projectSourceRange(cue, clip);
            if (range && cue.text.trim()) subtitles.push({ ...cue, startMs: range.startMs, endMs: range.endMs });
        }
        cursor = clip.endMs;
        return [{ item, ...clip }];
    });
    subtitles.sort((a, b) => a.startMs - b.startMs || a.endMs - b.endMs);
    return { clips, durationMs: cursor, subtitles: bound ? subtitles : (edl.subtitles ?? []) };
}

export function withTimelineSubtitles(edl: CommerceEDL): CommerceEDL {
    return { ...edl, subtitles: assembleEDL(edl).subtitles };
}

export function updateEDLItem(edl: CommerceEDL, itemId: string, patch: Partial<CommerceEDLItem>): CommerceEDL {
    return withTimelineSubtitles({
        ...edl,
        items: edl.items.map((item) => (item.id === itemId ? { ...item, ...patch } : item)),
    });
}

type MediaCue = { source: string; start: number; end: number; text: string; channel: "画面" | "口播" | "片段" };

/** Keep source timestamps for a full subtitle track, or concatenate in selection order. */
export function buildMediaCutList(cues: readonly MediaCue[], subtitlesOnly = false, duration = 0): CommerceEDL {
    const selected = cues.filter((cue) => cue.source && cue.start >= 0 && cue.end > cue.start);
    const items = (subtitlesOnly ? selected.slice(0, 1) : selected).map((cue, index): CommerceEDLItem => {
        const id = "clip-" + index;
        const track = subtitlesOnly ? selected.filter((entry) => entry.source === cue.source) : [cue];
        const sourceSubtitles = track.filter((entry) => entry.channel !== "片段" && entry.text.trim()).map((entry) => ({ startMs: entry.start, endMs: entry.end, text: entry.text.trim(), highlight: false }));
        return {
            id,
            shotId: id,
            section: "proof",
            kind: "live_clip",
            sourceResourceId: cue.source,
            startMs: subtitlesOnly ? 0 : cue.start,
            endMs: subtitlesOnly ? duration || track.reduce((end, entry) => Math.max(end, entry.end), 0) : cue.end,
            speed: 1,
            enabled: true,
            spokenText: cue.text,
            sourceSubtitles,
            overlayText: "",
            pipResourceId: "",
            pipPosition: "",
        };
    });
    return withTimelineSubtitles({ aspectRatio: "9:16", targetFps: 30, items, subtitles: [], updatedAt: new Date().toISOString(), removedSegments: [] });
}
