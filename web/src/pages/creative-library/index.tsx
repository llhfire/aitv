import { Button } from "antd";
import { Download, Film, Image as ImageIcon, Music, Play, Upload } from "lucide-react";
import { useEffect, useRef, useState, type FormEvent } from "react";

import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { listCreativeLibrary } from "@/services/api/creative-library";
import {
    resourceDownloadUrl,
    resourceFileUrl,
    resourceThumbnailUrl,
    uploadResourceFile,
    type RemoteResource,
} from "@/services/api/resources";
import { MediaDetails } from "./media-details";

const mediaName: Record<string, string> = { image: "图片", video: "视频", audio: "音频" };

function formatFileSize(bytes?: number): string {
    if (!bytes || bytes <= 0) return "";
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function LibraryCardPreview({
    item,
    onPlayVideo,
}: {
    item: RemoteResource;
    onPlayVideo: (item: RemoteResource) => void;
}) {
    const [thumbFailed, setThumbFailed] = useState(false);
    const thumbUrl = resourceThumbnailUrl(item.id);
    const fileUrl = resourceFileUrl(item.id);

    if (item.kind === "image") {
        return (
            <div className="relative flex h-44 w-full items-center justify-center overflow-hidden bg-surface-secondary">
                {!thumbFailed ? (
                    <img
                        src={thumbUrl}
                        alt="图片缩略图"
                        loading="lazy"
                        decoding="async"
                        onError={() => setThumbFailed(true)}
                        className="h-full w-full object-contain"
                    />
                ) : (
                    <div className="flex flex-col items-center gap-1.5 text-[var(--fs-caption)] text-muted-foreground">
                        <ImageIcon className="size-6" />
                        <span>缩略图暂不可用</span>
                    </div>
                )}
            </div>
        );
    }

    if (item.kind === "video") {
        // 视频列表只加载轻量封面缩略图，绝不挂载 <video> 预缓存流；点击打开播放器后再开始缓冲。
        return (
            <button
                type="button"
                aria-label="播放视频"
                onClick={() => onPlayVideo(item)}
                className="group relative flex h-44 w-full items-center justify-center overflow-hidden bg-surface-secondary text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
                {!thumbFailed ? (
                    <img
                        src={thumbUrl}
                        alt="视频封面"
                        loading="lazy"
                        decoding="async"
                        onError={() => setThumbFailed(true)}
                        className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.02]"
                    />
                ) : (
                    <div className="flex flex-col items-center gap-1.5 text-[var(--fs-caption)] text-muted-foreground">
                        <Film className="size-7" />
                        <span>点击播放视频</span>
                    </div>
                )}
                <span className="absolute inset-0 flex items-center justify-center bg-background/20 transition-colors group-hover:bg-background/30">
                    <span className="flex size-11 items-center justify-center rounded-full border border-border bg-background/85 text-foreground shadow-sm transition-transform group-hover:scale-105">
                        <Play className="ml-0.5 size-5 fill-current" />
                    </span>
                </span>
                <span className="absolute left-2 top-2 rounded bg-background/80 px-1.5 py-0.5 text-[var(--fs-caption)] font-medium text-foreground">
                    视频封面
                </span>
            </button>
        );
    }

    if (item.kind === "audio") {
        return (
            <div className="flex h-44 w-full flex-col items-center justify-center gap-3 bg-surface-secondary px-4">
                <Music className="size-7 text-muted-foreground" />
                <audio src={fileUrl} controls preload="none" className="w-full" />
            </div>
        );
    }

    return (
        <div className="flex h-44 w-full items-center justify-center bg-surface-secondary text-[var(--fs-caption)] text-muted-foreground">
            素材
        </div>
    );
}

