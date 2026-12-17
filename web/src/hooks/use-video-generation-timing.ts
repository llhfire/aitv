import { useEffect, useState } from "react";

import { extractOwnedResourceId } from "@/lib/canvas/canvas-resource-id";
import { videoGenerationTiming, type VideoGenerationTiming } from "@/lib/canvas/video-generation-timing";
import { queryGenerationTask } from "@/services/api/task-center";
import type { CanvasNodeData } from "@/types/canvas";

/** Read the task without modifying a canvas or attributing an older video to a newer run. */
export function useVideoGenerationTiming(node: CanvasNodeData | null | undefined, enabled = true): VideoGenerationTiming | null {
    const taskId = node?.metadata?.taskId || "";
    const resourceId = extractOwnedResourceId(node?.metadata?.storageKey, node?.metadata?.content);
    const key = `${node?.id || ""}:${taskId}:${resourceId || ""}`;
    const [result, setResult] = useState<{ key: string; timing: VideoGenerationTiming | null }>();

    useEffect(() => {
        if (!enabled || !taskId || !resourceId) return;
        const controller = new AbortController();
        void queryGenerationTask(taskId, { signal: controller.signal })
            .then((task) => videoGenerationTiming(task, resourceId))
            .then((timing) => { if (!controller.signal.aborted) setResult({ key, timing }); })
            .catch(() => { if (!controller.signal.aborted) setResult({ key, timing: null }); });
        return () => controller.abort();
    }, [enabled, key, taskId, resourceId]);

    return enabled && result?.key === key ? result.timing : null;
}
