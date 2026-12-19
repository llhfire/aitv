import { useEffect, type MutableRefObject } from "react";

import { findNearestAvailablePlacement } from "@/lib/timeline/timeline-placement";
import { DEFAULT_AUDIO_TRACK_ID, DEFAULT_VIDEO_TRACK_ID, getVisualTracks } from "@/lib/timeline/timeline-tracks";
import { resolveNodeTimelineClipTitle } from "@/lib/timeline/timeline-view";
import type { CanvasNodeData } from "@/types/canvas";
import type { TimelineClip, TimelineDirectMedia, TimelineProject } from "@/types/timeline";

const DEFAULT_LARGE_CLIP_DURATION_MS = 4_000;
const DEFAULT_IMAGE_CLIP_DURATION_MS = 3_000;

type TimelineInsertionMessage = {
    info: (text: string) => void;
    warning: (text: string) => void;
    success: (text: string) => void;
};

type UseTimelineMediaInsertionOptions = {
    draft: TimelineProject;
    playheadMs: number;
    onUploadLocalFiles: (files: File[]) => Promise<TimelineDirectMedia[]>;
    commitDraft: (updater: (current: TimelineProject) => TimelineProject) => void;
    selectClips: (clipIds: string[], primaryId: string | null) => void;
    message: TimelineInsertionMessage;
    addNodeToTimelineRef?: MutableRefObject<((node: CanvasNodeData) => void) | null>;
    addMediaToTimelineRef?: MutableRefObject<((media: TimelineDirectMedia) => void) | null>;
};

/**
 * 把画布节点、上传素材与外部直达媒体加入当前时间线草稿。
 * 目标轨道与落点始终按当前草稿解析，锁定的目标轨不会写入片段。
 */
