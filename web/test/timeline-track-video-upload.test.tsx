import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";

import { CanvasTimelineTrackArea } from "@/components/canvas/canvas-timeline-tracks";
import { canvasThemes } from "@/lib/canvas-theme";
import { insertTargetedVideoMedia } from "@/lib/timeline/timeline-media-insertion";
import { createDefaultTracks } from "@/lib/timeline/timeline-tracks";
import { createCanvasOwnerLifetime } from "@/pages/canvas/canvas-owner-epoch";
import { uploadTimelineLocalMediaFiles } from "@/pages/canvas/canvas-timeline-media-upload";
import { createOwnedCanvasUploadGuard } from "@/pages/canvas/canvas-upload-ownership";
import type { TimelineDirectMedia, TimelineProject } from "@/types/timeline";

const videoMedia = (id = "uploaded-1"): TimelineDirectMedia => ({
    id,
    kind: "video",
    title: "新上传视频",
    storageKey: `resource:res-${id}`,
    url: `/api/resources/res-${id}/file`,
    durationMs: 4_000,
    mimeType: "video/mp4",
});

function baseProject(): TimelineProject {
    return {
        version: 2,
        durationMs: 12_000,
        tracks: [
            ...createDefaultTracks(),
            { id: "video-2", kind: "video", label: "视频 2", order: 3 },
        ],
        clips: [
            { id: "first", kind: "video", nodeId: "n1", trackId: "video-1", startMs: 0, durationMs: 4_000, directMedia: { id: "first", kind: "video", title: "第一段" } },
            { id: "second", kind: "video", nodeId: "n2", trackId: "video-2", startMs: 6_000, durationMs: 2_000, directMedia: { id: "second", kind: "video", title: "第二段" } },
        ],
    };
}

describe("视频轨空白单击上传落位", () => {
    test("按点击时刻与记录的目标轨道插入片段，不落到其他视频轨", () => {
        const project = baseProject();
        const inserted = insertTargetedVideoMedia(project, videoMedia(), { trackId: "video-2", atMs: 2_000 }, 1234);
        expect(inserted).not.toBeNull();
        expect(inserted!.clip).toMatchObject({
            kind: "video",
            trackId: "video-2",
            startMs: 2_000,
            durationMs: 4_000,
            title: "新上传视频",
        });
        expect(inserted!.clip.directMedia?.storageKey).toBe("resource:res-uploaded-1");
        expect(inserted!.project.clips.filter((clip) => clip.trackId === "video-2")).toHaveLength(2);
        expect(inserted!.project.clips.find((clip) => clip.id === "second")?.startMs).toBe(6_000);
        expect(inserted!.project.durationMs).toBe(12_000);
    });

    test("相邻片段冲突时复用最近空位策略，不覆盖原有片段", () => {
        const project = baseProject();
        project.clips.push(
            { id: "third", kind: "video", nodeId: "n3", trackId: "video-1", startMs: 8_000, durationMs: 4_000, directMedia: { id: "third", kind: "video", title: "第三段" } },
        );
        const inserted = insertTargetedVideoMedia(project, videoMedia(), { trackId: "video-1", atMs: 2_000 }, 1234);
        expect(inserted).not.toBeNull();
        // [2000,6000) 与首段 [0,4000) 冲突，最近可用空位是 [4000,8000)
        expect(inserted!.clip.startMs).toBe(4_000);
        expect(inserted!.project.clips.find((clip) => clip.id === "first")).toMatchObject({ startMs: 0, durationMs: 4_000 });
        expect(inserted!.project.clips.find((clip) => clip.id === "third")).toMatchObject({ startMs: 8_000, durationMs: 4_000 });
        const clipsOnTrack = inserted!.project.clips.filter((clip) => clip.trackId === "video-1").sort((a, b) => a.startMs - b.startMs);
        for (let index = 1; index < clipsOnTrack.length; index += 1) {
            expect(clipsOnTrack[index - 1].startMs + clipsOnTrack[index - 1].durationMs).toBeLessThanOrEqual(clipsOnTrack[index].startMs);
        }
    });

    test("锁定或缺失的目标轨道与非视频素材不会写入项目", () => {
        const locked = baseProject();
        locked.tracks = locked.tracks.map((track) => (track.id === "video-2" ? { ...track, locked: true } : track));
        expect(insertTargetedVideoMedia(locked, videoMedia(), { trackId: "video-2", atMs: 0 })).toBeNull();
        expect(insertTargetedVideoMedia(baseProject(), videoMedia(), { trackId: "missing", atMs: 0 })).toBeNull();
        expect(insertTargetedVideoMedia(baseProject(), { ...videoMedia(), kind: "audio" }, { trackId: "video-1", atMs: 0 })).toBeNull();
        expect(locked.clips).toHaveLength(2);
    });

    test("轨道区域在点击时刻渲染可聚焦的原生按钮，提供明确可访问名与位置标记", () => {
        const draft = baseProject();
        const markup = renderToStaticMarkup(
            <CanvasTimelineTrackArea
                draft={draft}
                nodes={[]}
                theme={canvasThemes.dark}
                pxPerMs={0.096}
                durationMs={draft.durationMs}
                playheadMs={0}
                trackWidth={960}
                selectedClipIds={new Set()}
                trackAreaRef={{ current: null }}
                scrollRef={{ current: null }}
                onSeek={() => {}}
                onSelectClips={() => {}}
                onClipPointerDown={() => {}}
                onClipPointerMove={() => {}}
                onClipPointerUp={() => {}}
                onToggleTrackMute={() => {}}
                onToggleTrackVisibility={() => {}}
                onUploadFiles={() => {}}
                onTriggerUpload={() => {}}
                pendingVideoUpload={{ trackId: "video-2", atMs: 2_000 }}
                onVideoTrackBlankClick={() => {}}
                onTriggerVideoUpload={() => {}}
                onCancelVideoUpload={() => {}}
            />,
        );
        expect(markup).toContain('data-timeline-video-upload-trigger="video-2"');
        expect(markup).toContain('data-timeline-video-upload-at-ms="2000"');
        expect(markup).toContain('aria-label="在 00:02.0 上传视频到 视频 2"');
        expect(markup).toContain('type="button"');
        expect(markup).toContain('left:192px');
        expect(markup).toContain(">上传视频</span>");
    });

    test("复用上传路径失败时返回空且只报错，不伪造上传成功", async () => {
        const lifetime = createCanvasOwnerLifetime();
        const guard = createOwnedCanvasUploadGuard({
            lifetime,
            canvasId: "canvas-upload-failure",
            getLiveCanvasId: () => "canvas-upload-failure",
        });
        const messages: string[] = [];
        const uploaded = await uploadTimelineLocalMediaFiles({
            files: [new File([new Uint8Array([1, 2, 3])], "broken.mp4", { type: "video/mp4" })],
            guard,
            message: {
                warning: (text) => messages.push(`warn:${text}`),
                success: (text) => messages.push(`ok:${text}`),
                error: (text) => messages.push(`err:${text}`),
            },
            uploadMedia: async () => {
                throw new Error("网络断开");
            },
            persistTimelineMedia: async () => "should-not-run",
        });
        expect(uploaded).toEqual([]);
        expect(messages).toEqual(["err:素材上传失败：网络断开"]);
        expect(messages.some((item) => item.startsWith("ok:"))).toBe(false);
    });
});
