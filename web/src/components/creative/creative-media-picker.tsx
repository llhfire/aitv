import { Check, ChevronDown, ChevronUp, Film, Image as ImageIcon, Music, Plus, Upload, X } from "lucide-react";
import { useRef, useState, type DragEvent } from "react";

import { cn } from "@/lib/utils";
import { resourceThumbnailUrl, uploadResourceFile, type RemoteResource } from "@/services/api/resources";

export type CreativeMediaResource = Pick<RemoteResource, "id" | "kind" | "status" | "createdAt"> & {
    name?: string;
    fileName?: string;
};

type CreativeMediaKind = "image" | "video" | "audio";

type CreativeMediaPickerProps = {
    label: string;
    hint?: string;
    mediaKind: CreativeMediaKind;
    maxSelect: number;
    selectedIds: string[];
    onChange: (nextIds: string[]) => void;
    resources: CreativeMediaResource[];
    page: number;
    hasNext: boolean;
    onPageChange: (page: number) => void;
    onUploaded: (resource: RemoteResource) => Promise<void> | void;
    disabled?: boolean;
    emptyText?: string;
};

const MEDIA_KIND_LABEL: Record<CreativeMediaKind, string> = { image: "图片", video: "视频", audio: "音频" };
const MEDIA_ACCEPT: Record<CreativeMediaKind, string> = {
    image: "image/png,image/jpeg,image/webp",
    video: "video/mp4,video/webm",
    audio: "audio/mpeg,audio/wav,audio/mp4,audio/webm",
};
const MEDIA_UPLOAD_ERROR: Record<CreativeMediaKind, string> = {
    image: "请上传 PNG、JPG 或 WebP 图片。",
    video: "请上传 MP4 或 WebM 视频。",
    audio: "请上传 MP3、WAV、M4A 或 WebM 音频。",
};

function mediaTitle(item: CreativeMediaResource): string {
    const kind = item.kind === "video" || item.kind === "audio" ? item.kind : "image";
    return item.name || item.fileName || `${MEDIA_KIND_LABEL[kind]} · ${item.id.slice(0, 8)}`;
}