export default function CreativeLibraryPage() {
    const [page, setPage] = useState(1);
    const [revision, setRevision] = useState(0);
    const [items, setItems] = useState<RemoteResource[]>([]);
    const [hasNext, setHasNext] = useState(false);
    const [error, setError] = useState("");
    const [message, setMessage] = useState("");
    const [uploading, setUploading] = useState(false);
    const [file, setFile] = useState<File | null>(null);
    const [playingVideo, setPlayingVideo] = useState<RemoteResource | null>(null);
    const key = useRef("");

    useEffect(() => {
        const controller = new AbortController();
        setError("");
        setItems([]);
        setHasNext(false);
        listCreativeLibrary(page, controller.signal)
            .then((data) => {
                setItems(data.resources ?? []);
                setHasNext(data.hasNext === true);
            })
            .catch(() => {
                if (!controller.signal.aborted) setError("素材读取失败，请稍后重试。");
            });
        return () => controller.abort();
    }, [page, revision]);

    async function upload(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const form = event.currentTarget;
        if (!file || uploading) return;
        const kind = file.type.startsWith("image/")
            ? "image"
            : file.type.startsWith("video/")
                ? "video"
                : file.type.startsWith("audio/")
                    ? "audio"
                    : null;
        if (!kind) {
            setError("请选择图片、视频或音频。");
            return;
        }
        if (!globalThis.crypto?.randomUUID) {
            setError("当前环境不支持安全上传。");
            return;
        }
        if (!key.current) key.current = crypto.randomUUID();
        setUploading(true);
        setError("");
        setMessage("");
        try {
            await uploadResourceFile(file, kind, { idempotencyKey: key.current });
            key.current = "";
            setFile(null);
            form.reset();
            setPage(1);
            setRevision((value) => value + 1);
            setMessage("素材已保存。");
        } catch {
            setError("上传结果暂未确认。请保留当前文件后重试，或先核对素材库。");
        } finally {
            setUploading(false);
        }
    }

    return (
        <WorkspacePage>
            <PageHeader
                title="素材库"
                description="列表仅加载轻量缩略图与视频封面，点击播放或下载原文件时才按需加载原始媒体。"
            />

            <form onSubmit={upload} className="mt-4 flex flex-wrap items-end gap-3 rounded-xl border border-border bg-surface p-4">
                <div className="min-w-0 flex-1">
                    <label htmlFor="creative-media-file" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                        上传素材（支持图片、视频或音频，最大 50 MB）
                    </label>
                    <input
                        id="creative-media-file"
                        type="file"
                        accept="image/png,image/jpeg,image/webp,video/mp4,video/webm,audio/mpeg,audio/wav,audio/mp4"
                        onChange={(e) => {
                            setFile(e.target.files?.[0] ?? null);
                            key.current = "";
                        }}
                        disabled={uploading}
                        className="block w-full text-[var(--fs-caption)] text-muted-foreground"
                    />
                </div>
                <Button type="primary" htmlType="submit" disabled={!file} loading={uploading} icon={<Upload className="size-4" />}>
                    {uploading ? "正在上传" : "上传素材"}
                </Button>
            </form>

            {error ? (
                <div className="mt-3">
                    <Callout tone="error">{error}</Callout>
                </div>
            ) : message ? (
                <div className="mt-3">
                    <Callout tone="success" onClose={() => setMessage("")}>
                        <span role="status" aria-live="polite">{message}</span>
                    </Callout>
                </div>
            ) : (
                <p role="status" aria-live="polite" className="sr-only" />
            )}

            {items.length > 0 ? (
                <ul className="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
                    {items.map((item) => {
                        const downloadUrl = resourceDownloadUrl(item.id);
                        const sizeLabel = formatFileSize(item.size);
                        const downloadLabel = item.kind === "image" ? "下载原图" : item.kind === "video" ? "下载原视频" : "下载原文件";
                        return (
                            <li key={item.id} className="flex flex-col overflow-hidden rounded-xl border border-border bg-surface">
                                <LibraryCardPreview item={item} onPlayVideo={setPlayingVideo} />
                                <div className="flex flex-1 flex-col justify-between gap-2.5 p-3">
                                    <div>
                                        <p className="text-[var(--fs-body)] font-medium text-foreground">
                                            {mediaName[item.kind] || "素材"}
                                            {sizeLabel ? <span className="ml-1.5 text-[var(--fs-caption)] font-normal tabular-nums text-muted-foreground">{sizeLabel}</span> : null}
                                        </p>
                                        <p className="mt-0.5 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                            {new Date(item.createdAt).toLocaleString("zh-CN")}
                                        </p>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-2">
                                        {item.kind === "video" ? (
                                            <button
                                                type="button"
                                                onClick={() => setPlayingVideo(item)}
                                                className="inline-flex items-center gap-1 rounded-lg border border-border bg-surface-secondary px-2.5 py-1 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                                            >
                                                <Play className="size-3.5" />
                                                播放视频
                                            </button>
                                        ) : null}
                                        <a
                                            href={downloadUrl}
                                            download
                                            className="inline-flex items-center gap-1 rounded-lg border border-border bg-surface-secondary px-2.5 py-1 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                                        >
                                            <Download className="size-3.5" />
                                            {downloadLabel}
                                        </a>
                                    </div>
                                </div>
                                <MediaDetails item={item} candidates={items} />
                            </li>
                        );
                    })}
                </ul>
            ) : !error ? (
                <div className="mt-6">
                    <EmptyState title="本页暂无素材" description="上传图片、视频或音频后，会以轻量缩略图形式展示在这里。" />
                </div>
            ) : null}

            <nav aria-label="素材分页" className="mt-5 flex items-center gap-3 text-[var(--fs-caption)] text-muted-foreground">
                <Button size="small" disabled={page <= 1} onClick={() => setPage((value) => value - 1)}>
                    上一页
                </Button>
                <span className="tabular-nums">第 {page} 页</span>
                <Button size="small" disabled={!hasNext} onClick={() => setPage((value) => value + 1)}>
                    下一页
                </Button>
            </nav>

            <AppModal
                open={Boolean(playingVideo)}
                title="视频播放"
                width={760}
                onCancel={() => setPlayingVideo(null)}
                footer={
                    playingVideo ? (
                        <div className="flex items-center justify-between gap-2">
                            <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                {new Date(playingVideo.createdAt).toLocaleString("zh-CN")}
                                {formatFileSize(playingVideo.size) ? ` · ${formatFileSize(playingVideo.size)}` : ""}
                            </span>
                            <div className="flex items-center gap-2">
                                <a
                                    href={resourceDownloadUrl(playingVideo.id)}
                                    download
                                    className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-surface-secondary px-3 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                                >
                                    <Download className="size-3.5" />
                                    下载原视频
                                </a>
                                <Button onClick={() => setPlayingVideo(null)}>关闭</Button>
                            </div>
                        </div>
                    ) : null
                }
            >
                {playingVideo ? (
                    <div className="overflow-hidden rounded-lg border border-border bg-background">
                        <video
                            key={playingVideo.id}
                            src={resourceFileUrl(playingVideo.id)}
                            poster={resourceThumbnailUrl(playingVideo.id)}
                            controls
                            autoPlay
                            playsInline
                            preload="auto"
                            className="max-h-[70dvh] w-full object-contain"
                        />
                    </div>
                ) : null}
            </AppModal>
        </WorkspacePage>
    );
}
