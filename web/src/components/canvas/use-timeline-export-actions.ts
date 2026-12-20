import { useCallback, useEffect, useRef, useState } from "react";

import { exportTimelineFcpxmlPackage } from "@/lib/timeline/timeline-fcpxml";
import { downloadOwnedOrBrowserMedia } from "@/services/desktop-media-save";
import { isCreativePreviewMode } from "@/services/workspace-mode";
import type { CanvasNodeData } from "@/types/canvas";
import type { TimelineProject } from "@/types/timeline";

import { executeTimelineRender, type TimelineRenderOutcome } from "./canvas-timeline-export";
import { exportTimelineArchive } from "./timeline-archive";

export type AssembledResourceNodeInput = {
    resourceId: string;
    title: string;
    durationMs?: number;
    width?: number;
    height?: number;
    size?: number;
    mimeType?: string;
};

type UseTimelineExportActionsOptions = {
    open: boolean;
    projectId?: string;
    draft: TimelineProject;
    nodes: CanvasNodeData[];
    defaultBaseTitle: string;
    message: { success: (text: string) => void; error: (text: string) => void };
    onCreateAssembledNode?: (blob: Blob, title: string) => Promise<CanvasNodeData | null>;
    onCreateAssembledNodeFromResource?: (input: AssembledResourceNodeInput) => Promise<CanvasNodeData | null>;
};

export function useTimelineExportActions({
    open,
    projectId,
    draft,
    nodes,
    defaultBaseTitle,
    message,
    onCreateAssembledNodeFromResource,
}: UseTimelineExportActionsOptions) {
    const [activeExport, setActiveExport] = useState<"media" | "archive" | null>(null);
    const exporting = activeExport !== null;
    const [finalizingExport, setFinalizingExport] = useState(false);
    const [exportPercent, setExportPercent] = useState(0);
    const [exportDetail, setExportDetail] = useState("");
    const finalizingExportRef = useRef(false);
    const exportControllerRef = useRef<AbortController | null>(null);

    useEffect(() => {
        if (!open) exportControllerRef.current?.abort();
        return () => exportControllerRef.current?.abort();
    }, [open, projectId]);

    const finishExport = useCallback(() => {
        exportControllerRef.current = null;
        finalizingExportRef.current = false;
        setActiveExport(null);
        setFinalizingExport(false);
        setExportPercent(0);
        setExportDetail("");
    }, []);

    const runRender = useCallback(async (): Promise<TimelineRenderOutcome> => {
        if (exportControllerRef.current) throw new Error("正在导出，请等待当前操作完成");
        setActiveExport("media");
        const controller = new AbortController();
        exportControllerRef.current = controller;
        setExportPercent(0);
        setExportDetail("准备导出");
        return executeTimelineRender({
            projectId,
            draft,
            nodes,
            controller,
            onProgress: (percent, detail) => {
                setExportPercent(percent);
                setExportDetail(detail);
            },
        });
    }, [draft, nodes, projectId]);

    const handleExport = useCallback(async () => {
        if (exportControllerRef.current) return;
        try {
            const outcome = await runRender();
            finalizingExportRef.current = true;
            setFinalizingExport(true);
            setExportDetail("正在保存成片");
            const fileName = `${defaultBaseTitle}.mp4`;
            const saved = await downloadOwnedOrBrowserMedia({ fileName, resourceId: outcome.resourceId });
            if (saved === "saved") message.success("成片导出完成");
        } catch (error) {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                message.error(error instanceof Error ? error.message : "导出失败");
            }
        } finally {
            finishExport();
        }
    }, [defaultBaseTitle, finishExport, message, runRender]);

    const handleArchive = useCallback(async () => {
        if (exportControllerRef.current) return;
        const controller = new AbortController();
        exportControllerRef.current = controller;
        setActiveExport("archive");
        try {
            const size = await exportTimelineArchive(projectId ?? "", draft, controller.signal, (percent, detail) => {
                setExportPercent(percent);
                setExportDetail(detail);
            });
            if (!controller.signal.aborted) message.success(`素材包已生成（${size}），已发起下载`);
        } catch (error) {
            if (!controller.signal.aborted) message.error(error instanceof Error ? error.message : "素材打包失败，请重试");
        } finally {
            finishExport();
        }
    }, [draft, finishExport, message, projectId]);

    const handleExportFcpxml = useCallback(async () => {
        if (exportControllerRef.current) return;
        const controller = new AbortController();
        exportControllerRef.current = controller;
        setActiveExport("media");
        setExportPercent(5);
        setExportDetail("准备剪辑工程包…");
        try {
            const outcome = await exportTimelineFcpxmlPackage({
                draft,
                nodes,
                title: defaultBaseTitle,
                signal: controller.signal,
                onProgress: (percent, detail) => {
                    setExportPercent(percent);
                    setExportDetail(detail);
                },
                onSaving: () => {
                    finalizingExportRef.current = true;
                    setFinalizingExport(true);
                },
            });
            if (outcome.status === "saved") {
                message.success(`剪辑工程包已导出（${outcome.mediaCount} 个素材${outcome.subtitleCount ? `、${outcome.subtitleCount} 条字幕` : ""}），可导入达芬奇 / FCP / Premiere`);
            }
        } catch (error) {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                message.error(error instanceof Error ? error.message : "剪辑工程包导出失败");
            }
        } finally {
            finishExport();
        }
    }, [defaultBaseTitle, draft, finishExport, message, nodes]);

    const handleCreateAssembledNode = useCallback(async () => {
        if (exportControllerRef.current) return;
        try {
            const outcome = await runRender();
            finalizingExportRef.current = true;
            setFinalizingExport(true);
            setExportDetail("正在保存新片段");
            const nextTitle = `${defaultBaseTitle}-新片段`;
            if (!onCreateAssembledNodeFromResource) throw new Error("当前视图不支持直接绑定渲染结果");
            const created = await onCreateAssembledNodeFromResource({
                resourceId: outcome.resourceId,
                title: nextTitle,
                durationMs: outcome.durationMs,
                width: outcome.width,
                height: outcome.height,
                size: outcome.size,
            });
            if (created) message.success("已生成新视频片段并放到画布，可继续编辑字幕与样式");
        } catch (error) {
            if (!(error instanceof DOMException && error.name === "AbortError")) {
                message.error(error instanceof Error ? error.message : "生成新片段失败");
            }
        } finally {
            finishExport();
        }
    }, [defaultBaseTitle, finishExport, message, onCreateAssembledNodeFromResource, runRender]);

    const abortExport = useCallback(() => {
        if (!finalizingExportRef.current) exportControllerRef.current?.abort();
    }, []);

    return {
        exporting,
        finalizingExport,
        exportPercent,
        exportDetail,
        isExportBusy: () => Boolean(exportControllerRef.current),
        isFinalizingExport: () => finalizingExportRef.current,
        abortExport,
        handleExport,
        archive: isCreativePreviewMode() ? { packing: activeExport === "archive", onDownload: handleArchive } : undefined,
        handleExportFcpxml,
        handleCreateAssembledNode,
    };
}
