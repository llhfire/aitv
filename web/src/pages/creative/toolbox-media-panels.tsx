import { Button } from "antd";
import { Copy, Download, Film, Scissors } from "lucide-react";
import { useState, type FormEvent } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";
import { cn } from "@/lib/utils";
import { errorMessageOf } from "@/services/api/creative-oneclick";
import {
    extractVideoKeyframes,
    reframeCreativeVideo,
    type CreativeKeyframeMode,
    type CreativeKeyframeResult,
    type CreativeReframeFit,
    type CreativeReframeRatio,
    type CreativeReframeResult,
} from "@/services/api/creative-tools";
import { resourceDownloadUrl, resourceFileUrl, resourceThumbnailUrl } from "@/services/api/resources";
import {
    formatBytes,
    formatDurationMs,
    isAbortError,
    PanelMediaPicker,
    TOOLBOX_FIELD_LABEL_CLASS,
    TOOLBOX_INPUT_CLASS,
    TOOLBOX_LINK_BUTTON_CLASS,
    useAbortableRequest,
    useToolboxCopy,
    type ToolboxPanelProps,
} from "./toolbox-panel-shared";

export { ScriptBreakdownAndASRPanel } from "./toolbox-script-panel";

const KEYFRAME_MODES: Array<{ value: CreativeKeyframeMode; label: string }> = [
    { value: "scene", label: "智能场景抽帧" },
    { value: "interval", label: "固定间隔抽帧" },
];

const REFRAME_RATIOS: CreativeReframeRatio[] = ["9:16", "16:9", "1:1", "3:4", "4:3"];

const REFRAME_FITS: Array<{ value: CreativeReframeFit; label: string; hint: string }> = [
    { value: "pad_blur", label: "模糊背景填充", hint: "保留完整画面，空白区域用模糊背景铺满" },
    { value: "crop", label: "居中裁切", hint: "裁去多余边缘铺满目标比例，主体居中" },
    { value: "pad_black", label: "黑边留白", hint: "保留完整画面，空白区域填充纯黑" },
];

function clampNumber(raw: string, min: number, max: number, fallback: number): number {
    const value = Number(raw);
    if (!Number.isFinite(value)) return fallback;
    return Math.min(max, Math.max(min, value));
}