export function CreativeMediaPicker({
    label,
    hint,
    mediaKind,
    maxSelect,
    selectedIds,
    onChange,
    resources,
    page,
    hasNext,
    onPageChange,
    onUploaded,
    disabled = false,
    emptyText,
}: CreativeMediaPickerProps) {
    const [open, setOpen] = useState(false);
    const [uploading, setUploading] = useState(false);
    const [dragOver, setDragOver] = useState(false);
    const [uploadError, setUploadError] = useState("");
    const fileInputRef = useRef<HTMLInputElement>(null);

    const readyItems = resources.filter((item) => item.kind === mediaKind && item.status === "ready");
    const byId = new Map(readyItems.map((item) => [item.id, item]));
    const isSingle = maxSelect === 1;
    const kindLabel = MEDIA_KIND_LABEL[mediaKind];
    const accept = MEDIA_ACCEPT[mediaKind];

    function toggle(id: string) {
        if (disabled) return;
        if (selectedIds.includes(id)) {
            onChange(selectedIds.filter((item) => item !== id));
            return;
        }
        if (isSingle) {
            onChange([id]);
            return;
        }
        if (selectedIds.length >= maxSelect) return;
        onChange([...selectedIds, id]);
    }

    async function handleFiles(fileList: FileList | null) {
        if (!fileList?.length || uploading || disabled) return;
        const file = fileList[0];
        if (!file) return;
        const expectedPrefix = `${mediaKind}/`;
        if (!file.type.startsWith(expectedPrefix)) {
            setUploadError(MEDIA_UPLOAD_ERROR[mediaKind]);
            return;
        }
        setUploadError("");
        setUploading(true);
        try {
            const saved = await uploadResourceFile(file, mediaKind);
            await onUploaded(saved);
            if (isSingle) {
                onChange([saved.id]);
            } else if (!selectedIds.includes(saved.id) && selectedIds.length < maxSelect) {
                onChange([...selectedIds, saved.id]);
            }
        } catch (error) {
            setUploadError(error instanceof Error ? error.message : "上传失败，请稍后重试。");
        } finally {
            setUploading(false);
        }
    }

    function onDrop(event: DragEvent<HTMLDivElement>) {
        event.preventDefault();
        setDragOver(false);
        void handleFiles(event.dataTransfer.files);
    }

    return (
        <div className="rounded-xl border border-border bg-surface p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="min-w-0">
                    <div className="flex items-center gap-2">
                        <span className="text-[var(--fs-body)] font-medium text-foreground">{label}</span>
                        <span className="rounded-full bg-surface-secondary px-2 py-0.5 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                            {selectedIds.length} / {maxSelect}
                        </span>
                    </div>
                    {hint ? <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">{hint}</p> : null}
                </div>
                <div className="flex items-center gap-2">
                    <input
                        ref={fileInputRef}
                        type="file"
                        accept={accept}
                        className="sr-only"
                        disabled={disabled || uploading}
                        onChange={(event) => {
                            void handleFiles(event.target.files);
                            event.target.value = "";
                        }}
                    />
                    <button
                        type="button"
                        disabled={disabled || uploading}
                        onClick={() => fileInputRef.current?.click()}
                        className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-surface-secondary px-2.5 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover disabled:opacity-50"
                    >
                        <Upload className="size-3.5" />
                        {uploading ? "上传中…" : `上传${kindLabel}`}
                    </button>
                    <button
                        type="button"
                        aria-expanded={open}
                        onClick={() => setOpen((value) => !value)}
                        className="inline-flex items-center gap-1 rounded-lg border border-border bg-surface-secondary px-2.5 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                    >
                        {open ? "收起素材库" : "从素材库选择"}
                        {open ? <ChevronUp className="size-3.5" /> : <ChevronDown className="size-3.5" />}
                    </button>
                </div>
            </div>

            {uploadError ? <p role="status" className="mt-2 text-[var(--fs-caption)] text-status-error">{uploadError}</p> : null}

            <div
                onDragOver={(event) => {
                    event.preventDefault();
                    if (!disabled && !uploading) setDragOver(true);
                }}
                onDragLeave={() => setDragOver(false)}
                onDrop={onDrop}
                className={cn(
                    "mt-3 rounded-lg border border-dashed p-2.5 transition-colors",
                    dragOver ? "border-primary bg-primary/5" : "border-border bg-surface-secondary/40",
                )}
            >
                {selectedIds.length > 0 ? (
                    <div className="flex flex-wrap gap-2.5">
                        {selectedIds.map((id, index) => {
                            const item = byId.get(id);
                            const src = resourceThumbnailUrl(id);
                            return (
                                <div key={id} className="group relative flex w-24 flex-col overflow-hidden rounded-lg border border-border bg-surface">
                                    <div className="relative flex h-20 w-full items-center justify-center overflow-hidden bg-surface-secondary">
                                        {mediaKind === "audio" ? (
                                            <Music className="size-6 text-muted-foreground" aria-hidden />
                                        ) : (
                                            <img
                                                src={src}
                                                alt={item ? mediaTitle(item) : `已选素材 ${index + 1}`}
                                                loading="lazy"
                                                decoding="async"
                                                className="h-full w-full object-cover"
                                            />
                                        )}
                                        <span className="absolute left-1 top-1 rounded bg-background/80 px-1.5 py-0.5 text-[var(--fs-caption)] tabular-nums text-foreground">
                                            #{index + 1}
                                        </span>
                                        <button
                                            type="button"
                                            disabled={disabled}
                                            aria-label={`移除已选素材 ${index + 1}`}
                                            onClick={() => toggle(id)}
                                            className="absolute right-1 top-1 flex size-5 items-center justify-center rounded-full bg-background/85 text-foreground transition-colors hover:bg-destructive hover:text-primary-foreground"
                                        >
                                            <X className="size-3" />
                                        </button>
                                    </div>
                                    <span className="truncate px-1.5 py-1 text-[var(--fs-caption)] text-muted-foreground" title={item ? mediaTitle(item) : id}>
                                        {item ? mediaTitle(item) : `素材 ${id.slice(0, 6)}`}
                                    </span>
                                </div>
                            );
                        })}
                        {selectedIds.length < maxSelect ? (
                            <button
                                type="button"
                                disabled={disabled}
                                onClick={() => setOpen(true)}
                                className="flex h-26 w-24 flex-col items-center justify-center gap-1 rounded-lg border border-dashed border-border text-[var(--fs-caption)] text-muted-foreground transition-colors hover:border-primary hover:text-foreground"
                            >
                                <Plus className="size-4" />
                                <span>继续添加</span>
                            </button>
                        ) : null}
                    </div>
                ) : (
                    <div className="flex flex-wrap items-center justify-between gap-2 px-1 py-1.5 text-[var(--fs-caption)] text-muted-foreground">
                        <span className="inline-flex items-center gap-1.5">
                            {mediaKind === "image" ? <ImageIcon className="size-3.5" /> : mediaKind === "video" ? <Film className="size-3.5" /> : <Music className="size-3.5" />}
                            {emptyText || `拖拽${kindLabel}到此处上传，或点击右上角从素材库点选`}
                        </span>
                    </div>
                )}
            </div>

            {open ? (
                <div className="mt-3 border-t border-border pt-3">
                    {readyItems.length > 0 ? (
                        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4">
                            {readyItems.map((item) => {
                                const selected = selectedIds.includes(item.id);
                                const blocked = !selected && !isSingle && selectedIds.length >= maxSelect;
                                const src = resourceThumbnailUrl(item.id);
                                return (
                                    <button
                                        key={item.id}
                                        type="button"
                                        disabled={disabled || blocked}
                                        aria-pressed={selected}
                                        data-state={selected ? "selected" : "idle"}
                                        onClick={() => toggle(item.id)}
                                        className={cn(
                                            "group relative flex flex-col overflow-hidden rounded-lg border text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-45",
                                            selected ? "border-primary ring-1 ring-primary" : "border-border hover:border-foreground/30",
                                        )}
                                    >
                                        <div className="relative flex h-24 w-full items-center justify-center overflow-hidden bg-surface-secondary">
                                            {mediaKind === "audio" ? (
                                                <Music className="size-7 text-muted-foreground" aria-hidden />
                                            ) : (
                                                <img
                                                    src={src}
                                                    alt={mediaTitle(item)}
                                                    loading="lazy"
                                                    decoding="async"
                                                    className="h-full w-full object-cover"
                                                />
                                            )}
                                            {mediaKind === "video" ? (
                                                <span className="absolute bottom-1 left-1 inline-flex items-center gap-1 rounded bg-background/80 px-1.5 py-0.5 text-[var(--fs-caption)] text-foreground">
                                                    <Film className="size-3" />
                                                    视频
                                                </span>
                                            ) : mediaKind === "audio" ? (
                                                <span className="absolute bottom-1 left-1 inline-flex items-center gap-1 rounded bg-background/80 px-1.5 py-0.5 text-[var(--fs-caption)] text-foreground">
                                                    <Music className="size-3" />
                                                    音频
                                                </span>
                                            ) : null}
                                            {selected ? (
                                                <span className="absolute right-1.5 top-1.5 flex size-5 items-center justify-center rounded-full bg-primary text-primary-foreground">
                                                    <Check className="size-3" />
                                                </span>
                                            ) : null}
                                        </div>
                                        <span className="truncate bg-surface px-2 py-1.5 text-[var(--fs-caption)] text-foreground" title={mediaTitle(item)}>
                                            {mediaTitle(item)}
                                        </span>
                                    </button>
                                );
                            })}
                        </div>
                    ) : (
                        <p className="py-4 text-center text-[var(--fs-caption)] text-muted-foreground">
                            当前页暂无可用{kindLabel}素材，可翻页或直接上传。
                        </p>
                    )}

                    <div className="mt-3 flex items-center justify-between gap-2 text-[var(--fs-caption)] text-muted-foreground">
                        <span className="tabular-nums">素材库第 {page} 页（切换分页会保留已选素材）</span>
                        <div className="flex items-center gap-2">
                            <button
                                type="button"
                                disabled={page <= 1}
                                onClick={() => onPageChange(page - 1)}
                                className="rounded-md border border-border bg-surface-secondary px-2.5 py-1 text-foreground transition-colors hover:bg-surface-hover disabled:opacity-40"
                            >
                                上一页
                            </button>
                            <button
                                type="button"
                                disabled={!hasNext}
                                onClick={() => onPageChange(page + 1)}
                                className="rounded-md border border-border bg-surface-secondary px-2.5 py-1 text-foreground transition-colors hover:bg-surface-hover disabled:opacity-40"
                            >
                                下一页
                            </button>
                        </div>
                    </div>
                </div>
            ) : null}
        </div>
    );
}
