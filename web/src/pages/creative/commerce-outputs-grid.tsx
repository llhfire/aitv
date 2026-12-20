import { Check, Copy, Download, FileJson, Film, Subtitles } from "lucide-react";
import copy from "copy-to-clipboard";
import { useState } from "react";
import { Link } from "react-router";

import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import { resourceDownloadUrl, resourceFileUrl } from "@/services/api/resources";
import type { CommerceEDL, CommerceProject } from "@/services/api/creative-commerce";
import { buildTimelineExportDraft, exportEDLAsSRT } from "./commerce-timeline-bridge";
import {
    commerceErrorMessage,
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    formatDateTime,
    formatEdlTime,
    type CommerceFeedback,
} from "./commerce-workbench-shared";
import { downloadTextFile } from "./toolbox-panel-shared";

export type CommerceOutputsGridProps = {
    project: CommerceProject;
    edl: CommerceEDL | null;
    onFeedback: (feedback: CommerceFeedback) => void;
};

function safeFileBase(title: string): string {
    const cleaned = title.trim().replace(/[\\/:*?"<>|]+/g, "-").replace(/\s+/g, "-");
    return cleaned || "带货成片";
}

export function CommerceOutputsGrid({ project, edl, onFeedback }: CommerceOutputsGridProps) {
    const outputs = Array.isArray(project.outputs) ? project.outputs : [];
    const baseName = safeFileBase(project.title || "带货成片");
    const srtText = exportEDLAsSRT(edl);
    const [shareState, setShareState] = useState<"idle" | "copied" | "error">("idle");

    function handleCopyProjectLink() {
        void Promise.resolve(copy(window.location.href)).then((ok) => {
            setShareState(ok ? "copied" : "error");
            if (ok) window.setTimeout(() => setShareState("idle"), 2000);
        });
    }

    function handleExportSrt() {
        if (!srtText.trim()) {
            onFeedback({ tone: "warning", text: "当前剪辑方案暂无有效字幕，无法导出 .srt 文件。" });
            return;
        }
        try {
            downloadTextFile(`${baseName}-字幕.srt`, srtText, "application/x-subrip;charset=utf-8");
            onFeedback({ tone: "success", text: "已下载 .srt 字幕文件。" });
        } catch (error) {
            onFeedback({ tone: "error", text: commerceErrorMessage(error, "导出 SRT 失败，请稍后重试。") });
        }
    }

    function handleExportTimelineJson() {
        try {
            const draft = buildTimelineExportDraft({ ...project, edl: edl ?? project.edl });
            const content = JSON.stringify(draft, null, 2);
            downloadTextFile(`${baseName}-timeline.json`, content, "application/json;charset=utf-8");
            onFeedback({ tone: "success", text: "已导出多轨时间线 JSON 草稿。" });
        } catch (error) {
            onFeedback({ tone: "error", text: commerceErrorMessage(error, "导出时间线 JSON 失败，请稍后重试。") });
        }
    }

    return (
        <section className="space-y-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                    <h2 className="text-[var(--fs-heading)] font-semibold text-foreground">成片交付与精修</h2>
                    <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                        下载 9:16 成片与字幕，或导出多轨时间线 JSON 前往画布继续精修。
                    </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                    <button
                        type="button"
                        onClick={handleExportSrt}
                        disabled={!edl || !srtText.trim()}
                        className={COMMERCE_SECONDARY_BUTTON_CLASS}
                    >
                        <Subtitles className="size-3.5" aria-hidden />
                        下载 .srt 字幕
                    </button>
                    <button type="button" onClick={handleExportTimelineJson} className={COMMERCE_SECONDARY_BUTTON_CLASS}>
                        <FileJson className="size-3.5" aria-hidden />
                        导出多轨时间线 JSON
                    </button>
                    <button type="button" onClick={handleCopyProjectLink} className={COMMERCE_SECONDARY_BUTTON_CLASS}>
                        {shareState === "copied" ? <Check className="size-3.5 text-status-success" aria-hidden /> : <Copy className="size-3.5" aria-hidden />}
                        {shareState === "copied" ? "已复制分享链接" : shareState === "error" ? "复制失败，请手动复制" : "复制分享链接"}
                    </button>
                    <Link to="/canvas" className={COMMERCE_PRIMARY_BUTTON_CLASS}>
                        前往画布精修
                    </Link>
                </div>
            </div>

            {outputs.length > 0 ? (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
                    {outputs.map((output, index) => {
                        const variantLabel = output.variantLabel?.trim() || `成片 ${index + 1}`;
                        return (
                            <article key={output.id || `${output.resourceId}-${index}`} className="flex flex-col gap-2.5 rounded-xl border border-border bg-surface-secondary p-3">
                                <div className="overflow-hidden rounded-lg border border-border bg-background">
                                    <video
                                        src={resourceFileUrl(output.resourceId)}
                                        controls
                                        playsInline
                                        preload="metadata"
                                        className="w-full bg-surface-secondary"
                                        style={{ aspectRatio: "9 / 16", objectFit: "contain" }}
                                        aria-label={`成片视频：${variantLabel}`}
                                    />
                                </div>
                                <div className="space-y-1">
                                    <div className="flex flex-wrap items-center justify-between gap-1.5">
                                        <h3 className="text-[var(--fs-body)] font-medium text-foreground">{variantLabel}</h3>
                                        <span
                                            className={cn(
                                                "rounded-md border border-border px-1.5 py-0.5 text-[var(--fs-caption)] font-medium",
                                                output.burnedSubs ? "text-status-success" : "text-muted-foreground",
                                            )}
                                        >
                                            {output.burnedSubs ? "已烧录字幕" : "未烧录字幕"}
                                        </span>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                        <span>
                                            {output.width}×{output.height}
                                        </span>
                                        <span>时长 {formatEdlTime(output.durationMs)}</span>
                                        {output.createdAt ? <span>{formatDateTime(output.createdAt)}</span> : null}
                                    </div>
                                </div>
                                <div className="flex flex-wrap items-center gap-2">
                                    <Link className={COMMERCE_SECONDARY_BUTTON_CLASS} to={"/studio/tools?media=review&source="+encodeURIComponent(output.resourceId)+"&project="+encodeURIComponent(project.id)}>核对成片</Link>
                                    <a
                                        href={resourceDownloadUrl(output.resourceId)}
                                        download={`${baseName}-${variantLabel}.mp4`}
                                        className={COMMERCE_SECONDARY_BUTTON_CLASS}
                                    >
                                        <Download className="size-3.5" aria-hidden />
                                        下载 MP4
                                    </a>
                                    <button
                                        type="button"
                                        onClick={handleExportSrt}
                                        disabled={!edl || !srtText.trim()}
                                        className={COMMERCE_SECONDARY_BUTTON_CLASS}
                                    >
                                        <Subtitles className="size-3.5" aria-hidden />
                                        下载 .srt
                                    </button>
                                </div>
                                <p className="text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                    手机端可长按视频画面保存到相册；如无法保存，请点击「下载 MP4」。
                                </p>
                            </article>
                        );
                    })}
                </div>
            ) : (
                <EmptyState
                    size="compact"
                    icon={Film}
                    title="尚未渲染成片"
                    description="完成口播对齐并点击「一键渲染成片」后，成片会出现在这里，可下载 MP4 与字幕或导出到画布精修。"
                />
            )}
        </section>
    );
}

export default CommerceOutputsGrid;