export function useTimelineMediaInsertion({
    draft,
    playheadMs,
    onUploadLocalFiles,
    commitDraft,
    selectClips,
    message,
    addNodeToTimelineRef,
    addMediaToTimelineRef,
}: UseTimelineMediaInsertionOptions) {
    const resolveTargetTrackFrom = (tracks: TimelineProject["tracks"], kind: "video" | "audio" | "image") => {
        if (kind === "audio") {
            const trackId = tracks.find((track) => track.kind === "audio")?.id ?? DEFAULT_AUDIO_TRACK_ID;
            return tracks.find((track) => track.id === trackId);
        }
        const visualTracks = getVisualTracks(tracks);
        return visualTracks[0] ?? tracks.find((track) => track.id === DEFAULT_VIDEO_TRACK_ID);
    };

    const resolvePlacementStartMsFrom = (clips: TimelineClip[], trackId: string, clipDurationMs: number) => {
        const placement = findNearestAvailablePlacement({ targetStartMs: playheadMs, durationMs: clipDurationMs, trackId, clips });
        return placement.fits
            ? placement.startMs
            : clips.filter((item) => item.trackId === trackId).reduce((max, item) => Math.max(max, item.startMs + item.durationMs), 0);
    };

    const addNodeToTimeline = (targetNode: CanvasNodeData) => {
        const kind = targetNode.type === "video" ? "video" : targetNode.type === "audio" ? "audio" : targetNode.type === "image" ? "image" : null;
        if (!kind) return;
        const targetTrack = resolveTargetTrackFrom(draft.tracks, kind);
        if (!targetTrack || targetTrack.locked) {
            message.warning(kind === "audio" ? "音频轨已锁定或不存在" : "画面轨已锁定或不存在");
            return;
        }
        const fallbackDuration = kind === "image" ? DEFAULT_IMAGE_CLIP_DURATION_MS : DEFAULT_LARGE_CLIP_DURATION_MS;
        const clipDurationMs = targetNode.metadata?.durationMs && targetNode.metadata.durationMs > 0 ? Math.round(targetNode.metadata.durationMs) : fallbackDuration;
        const clipId = `clip-${targetNode.id}-${Date.now()}`;
        const clipTitle = resolveNodeTimelineClipTitle(targetNode);
        commitDraft((current) => {
            const track = resolveTargetTrackFrom(current.tracks, kind);
            if (!track || track.locked) return current;
            const startMs = resolvePlacementStartMsFrom(current.clips, track.id, clipDurationMs);
            const clip: TimelineClip = {
                id: clipId,
                kind,
                nodeId: targetNode.id,
                trackId: track.id,
                startMs,
                durationMs: clipDurationMs,
                title: clipTitle,
                ...(kind === "image" ? {} : { sourceStartMs: 0, sourceDurationMs: clipDurationMs, volume: 1, fadeInMs: 0, fadeOutMs: 0 }),
            };
            return { ...current, clips: [...current.clips, clip] };
        });
        selectClips([clipId], clipId);
        message.success(`已添加「${clipTitle}」到时间线`);
    };

    useEffect(() => {
        if (!addNodeToTimelineRef) return;
        addNodeToTimelineRef.current = addNodeToTimeline;
        return () => { addNodeToTimelineRef.current = null; };
    }, [addNodeToTimeline, addNodeToTimelineRef]);

    const addDirectMediasToTimeline = (medias: TimelineDirectMedia[]) => {
        if (!medias.length) return;
        const supported: Array<{ media: TimelineDirectMedia; kind: "video" | "audio" | "image" }> = [];
        for (const media of medias) {
            const kind = media.kind === "video" ? "video" : media.kind === "audio" ? "audio" : media.kind === "image" ? "image" : null;
            if (!kind) {
                message.info("文本素材暂不支持直接入轨");
                continue;
            }
            const targetTrack = resolveTargetTrackFrom(draft.tracks, kind);
            if (!targetTrack || targetTrack.locked) {
                message.warning(kind === "audio" ? "音频轨已锁定或不存在" : "画面轨已锁定或不存在");
                continue;
            }
            supported.push({ media, kind });
        }
        if (!supported.length) return;
        const now = Date.now();
        const lastItem = supported[supported.length - 1];
        const lastClipId = `clip-media-${lastItem.media.id}-${now}-${supported.length - 1}`;
        const lastTitle = lastItem.media.title || (lastItem.kind === "video" ? "视频片段" : lastItem.kind === "image" ? "图片片段" : "音频片段");
        commitDraft((current) => {
            const nextClips = [...current.clips];
            let added = 0;
            supported.forEach(({ media, kind }, index) => {
                const track = resolveTargetTrackFrom(current.tracks, kind);
                if (!track || track.locked) return;
                const fallbackDuration = kind === "image" ? DEFAULT_IMAGE_CLIP_DURATION_MS : DEFAULT_LARGE_CLIP_DURATION_MS;
                const clipDurationMs = media.durationMs && media.durationMs > 0 ? Math.round(media.durationMs) : fallbackDuration;
                const startMs = resolvePlacementStartMsFrom(nextClips, track.id, clipDurationMs);
                const clipId = `clip-media-${media.id}-${now}-${index}`;
                const clipTitle = media.title || (kind === "video" ? "视频片段" : kind === "image" ? "图片片段" : "音频片段");
                nextClips.push({
                    id: clipId,
                    kind,
                    nodeId: `timeline-media-${media.id}-${now}-${index}`,
                    trackId: track.id,
                    startMs,
                    durationMs: clipDurationMs,
                    title: clipTitle,
                    directMedia: media,
                    ...(kind === "image" ? {} : { sourceStartMs: 0, sourceDurationMs: clipDurationMs, volume: 1, fadeInMs: 0, fadeOutMs: 0 }),
                });
                added += 1;
            });
            return added > 0 ? { ...current, clips: nextClips } : current;
        });
        selectClips([lastClipId], lastClipId);
        if (supported.length === 1 && lastTitle) message.success(`已添加「${lastTitle}」到时间线`);
        else if (supported.length > 1) message.success(`已添加 ${supported.length} 个素材到时间线`);
    };

    const addDirectMediaToTimeline = (media: TimelineDirectMedia) => addDirectMediasToTimeline([media]);

    useEffect(() => {
        if (!addMediaToTimelineRef) return;
        addMediaToTimelineRef.current = addDirectMediaToTimeline;
        return () => { addMediaToTimelineRef.current = null; };
    }, [addDirectMediaToTimeline, addMediaToTimelineRef]);

    const handleLocalUpload = async (files: FileList | null) => {
        const list = files ? Array.from(files) : [];
        if (!list.length) return;
        const medias = await onUploadLocalFiles(list);
        addDirectMediasToTimeline(medias);
    };

    return {
        addNodeToTimeline,
        addDirectMediasToTimeline,
        addDirectMediaToTimeline,
        handleLocalUpload,
    };
}
