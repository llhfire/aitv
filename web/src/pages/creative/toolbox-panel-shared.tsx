import { App } from "antd";
import { useCallback, useEffect, useRef } from "react";

import { CreativeMediaPicker, type CreativeMediaResource } from "@/components/creative/creative-media-picker";
import type { CreativeToolsCapabilities } from "@/services/api/creative-tools";

export type ToolboxPanelProps = {
    resources: CreativeMediaResource[];
    capabilities: CreativeToolsCapabilities | null;
    onRefreshResources: () => Promise<void> | void;
    resourcePage?: number;
    hasNextResources?: boolean;
    onResourcePageChange?: (page: number) => void;
};

export const TOOLBOX_INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-2 text-[var(--fs-body)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none disabled:opacity-60";

export const TOOLBOX_LINK_BUTTON_CLASS =
    "inline-flex items-center gap-1.5 rounded-lg border border-border bg-surface-secondary px-2.5 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover";

export const TOOLBOX_FIELD_LABEL_CLASS = "mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground";

export function formatBytes(bytes?: number): string {
    if (!bytes || bytes <= 0 || !Number.isFinite(bytes)) return "—";
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export function formatDurationMs(ms?: number): string {
    if (!ms || ms <= 0 || !Number.isFinite(ms)) return "—";
    const totalSeconds = Math.round(ms / 1000);
    const minutes = Math.floor(totalSeconds / 60);
    const seconds = totalSeconds % 60;
    return minutes > 0 ? `${minutes}分${String(seconds).padStart(2, "0")}秒` : `${seconds}秒`;
}

export function isAbortError(error: unknown): boolean {
    return error instanceof DOMException && error.name === "AbortError";
}

export function downloadTextFile(filename: string, content: string, mime = "text/plain;charset=utf-8") {
    if (typeof document === "undefined") return;
    const blob = new Blob([content], { type: mime });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = filename;
    document.body.appendChild(anchor);
    anchor.click();
    anchor.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 0);
}

/** 每次发起新请求前中止上一个未完成请求，组件卸载时一并中止。 */
export function useAbortableRequest() {
    const controllerRef = useRef<AbortController | null>(null);
    useEffect(() => () => controllerRef.current?.abort(), []);
    return useCallback(() => {
        controllerRef.current?.abort();
        const controller = new AbortController();
        controllerRef.current = controller;
        return controller.signal;
    }, []);
}

/** 统一走 navigator.clipboard.writeText 并通过 AntD App 消息反馈结果。 */
export function useToolboxCopy() {
    const { message } = App.useApp();
    return useCallback(
        async (text: string, successText = "已复制") => {
            try {
                if (typeof navigator === "undefined" || typeof navigator.clipboard?.writeText !== "function") {
                    throw new Error("clipboard_unavailable");
                }
                await navigator.clipboard.writeText(text);
                message.success(successText);
            } catch {
                message.error("复制失败，请手动选中文本复制");
            }
        },
        [message],
    );
}

export function PanelMediaPicker({
    label,
    hint,
    mediaKind,
    selectedId,
    onSelect,
    resources,
    resourcePage = 1,
    hasNextResources = false,
    onResourcePageChange,
    onRefreshResources,
    disabled = false,
}: {
    label: string;
    hint?: string;
    mediaKind: "image" | "video" | "audio";
    selectedId: string;
    onSelect: (id: string) => void;
    resources: CreativeMediaResource[];
    resourcePage?: number;
    hasNextResources?: boolean;
    onResourcePageChange?: (page: number) => void;
    onRefreshResources: () => Promise<void> | void;
    disabled?: boolean;
}) {
    return (
        <CreativeMediaPicker
            label={label}
            hint={hint}
            mediaKind={mediaKind}
            maxSelect={1}
            selectedIds={selectedId ? [selectedId] : []}
            onChange={(ids) => onSelect(ids[0] || "")}
            resources={resources}
            page={resourcePage}
            hasNext={hasNextResources}
            onPageChange={(page) => onResourcePageChange?.(page)}
            onUploaded={() => onRefreshResources()}
            disabled={disabled}
        />
    );
}
