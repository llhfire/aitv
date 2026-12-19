import { useEffect, useRef, useState, type MutableRefObject } from "react";

import { appendNodeClipToTimeline, buildTimelineFromNodes, syncTimelineSubtitleClips } from "@/lib/timeline/timeline-build";
import { normalizeTimelineProject } from "@/lib/timeline/timeline-tracks";
import type { CanvasNodeData } from "@/types/canvas";
import type { TimelineProject } from "@/types/timeline";

type UseTimelineDialogHydrationOptions = {
    open: boolean;
    node: CanvasNodeData | null;
    nodes: CanvasNodeData[];
    timeline: TimelineProject | null;
    authoredSubtitleNodeIdsRef: MutableRefObject<Set<string>>;
    subtitleStyleEditedRef: MutableRefObject<boolean>;
    resetDraft: (next: TimelineProject) => void;
    seekPlayheadTo: (ms: number) => void;
    selectClips: (clipIds: string[], primaryId: string | null) => void;
    dismissFeedback: () => void;
    setZoomLevel: (value: number) => void;
    setPreviewPlaying: (value: boolean) => void;
    setAutoFocusSubtitleClipId: (value: string | null) => void;
};

/** 弹窗打开时按节点/时间线初始化草稿，关闭时清理编辑会话状态。 */
export function useTimelineDialogHydration({
    open,
    node,
    nodes,
    timeline,
    authoredSubtitleNodeIdsRef,
    subtitleStyleEditedRef,
    resetDraft,
    seekPlayheadTo,
    selectClips,
    dismissFeedback,
    setZoomLevel,
    setPreviewPlaying,
    setAutoFocusSubtitleClipId,
}: UseTimelineDialogHydrationOptions) {
    const initializedRef = useRef(false);
    const [draftHydrated, setDraftHydrated] = useState(false);

    useEffect(() => {
        if (!open) {
            initializedRef.current = false;
            authoredSubtitleNodeIdsRef.current.clear();
            subtitleStyleEditedRef.current = false;
            setDraftHydrated(false);
            setAutoFocusSubtitleClipId(null);
            dismissFeedback();
            return;
        }
        if (initializedRef.current) return;
        initializedRef.current = true;
        authoredSubtitleNodeIdsRef.current.clear();
        subtitleStyleEditedRef.current = false;
        // When opening the timeline from a specific canvas node on a project with
        // no saved timeline yet, start clean and include only that node instead of
        // pulling every unrelated media/stem node from the canvas.
        const base = timeline
            ? normalizeTimelineProject(timeline)
            : buildTimelineFromNodes(node ? [] : nodes);
        const synced = timeline ? syncTimelineSubtitleClips(base, nodes) : base;
        const appended = node ? appendNodeClipToTimeline(synced, node) : null;
        const next = appended ? appended.timeline : synced;
        resetDraft(next);
        setZoomLevel(1);
        setPreviewPlaying(false);
        const triggerClip = node?.id
            ? next.clips.find((clip) => clip.nodeId === node.id && clip.kind !== "subtitle")
            : null;
        if (triggerClip) {
            seekPlayheadTo(triggerClip.startMs);
            selectClips([triggerClip.id], triggerClip.id);
        } else {
            seekPlayheadTo(0);
            selectClips([], null);
        }
        setDraftHydrated(true);
    }, [open, node?.id, nodes, timeline, resetDraft, seekPlayheadTo, selectClips, dismissFeedback, setAutoFocusSubtitleClipId, setPreviewPlaying, setZoomLevel, authoredSubtitleNodeIdsRef, subtitleStyleEditedRef]);

    return draftHydrated;
}
