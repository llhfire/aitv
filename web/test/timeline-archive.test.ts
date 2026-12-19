import { afterEach, expect, test } from "bun:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";

import { exportTimelineArchive } from "@/components/canvas/timeline-archive";
import { CanvasTimelineInspector, type CanvasTimelineInspectorProps } from "@/components/canvas/canvas-timeline-inspector";
import { canvasThemes } from "@/lib/canvas-theme";
import { apiClient } from "@/services/api/request";
import type { TimelineProject } from "@/types/timeline";

const draft: TimelineProject = {
    version: 2,
    tracks: [{ id: "v", kind: "video", label: "画面", order: 0 }],
    durationMs: 400,
    clips: [{
        id: "c", kind: "video", nodeId: "n", trackId: "v", startMs: 0, durationMs: 400, sourceStartMs: 600,
        directMedia: { id: "vid", title: "开场", kind: "video", storageKey: "resource:video", url: "https://example.invalid/temp", dataUrl: "data:video/mp4;base64,AABB" },
    }],
};
const created = { id: "job-01", projectId: "story", type: "timeline_archive", status: "queued", estimatedBytes: 1024 };
const adapter = apiClient.defaults.adapter;
const savedDocument = Object.getOwnPropertyDescriptor(globalThis, "document");
afterEach(() => {
    apiClient.defaults.adapter = adapter;
    if (savedDocument) Object.defineProperty(globalThis, "document", savedDocument);
    else Reflect.deleteProperty(globalThis, "document");
});
function envelope(data: unknown) {
    return { data: { code: 0, data, msg: "" }, status: 200, statusText: "OK", headers: {}, config: {} as never };
}

test("archive submits draft references, reports original size and starts one authenticated ZIP download", async () => {
    const clicks: string[] = [];
    const progress: string[] = [];
    const urls: string[] = [];
    const link = { href: "", download: "", click() { clicks.push(this.href); }, remove() {} };
    Object.defineProperty(globalThis, "document", { configurable: true, value: {
        createElement: () => link, body: { appendChild() {} },
    } });
    let submitted;
    apiClient.defaults.adapter = async config => {
        urls.push(config.url!);
        if (config.method === "post") {
            submitted = JSON.parse(config.data);
            return envelope(created);
        }
        return envelope({ ...created, status: "succeeded", resultJson: JSON.stringify({
            fileName: "夜雨-素材包.zip", size: 2048, url: "https://example.invalid/forged",
        }) });
    };
    const size = await exportTimelineArchive("story", draft, new AbortController().signal, (_, detail) => progress.push(detail));
    expect(urls).toEqual(["/timeline/archives", "/tasks/job-01"]);
    expect(submitted.projectId).toBe("story");
    expect(submitted.timeline.clips[0]).toMatchObject({ sourceStartMs: 600, durationMs: 400, title: "开场", directMedia: { storageKey: "resource:video" } });
    expect(submitted.timeline.clips[0].directMedia.url).toBeUndefined();
    expect(submitted.timeline.clips[0].directMedia.dataUrl).toBeUndefined();
    expect(draft.clips[0].directMedia?.url).toBeTruthy();
    expect(progress.join(" ")).toContain("1.0 KB");
    expect(size).toBe("2.0 KB");
    expect(clicks).toEqual(["/api/tasks/job-01/archive"]);
    expect(link.download).toBe("夜雨-素材包.zip");
});

test("cancelling after submission cancels the server task and never downloads", async () => {
    const abort = new AbortController();
    const urls: string[] = [];
    apiClient.defaults.adapter = async config => {
        urls.push(config.url!);
        return envelope(config.url?.endsWith("/cancel") ? { ...created, status: "cancelled" } : created);
    };
    await expect(exportTimelineArchive("story", draft, abort.signal, percent => {
        if (percent > 0) abort.abort();
    })).rejects.toThrow();
    expect(urls).toEqual(["/timeline/archives", "/tasks/job-01/cancel"]);
});

test("failed archive preserves the missing clip name without a download", async () => {
    apiClient.defaults.adapter = async config => envelope(config.method === "post" ? created : {
        ...created, status: "failed", error: "原文件「开场」读取不完整，请重试",
    });
    await expect(exportTimelineArchive("story", draft, new AbortController().signal, () => {})).rejects.toThrow("开场");
});

test("archive action is visible in both timeline modes and shows cancellable progress", () => {
    for (const advancedMode of [true, false]) {
        const html = renderToStaticMarkup(createElement(CanvasTimelineInspector, {
            draft, advancedMode, theme: advancedMode ? canvasThemes.dark : canvasThemes.light, durationMs: 400,
            selectedMediaClip: null, selectedSubtitleClip: null, exporting: true, saving: false,
            hasRenderableMedia: true, exportDetail: "正在打包原始素材", exportPercent: 25,
            archive: { packing: true, onDownload: () => {} },
        } as CanvasTimelineInspectorProps));
        expect(html).toContain("下载素材包");
        expect(html).toContain("取消打包");
        expect(html).toContain("<progress");
        expect(html).toContain("正在打包原始素材");
        expect(html).toContain("导出成片");
    }
});
