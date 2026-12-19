import { useCallback, useEffect, useRef, useState, type RefObject } from "react";

import { uploadNodeType } from "@/lib/canvas/canvas-file-upload";
import { insertTargetedVideoMedia, type TimelineVideoUploadTarget } from "@/lib/timeline/timeline-media-insertion";
import { CanvasNodeType } from "@/types/canvas";
import type { TimelineDirectMedia, TimelineProject } from "@/types/timeline";

export const TIMELINE_VIDEO_UPLOAD_ACCEPT = ".mp4,.mov,.m4v,.mkv,.webm,.avi,video/*";

type TimelineUploadMessage = {
    warning: (text: string) => void;
    success: (text: string) => void;
    error: (text: string) => void;
};

type UseTimelineTrackVideoUploadOptions = {
    open: boolean;
    projectId?: string;
    nodeId?: string | null;
    draft: TimelineProject;
    uploadFiles: (files: File[]) => Promise<TimelineDirectMedia[]>;
    commitDraft: (updater: (current: TimelineProject) => TimelineProject) => void;
    selectClips: (clipIds: string[], primaryId: string | null) => void;
    message: TimelineUploadMessage;
};

export type TimelineTrackVideoUploadController = {
    pending: TimelineVideoUploadTarget | null;
    inputRef: RefObject<HTMLInputElement | null>;
    selectTrackAt: (trackId: string | null, atMs: number) => void;
    clear: () => void;
    openPicker: () => void;
    handleSelectedFiles: (files: FileList | File[] | null) => Promise<void>;
};

/**
 * 记录视频轨空白单击时刻与目标轨道，上传完成后仅在同一时间线上下文内回写片段。
 * 关闭/切换画布或节点后，进行中的上传结果会被丢弃；文件选择取消不会触发生成目标或片段。
 */
export function useTimelineTrackVideoUpload({
    open,
    projectId,
    nodeId = null,
    draft,
    uploadFiles,
    commitDraft,
    selectClips,
    message,
}: UseTimelineTrackVideoUploadOptions): TimelineTrackVideoUploadController {
    const [pending, setPending] = useState<TimelineVideoUploadTarget | null>(null);
    const pendingRef = useRef<TimelineVideoUploadTarget | null>(null);
    const inputRef = useRef<HTMLInputElement>(null);
    const draftRef = useRef(draft);
    draftRef.current = draft;
    const openRef = useRef(open);
    openRef.current = open;
    const contextRef = useRef({ projectId, nodeId });
    contextRef.current = { projectId, nodeId };
    const mountedRef = useRef(true);
    const sessionRef = useRef(0);

    const clear = useCallback(() => {
        pendingRef.current = null;
        setPending(null);
    }, []);

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
            sessionRef.current += 1;
        };
    }, []);

    useEffect(() => {
        sessionRef.current += 1;
        pendingRef.current = null;
        setPending(null);
        return () => {
            sessionRef.current += 1;
        };
    }, [open, projectId, nodeId]);

    const selectTrackAt = useCallback((trackId: string | null, atMs: number) => {
        if (!trackId) {
            clear();
            return;
        }
        const track = draftRef.current.tracks.find((item) => item.id === trackId);
        if (!track || track.kind !== "video" || track.locked) {
            clear();
            return;
        }
        const next = { trackId: track.id, atMs: Math.max(0, Math.round(atMs)) };
        pendingRef.current = next;
        setPending(next);
    }, [clear]);

    const openPicker = useCallback(() => {
        const target = pendingRef.current;
        if (!target) return;
        const track = draftRef.current.tracks.find((item) => item.id === target.trackId);
        if (!track || track.kind !== "video" || track.locked) {
            clear();
            message.warning("视频轨已锁定或不存在");
            return;
        }
        inputRef.current?.click();
    }, [clear, message]);

    const handleSelectedFiles = useCallback(async (files: FileList | File[] | null) => {
        const target = pendingRef.current;
        const list = files ? Array.from(files) : [];
        if (!target || !list.length) return;
        const videoFiles = list.filter((file) => uploadNodeType(file) === CanvasNodeType.Video);
        if (!videoFiles.length) {
            message.warning("请选择视频文件");
            return;
        }
        const track = draftRef.current.tracks.find((item) => item.id === target.trackId);
        if (!track || track.kind !== "video" || track.locked) {
            clear();
            message.warning("视频轨已锁定或不存在");
            return;
        }
        clear();
        const session = sessionRef.current;
        const contextProjectId = contextRef.current.projectId;
        const contextNodeId = contextRef.current.nodeId;
        const isCurrentContext = () => (
            mountedRef.current
            && openRef.current
            && sessionRef.current === session
            && contextRef.current.projectId === contextProjectId
            && contextRef.current.nodeId === contextNodeId
        );
        try {
            const medias = await uploadFiles(videoFiles.slice(0, 1));
            if (!isCurrentContext()) return;
            const videoMedias = medias.filter((media) => media.kind === "video");
            if (!videoMedias.length) return;
            let lastTitle = "";
            for (const media of videoMedias) {
                if (!isCurrentContext()) return;
                const now = Date.now();
                const planned = insertTargetedVideoMedia(draftRef.current, media, target, now);
                if (!planned) {
                    message.warning("视频轨已锁定或不存在");
                    return;
                }
                commitDraft((current) => insertTargetedVideoMedia(current, media, target, now)?.project ?? current);
                selectClips([planned.clip.id], planned.clip.id);
                lastTitle = planned.clip.title || "视频片段";
            }
            if (lastTitle) message.success(`已添加「${lastTitle}」到时间线`);
        } catch (error) {
            if (!isCurrentContext()) return;
            message.error(error instanceof Error ? `素材上传失败：${error.message}` : "素材上传失败");
        }
    }, [clear, commitDraft, message, selectClips, uploadFiles]);

    return { pending, inputRef, selectTrackAt, clear, openPicker, handleSelectedFiles };
}

export function TimelineTrackVideoUploadInput({
    controller,
}: {
    controller: TimelineTrackVideoUploadController;
}) {
    return (
        <input
            ref={controller.inputRef}
            type="file"
            accept={TIMELINE_VIDEO_UPLOAD_ACCEPT}
            className="hidden"
            data-timeline-video-upload-input
            onChange={(event) => {
                const files = Array.from(event.currentTarget.files ?? []);
                event.currentTarget.value = "";
                void controller.handleSelectedFiles(files);
            }}
        />
    );
}
