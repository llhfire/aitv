import { formatBytes } from "@/lib/image-utils";
import { normalizeTimelineProject } from "@/lib/timeline/timeline-tracks";
import { cancelGenerationTask, findGenerationTaskByOperation, waitForGenerationTask } from "@/services/api/task-center";
import { createTimelineArchiveTask } from "@/services/api/timeline-tasks";
import { downloadTimelineArchive } from "@/services/desktop-media-save";
import { nextLocalExecutorClientOperationId } from "@/services/local-executor-session";
import type { TimelineProject } from "@/types/timeline";

export async function exportTimelineArchive(
    projectId: string,
    draft: TimelineProject,
    signal: AbortSignal,
    report: (percent: number, detail: string) => void,
) {
    signal.throwIfAborted();
    if (!projectId.trim()) throw new Error("请先保存画布再下载素材包");
    const clientOperationId = nextLocalExecutorClientOperationId(null);
    const timeline = normalizeTimelineProject(draft);
    // Direct media may have transient previews, including data URLs. The server
    // needs only owned storage references and the editing metadata.
    timeline.clips = timeline.clips.map(clip => {
        const media = clip.directMedia;
        if (!media) return clip;
        const { id, kind, storageKey, assetId, title } = media;
        return { ...clip, title: clip.title || title, directMedia: { id, kind, storageKey, assetId, title } };
    });
    let taskId: string | undefined;
    try {
        report(0, "正在整理素材清单");
        const created = await createTimelineArchiveTask({ projectId, timeline, clientOperationId }, signal);
        if (!created.id || created.projectId !== projectId || created.type !== "timeline_archive") {
            throw new Error("未取得素材包任务，请重新打包");
        }
        taskId = created.id;
        signal.throwIfAborted();
        const size = formatBytes(created.estimatedBytes);
        const estimate = size ? ` · 原文件约 ${size}` : "";
        report(5, `准备打包${estimate}`);
        const done = await waitForGenerationTask(taskId, {
            initialTask: created,
            intervalMs: 1000,
            timeoutMs: 62 * 60 * 1000,
            signal,
            onTaskUpdate(task) {
                if (signal.aborted || task.status !== "running") return;
                const stage = task.stage && task.stage !== "running" ? task.stage : "正在打包";
                report(task.progress ?? 10, `${stage}${estimate}`);
            },
        });
        signal.throwIfAborted();
        const result = JSON.parse(done.resultJson || "{}");
        if (done.id !== taskId || done.type !== "timeline_archive" || done.projectId !== projectId
            || typeof result.fileName !== "string" || !result.fileName.endsWith(".zip") || !(result.size > 0)) {
            throw new Error("未取得完整素材包，请重新打包");
        }
        downloadTimelineArchive(taskId, result.fileName);
        return formatBytes(result.size);
    } catch (error) {
        if (signal.aborted) {
            // The server may have accepted the POST before its response was aborted.
            const id = taskId || (await findGenerationTaskByOperation(clientOperationId, projectId))?.id;
            if (id) await cancelGenerationTask(id);
            signal.throwIfAborted();
        }
        throw error;
    }
}
