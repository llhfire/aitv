import { useCallback, type MutableRefObject } from "react";

import { applyMediaClipNumberPatch, snapVisualClipAndCrossfade } from "@/lib/timeline/timeline-ripple";
import type { TimelineClip, TimelineProject, TimelineSubtitleOutputStyle } from "@/types/timeline";

type TimelineEditMessage = {
    success: (text: string) => void;
};

type UseTimelineClipEditingOptions = {
    draft: TimelineProject;
    selectedClipId: string | null;
    rippleEnabled: boolean;
    message: TimelineEditMessage;
    commitDraft: (updater: (current: TimelineProject) => TimelineProject) => void;
    replaceDraft: (updater: (current: TimelineProject) => TimelineProject) => void;
    recordSnapshot: (beforeGesture: TimelineProject) => void;
    authoredSubtitleNodeIdsRef: MutableRefObject<Set<string>>;
    subtitleStyleEditedRef: MutableRefObject<boolean>;
    gestureSnapshotRef: MutableRefObject<TimelineProject | null>;
};

/** 片段属性、轨道开关、输出与字幕样式的草稿编辑入口。 */
export function useTimelineClipEditing({
    draft,
    selectedClipId,
    rippleEnabled,
    message,
    commitDraft,
    replaceDraft,
    recordSnapshot,
    authoredSubtitleNodeIdsRef,
    subtitleStyleEditedRef,
    gestureSnapshotRef,
}: UseTimelineClipEditingOptions) {
    const updateClip = (clipId: string, patch: Partial<TimelineClip>, transient = false) => {
        const apply = transient ? replaceDraft : commitDraft;
        apply((current) => {
            const target = current.clips.find((clip) => clip.id === clipId);
            if (target?.kind === "subtitle" && target.nodeId) {
                authoredSubtitleNodeIdsRef.current.add(target.nodeId);
            }
            return {
                ...current,
                clips: current.clips.map((clip) => (clip.id === clipId ? { ...clip, ...patch } : clip)),
            };
        });
    };

    const updateSelectedMediaNumbers = (patch: Partial<TimelineClip>) => {
        if (!selectedClipId) return;
        gestureSnapshotRef.current = null;
        if (patch.durationMs === undefined && patch.startMs === undefined && patch.transitionIn === undefined) {
            updateClip(selectedClipId, patch, false);
            return;
        }
        commitDraft((current) => applyMediaClipNumberPatch(current, selectedClipId, patch, { ripple: rippleEnabled }));
    };

    const previewSelectedMediaNumbers = (patch: Partial<TimelineClip>) => {
        if (!selectedClipId) return;
        if (!gestureSnapshotRef.current) gestureSnapshotRef.current = draft;
        updateClip(selectedClipId, patch, true);
    };

    const commitMediaNumberGesture = () => {
        if (gestureSnapshotRef.current) {
            recordSnapshot(gestureSnapshotRef.current);
            gestureSnapshotRef.current = null;
        }
    };

    const handleSnapAndCrossfade = useCallback((clipId: string) => {
        const previewNext = snapVisualClipAndCrossfade(draft, clipId, { ripple: rippleEnabled });
        const enabledCrossfade = previewNext.clips.find((clip) => clip.id === clipId)?.transitionIn?.type === "crossfade";
        commitDraft((current) => snapVisualClipAndCrossfade(current, clipId, { ripple: rippleEnabled }));
        message.success(enabledCrossfade ? "已贴紧前一片段并启用叠化转场" : "已贴紧前一片段（片段过短，暂无法启用叠化）");
    }, [commitDraft, draft, message, rippleEnabled]);

    const toggleTrackMute = (trackId: string) => {
        commitDraft((current) => ({
            ...current,
            tracks: current.tracks.map((track) => (track.id === trackId ? { ...track, muted: !track.muted } : track)),
        }));
    };

    const toggleTrackVisibility = (trackId: string) => {
        commitDraft((current) => ({
            ...current,
            tracks: current.tracks.map((track) => (track.id === trackId ? { ...track, visible: track.visible === false ? true : false } : track)),
        }));
    };

    const updateOutputOptions = (nextOutput: TimelineProject["output"]) => {
        if (JSON.stringify(nextOutput?.subtitleStyle ?? null) !== JSON.stringify(draft.output?.subtitleStyle ?? null)) {
            subtitleStyleEditedRef.current = true;
        }
        commitDraft((current) => ({
            ...current,
            output: nextOutput,
        }));
    };

    const updateSubtitleStyle = useCallback((patch: Partial<TimelineSubtitleOutputStyle>) => {
        subtitleStyleEditedRef.current = true;
        commitDraft((current) => ({
            ...current,
            output: {
                ...(current.output || {}),
                burnSubtitles: true,
                subtitleStyle: { ...(current.output?.subtitleStyle || {}), ...patch },
            },
        }));
    }, [commitDraft, subtitleStyleEditedRef]);

    return {
        updateClip,
        updateSelectedMediaNumbers,
        previewSelectedMediaNumbers,
        commitMediaNumberGesture,
        handleSnapAndCrossfade,
        toggleTrackMute,
        toggleTrackVisibility,
        updateOutputOptions,
        updateSubtitleStyle,
    };
}