export function KeyframeExtractPanel({
    resources,
    capabilities,
    onRefreshResources,
    resourcePage,
    hasNextResources,
    onResourcePageChange,
}: ToolboxPanelProps) {
    const copy = useToolboxCopy();
    const beginRequest = useAbortableRequest();
    const [selectedId, setSelectedId] = useState("");
    const [mode, setMode] = useState<CreativeKeyframeMode>("scene");
    const [maxFrames, setMaxFrames] = useState("8");
    const [threshold, setThreshold] = useState("0.3");
    const [intervalSeconds, setIntervalSeconds] = useState("2");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [result, setResult] = useState<CreativeKeyframeResult | null>(null);
    const ffmpegBlocked = capabilities?.ffmpeg === false;

    async function handleSubmit(event: FormEvent) {
        event.preventDefault();
        if (!selectedId || busy) return;
        setBusy(true);
        setError("");
        try {
            const response = await extractVideoKeyframes(
                {
                    resourceId: selectedId,
                    mode,
                    maxFrames: Math.round(clampNumber(maxFrames, 4, 16, 8)),
                    ...(mode === "scene"
                        ? { threshold: clampNumber(threshold, 0.05, 0.9, 0.3) }
                        : { intervalSeconds: clampNumber(intervalSeconds, 0.5, 60, 2) }),
                },
                beginRequest(),
            );
            setResult(response);
            void onRefreshResources();
        } catch (caught) {
            if (!isAbortError(caught)) setError(errorMessageOf(caught, "视频抽帧失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <form onSubmit={handleSubmit} className="space-y-5 rounded-xl border border-border bg-surface p-5">
            {ffmpegBlocked ? (
                <Callout tone="warning" title="当前环境未检测到 ffmpeg">
                    视频抽帧依赖本地 ffmpeg，请先完成环境安装后再试。
                </Callout>
            ) : null}

            <PanelMediaPicker
                label="选择源视频"
                hint="从素材库选择或上传一段视频，将按场景变化或固定间隔抽取关键帧。"
                mediaKind="video"
                selectedId={selectedId}
                onSelect={setSelectedId}
                resources={resources}
                resourcePage={resourcePage}
                hasNextResources={hasNextResources}
                onResourcePageChange={onResourcePageChange}
                onRefreshResources={onRefreshResources}
                disabled={busy}
            />

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
                <div>
                    <span className={TOOLBOX_FIELD_LABEL_CLASS}>抽帧方式</span>
                    <SegmentedControl<CreativeKeyframeMode>
                        value={mode}
                        onChange={setMode}
                        size="sm"
                        ariaLabel="抽帧方式"
                        options={KEYFRAME_MODES}
                    />
                </div>
                <div>
                    <label htmlFor="keyframe-max-frames" className={TOOLBOX_FIELD_LABEL_CLASS}>
                        最多抽取帧数（4–16）
                    </label>
                    <input
                        id="keyframe-max-frames"
                        type="number"
                        min={4}
                        max={16}
                        step={1}
                        value={maxFrames}
                        onChange={(event) => setMaxFrames(event.target.value)}
                        disabled={busy}
                        className={TOOLBOX_INPUT_CLASS}
                    />
                </div>
                {mode === "scene" ? (
                    <div>
                        <label htmlFor="keyframe-threshold" className={TOOLBOX_FIELD_LABEL_CLASS}>
                            场景变化阈值（0.05–0.9）
                        </label>
                        <input
                            id="keyframe-threshold"
                            type="number"
                            min={0.05}
                            max={0.9}
                            step={0.05}
                            value={threshold}
                            onChange={(event) => setThreshold(event.target.value)}
                            disabled={busy}
                            className={TOOLBOX_INPUT_CLASS}
                        />
                    </div>
                ) : (
                    <div>
                        <label htmlFor="keyframe-interval" className={TOOLBOX_FIELD_LABEL_CLASS}>
                            抽帧间隔（秒）
                        </label>
                        <input
                            id="keyframe-interval"
                            type="number"
                            min={0.5}
                            max={60}
                            step={0.5}
                            value={intervalSeconds}
                            onChange={(event) => setIntervalSeconds(event.target.value)}
                            disabled={busy}
                            className={TOOLBOX_INPUT_CLASS}
                        />
                    </div>
                )}
            </div>

            {error ? <Callout tone="error">{error}</Callout> : null}

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4">
                <p className="text-[var(--fs-caption)] text-muted-foreground">
                    抽取结果会保存到素材库，可继续用于分镜参考或二次创作。
                </p>
                <Button type="primary" htmlType="submit" loading={busy} disabled={ffmpegBlocked || !selectedId} icon={<Film className="size-4" />}>
                    开始抽帧
                </Button>
            </div>

            {result ? (
                <section className="space-y-3 border-t border-border pt-4" aria-live="polite">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <h3 className="text-[var(--fs-body)] font-semibold text-foreground">抽取结果</h3>
                        <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                            源视频 {result.source.width}×{result.source.height} · {formatDurationMs(result.source.durationMs)} · 共 {result.frames.length} 帧
                        </span>
                    </div>
                    {result.frames.length > 0 ? (
                        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
                            {result.frames.map((frame, index) => (
                                <figure key={`${frame.resourceId}-${index}`} className="overflow-hidden rounded-lg border border-border bg-surface-secondary">
                                    <img
                                        src={frame.resourceId ? resourceFileUrl(frame.resourceId) : frame.url}
                                        alt={`抽取帧 ${index + 1}`}
                                        loading="lazy"
                                        decoding="async"
                                        className="aspect-video w-full bg-background object-contain"
                                    />
                                    <figcaption className="space-y-2 p-2.5">
                                        <div className="flex items-center justify-between gap-2 text-[var(--fs-caption)]">
                                            <span className="font-medium text-foreground">帧 {index + 1}</span>
                                            <span className="tabular-nums text-muted-foreground">
                                                {frame.width}×{frame.height}
                                            </span>
                                        </div>
                                        <p className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">{formatBytes(frame.bytes)}</p>
                                        <div className="flex flex-wrap items-center gap-1.5">
                                            <a href={resourceDownloadUrl(frame.resourceId)} download className={TOOLBOX_LINK_BUTTON_CLASS}>
                                                <Download className="size-3.5" />
                                                下载
                                            </a>
                                            <Button size="small" icon={<Copy className="size-3.5" />} onClick={() => void copy(frame.resourceId, "已复制素材 ID")}>
                                                复制 ID
                                            </Button>
                                        </div>
                                    </figcaption>
                                </figure>
                            ))}
                        </div>
                    ) : (
                        <p className="text-[var(--fs-caption)] text-muted-foreground">
                            没有抽取到符合条件的画面，可尝试降低场景阈值或调小抽帧间隔。
                        </p>
                    )}
                </section>
            ) : null}
        </form>
    );
}

export function VideoReframePanel({
    resources,
    capabilities,
    onRefreshResources,
    resourcePage,
    hasNextResources,
    onResourcePageChange,
}: ToolboxPanelProps) {
    const copy = useToolboxCopy();
    const beginRequest = useAbortableRequest();
    const [selectedId, setSelectedId] = useState("");
    const [ratio, setRatio] = useState<CreativeReframeRatio>("9:16");
    const [fit, setFit] = useState<CreativeReframeFit>("pad_blur");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [result, setResult] = useState<CreativeReframeResult | null>(null);
    const ffmpegBlocked = capabilities?.ffmpeg === false;

    async function handleSubmit(event: FormEvent) {
        event.preventDefault();
        if (!selectedId || busy) return;
        setBusy(true);
        setError("");
        try {
            const response = await reframeCreativeVideo({ resourceId: selectedId, ratio, fit }, beginRequest());
            setResult(response);
            void onRefreshResources();
        } catch (caught) {
            if (!isAbortError(caught)) setError(errorMessageOf(caught, "视频改比例失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <form onSubmit={handleSubmit} className="space-y-5 rounded-xl border border-border bg-surface p-5">
            {ffmpegBlocked ? (
                <Callout tone="warning" title="当前环境未检测到 ffmpeg">
                    视频改比例依赖本地 ffmpeg，请先完成环境安装后再试。
                </Callout>
            ) : null}

            <PanelMediaPicker
                label="选择源视频"
                hint="支持横屏、竖屏与方形视频一键转换为目标比例，成片会保存到素材库。"
                mediaKind="video"
                selectedId={selectedId}
                onSelect={setSelectedId}
                resources={resources}
                resourcePage={resourcePage}
                hasNextResources={hasNextResources}
                onResourcePageChange={onResourcePageChange}
                onRefreshResources={onRefreshResources}
                disabled={busy}
            />

            <div>
                <span className={TOOLBOX_FIELD_LABEL_CLASS}>目标画幅比例</span>
                <div className="flex flex-wrap gap-1.5">
                    {REFRAME_RATIOS.map((item) => (
                        <button
                            key={item}
                            type="button"
                            aria-pressed={ratio === item}
                            disabled={busy}
                            onClick={() => setRatio(item)}
                            className={cn(
                                "rounded-lg border px-2.5 py-1.5 text-[var(--fs-caption)] font-medium tabular-nums transition-colors disabled:opacity-50",
                                ratio === item
                                    ? "border-primary bg-primary/10 text-primary"
                                    : "border-border bg-surface-secondary text-foreground hover:bg-surface-hover",
                            )}
                        >
                            {item}
                        </button>
                    ))}
                </div>
            </div>

            <div>
                <span className={TOOLBOX_FIELD_LABEL_CLASS}>画面填充方式</span>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
                    {REFRAME_FITS.map((item) => (
                        <button
                            key={item.value}
                            type="button"
                            aria-pressed={fit === item.value}
                            disabled={busy}
                            onClick={() => setFit(item.value)}
                            className={cn(
                                "rounded-lg border px-3 py-2.5 text-left transition-colors disabled:opacity-50",
                                fit === item.value
                                    ? "border-primary bg-primary/10"
                                    : "border-border bg-surface-secondary hover:bg-surface-hover",
                            )}
                        >
                            <span className="block text-[var(--fs-caption)] font-medium text-foreground">{item.label}</span>
                            <span className="mt-0.5 block text-[var(--fs-caption)] text-muted-foreground">{item.hint}</span>
                        </button>
                    ))}
                </div>
            </div>

            {error ? <Callout tone="error">{error}</Callout> : null}

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4">
                <p className="text-[var(--fs-caption)] text-muted-foreground">
                    适合把横屏素材改成 9:16 竖屏投放，或把竖屏素材适配为横屏画幅。
                </p>
                <Button type="primary" htmlType="submit" loading={busy} disabled={ffmpegBlocked || !selectedId} icon={<Scissors className="size-4" />}>
                    开始转换比例
                </Button>
            </div>

            {result ? (
                <section className="space-y-3 border-t border-border pt-4" aria-live="polite">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <h3 className="text-[var(--fs-body)] font-semibold text-foreground">转换结果</h3>
                        <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                            {result.width}×{result.height} · {formatDurationMs(result.durationMs)} · {formatBytes(result.bytes)}
                        </span>
                    </div>
                    <div className="overflow-hidden rounded-lg border border-border bg-background">
                        <video
                            key={result.resourceId}
                            src={result.url || resourceFileUrl(result.resourceId)}
                            poster={resourceThumbnailUrl(result.resourceId)}
                            controls
                            preload="metadata"
                            playsInline
                            className="max-h-[420px] w-full object-contain"
                        />
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                        <a href={resourceDownloadUrl(result.resourceId)} download className={TOOLBOX_LINK_BUTTON_CLASS}>
                            <Download className="size-3.5" />
                            下载新视频
                        </a>
                        <Button size="small" icon={<Copy className="size-3.5" />} onClick={() => void copy(result.resourceId, "已复制素材 ID")}>
                            复制资源 ID
                        </Button>
                    </div>
                </section>
            ) : null}
        </form>
    );
}
