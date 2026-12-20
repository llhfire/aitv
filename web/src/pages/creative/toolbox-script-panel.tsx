import { Button } from "antd";
import { ArrowRight, Copy, Download, FileText, Sparkles } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";
import { errorMessageOf } from "@/services/api/creative-oneclick";
import {
    breakdownCreativeScript,
    transcribeCreativeMedia,
    type CreativeScriptBreakdownResult,
    type CreativeTranscribeResult,
} from "@/services/api/creative-tools";
import { resourceFileUrl } from "@/services/api/resources";
import { formatCreativeASRModelLabel, formatScriptBreakdownText } from "./toolbox-script-format";
import {
    downloadTextFile,
    isAbortError,
    PanelMediaPicker,
    TOOLBOX_FIELD_LABEL_CLASS,
    TOOLBOX_INPUT_CLASS,
    TOOLBOX_LINK_BUTTON_CLASS,
    useAbortableRequest,
    useToolboxCopy,
    type ToolboxPanelProps,
} from "./toolbox-panel-shared";

type SourceKind = "video" | "audio";
type BusyAction = "" | "transcribe" | "breakdown";

const SOURCE_KINDS: Array<{ value: SourceKind; label: string }> = [
    { value: "video", label: "视频" },
    { value: "audio", label: "音频" },
];

const LANGUAGE_OPTIONS = [
    { value: "", label: "自动识别" },
    { value: "zh", label: "中文" },
    { value: "en", label: "英文" },
    { value: "ja", label: "日语" },
    { value: "ko", label: "韩语" },
];

const BREAKDOWN_STYLES = [
    { value: "", label: "自动判断" },
    { value: "口播带货", label: "口播带货" },
    { value: "短剧反转", label: "短剧反转" },
    { value: "剧情种草", label: "剧情种草" },
    { value: "知识科普", label: "知识科普" },
];

export function ScriptBreakdownAndASRPanel({
    resources,
    capabilities,
    onRefreshResources,
    resourcePage,
    hasNextResources,
    onResourcePageChange,
}: ToolboxPanelProps) {
    const copy = useToolboxCopy();
    const beginRequest = useAbortableRequest();
    const [sourceKind, setSourceKind] = useState<SourceKind>("video");
    const [selectedId, setSelectedId] = useState("");
    const [language, setLanguage] = useState("");
    const [style, setStyle] = useState("");
    const [busyAction, setBusyAction] = useState<BusyAction>("");
    const [error, setError] = useState("");
    const [transcribeResult, setTranscribeResult] = useState<CreativeTranscribeResult | null>(null);
    const [breakdownResult, setBreakdownResult] = useState<CreativeScriptBreakdownResult | null>(null);
    const asrBlocked = capabilities?.asrConfigured === false;
    const asrModelLabel = formatCreativeASRModelLabel(capabilities?.asrModel);
    const visionBlocked = capabilities?.scriptBreakdownConfigured === false;
    const framesByResourceId = new Map((breakdownResult?.frames ?? []).map((frame) => [frame.resourceId, frame]));

    async function handleTranscribe() {
        if (!selectedId || busyAction || asrBlocked) return;
        setBusyAction("transcribe");
        setError("");
        try {
            const response = await transcribeCreativeMedia(
                { resourceId: selectedId, ...(language ? { language } : {}) },
                beginRequest(),
            );
            setTranscribeResult(response);
        } catch (caught) {
            if (!isAbortError(caught)) setError(errorMessageOf(caught, "提取文案与字幕失败，请稍后重试。"));
        } finally {
            setBusyAction("");
        }
    }

    async function handleBreakdown() {
        if (!selectedId || busyAction || visionBlocked) return;
        setBusyAction("breakdown");
        setError("");
        try {
            const response = await breakdownCreativeScript(
                { resourceId: selectedId, ...(style ? { style } : {}) },
                beginRequest(),
            );
            setBreakdownResult(response);
            void onRefreshResources();
        } catch (caught) {
            if (!isAbortError(caught)) setError(errorMessageOf(caught, "AI 剧本拆解失败，请稍后重试。"));
        } finally {
            setBusyAction("");
        }
    }

    return (
        <div className="space-y-5 rounded-xl border border-border bg-surface p-5">
            {asrBlocked ? (
                <Callout tone="warning" title="尚未配置语音转写模型">
                    「提取文案与 SRT 字幕」暂不可用，请前往
                    <a href="/admin/models" className="mx-1 font-medium text-primary underline underline-offset-2">
                        模型配置
                    </a>
                    配置并验证「语音转写」模型；仍可使用 AI 爆款剧本拆解。
                </Callout>
            ) : null}
            {visionBlocked ? (
                <Callout tone="warning" title="当前环境未配置视觉理解模型">
                    「AI 爆款剧本拆解」暂不可用，仍可提取文案与 SRT 字幕。
                </Callout>
            ) : null}
            {!visionBlocked && capabilities?.visionConfigured === false ? (
                <Callout tone="info" title="剧本拆解将尝试使用通用文本模型">
                    尚未配置并验证视觉阶段；通用文本模型需要支持图片输入，才能完成画面分析。
                </Callout>
            ) : null}

            <div className="space-y-3">
                <div>
                    <span className={TOOLBOX_FIELD_LABEL_CLASS}>素材类型</span>
                    <SegmentedControl<SourceKind>
                        value={sourceKind}
                        onChange={(next) => {
                            setSourceKind(next);
                            setSelectedId("");
                        }}
                        size="sm"
                        ariaLabel="素材类型"
                        options={SOURCE_KINDS}
                    />
                </div>
                <PanelMediaPicker
                    label={sourceKind === "video" ? "选择视频素材" : "选择音频素材"}
                    hint="选择一段视频或音频，可提取口播文案与字幕，或用 AI 拆解镜头与剧本结构。"
                    mediaKind={sourceKind}
                    selectedId={selectedId}
                    onSelect={setSelectedId}
                    resources={resources}
                    resourcePage={resourcePage}
                    hasNextResources={hasNextResources}
                    onResourcePageChange={onResourcePageChange}
                    onRefreshResources={onRefreshResources}
                    disabled={busyAction !== ""}
                />
            </div>

            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <div>
                    <label htmlFor="toolbox-asr-language" className={TOOLBOX_FIELD_LABEL_CLASS}>
                        识别语言
                    </label>
                    <select
                        id="toolbox-asr-language"
                        value={language}
                        onChange={(event) => setLanguage(event.target.value)}
                        disabled={busyAction !== ""}
                        className={TOOLBOX_INPUT_CLASS}
                    >
                        {LANGUAGE_OPTIONS.map((option) => (
                            <option key={option.value} value={option.value}>
                                {option.label}
                            </option>
                        ))}
                    </select>
                    {!asrBlocked && asrModelLabel ? (
                        <p className="mt-1.5 text-[var(--fs-caption)] text-muted-foreground">{asrModelLabel}</p>
                    ) : null}
                </div>
                <div>
                    <label htmlFor="toolbox-breakdown-style" className={TOOLBOX_FIELD_LABEL_CLASS}>
                        拆解风格
                    </label>
                    <select
                        id="toolbox-breakdown-style"
                        value={style}
                        onChange={(event) => setStyle(event.target.value)}
                        disabled={busyAction !== ""}
                        className={TOOLBOX_INPUT_CLASS}
                    >
                        {BREAKDOWN_STYLES.map((option) => (
                            <option key={option.value} value={option.value}>
                                {option.label}
                            </option>
                        ))}
                    </select>
                </div>
            </div>

            {error ? <Callout tone="error">{error}</Callout> : null}

            <div className="flex flex-wrap items-center gap-2 border-t border-border pt-4">
                <Button
                    type="primary"
                    loading={busyAction === "transcribe"}
                    disabled={!selectedId || asrBlocked || busyAction !== ""}
                    icon={<FileText className="size-4" />}
                    title={asrBlocked ? "尚未配置语音转写模型，请在「模型配置」中配置并验证" : undefined}
                    onClick={() => void handleTranscribe()}
                >
                    提取文案与 SRT 字幕
                </Button>
                <Button
                    loading={busyAction === "breakdown"}
                    disabled={!selectedId || visionBlocked || busyAction !== ""}
                    icon={<Sparkles className="size-4" />}
                    title={visionBlocked ? "当前环境未配置视觉理解模型" : undefined}
                    onClick={() => void handleBreakdown()}
                >
                    AI 爆款剧本拆解
                </Button>
                <Link to={"/studio/tools?media=adapt" + (selectedId ? "&source=" + encodeURIComponent(selectedId) : "")} className={TOOLBOX_LINK_BUTTON_CLASS}>
                    套用到我的商品
                </Link>
                <span className="text-[var(--fs-caption)] text-muted-foreground">
                    {asrBlocked && visionBlocked
                        ? "当前环境暂不支持字幕提取与 AI 拆解。"
                        : asrBlocked
                          ? "未配置语音转写模型，暂不可提取文案与字幕。"
                          : visionBlocked
                            ? "未配置视觉模型，暂不可 AI 拆解剧本。"
                            : "可先提取文案与字幕，再结合关键帧生成结构化分镜剧本。"}
                </span>
            </div>

            {transcribeResult ? (
                <section className="space-y-3 border-t border-border pt-4" aria-live="polite">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <h3 className="text-[var(--fs-body)] font-semibold text-foreground">提取文案与字幕</h3>
                        <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                            语言：{transcribeResult.language || "自动识别"}
                            {typeof transcribeResult.durationSeconds === "number"
                                ? ` · 时长：${transcribeResult.durationSeconds.toFixed(1)} 秒`
                                : ""}
                            {` · ${transcribeResult.segments.length} 段字幕`}
                        </span>
                    </div>
                    <p className="whitespace-pre-wrap rounded-lg border border-border bg-surface-secondary p-3.5 text-[var(--fs-body)] leading-relaxed text-foreground">
                        {transcribeResult.text || "未识别到语音内容。"}
                    </p>
                    <div className="flex flex-wrap items-center gap-2">
                        <Button
                            size="small"
                            icon={<Download className="size-3.5" />}
                            disabled={!transcribeResult.srt}
                            onClick={() => downloadTextFile("transcript.srt", transcribeResult.srt, "application/x-subrip;charset=utf-8")}
                        >
                            下载 .srt 字幕
                        </Button>
                        <Button
                            size="small"
                            icon={<Copy className="size-3.5" />}
                            disabled={!transcribeResult.text}
                            onClick={() => void copy(transcribeResult.text, "文案已复制")}
                        >
                            复制文案
                        </Button>
                        <Button
                            size="small"
                            icon={<Copy className="size-3.5" />}
                            disabled={!transcribeResult.srt}
                            onClick={() => void copy(transcribeResult.srt, "SRT 字幕已复制")}
                        >
                            复制 SRT
                        </Button>
                    </div>
                    {transcribeResult.srt ? (
                        <details className="rounded-lg border border-border bg-surface-secondary p-3">
                            <summary className="cursor-pointer text-[var(--fs-caption)] font-medium text-foreground">查看 SRT 字幕内容</summary>
                            <pre className="mt-2 whitespace-pre-wrap font-mono text-[var(--fs-caption)] leading-5 text-foreground">{transcribeResult.srt}</pre>
                        </details>
                    ) : null}
                </section>
            ) : null}

            {breakdownResult ? (
                <section className="space-y-4 border-t border-border pt-4" aria-live="polite">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                        <div className="min-w-0">
                            <h3 className="text-[var(--fs-body-lg)] font-semibold text-foreground">{breakdownResult.title || "AI 剧本拆解"}</h3>
                            {breakdownResult.summary ? (
                                <p className="mt-1 text-[var(--fs-body)] leading-relaxed text-muted-foreground">{breakdownResult.summary}</p>
                            ) : null}
                        </div>
                        <div className="flex flex-wrap items-center gap-2">
                            <Button
                                size="small"
                                icon={<Copy className="size-3.5" />}
                                onClick={() => void copy(formatScriptBreakdownText(breakdownResult), "结构化文案已复制")}
                            >
                                复制结构化文案
                            </Button>
                            <Link to="/studio/drama" className={TOOLBOX_LINK_BUTTON_CLASS}>
                                去短剧创作
                                <ArrowRight className="size-3.5" />
                            </Link>
                        </div>
                    </div>

                    {breakdownResult.hook ? (
                        <div className="rounded-lg border border-primary/30 bg-primary/5 p-3.5">
                            <p className="text-[var(--fs-caption)] font-medium text-primary">开场钩子</p>
                            <p className="mt-1 text-[var(--fs-body)] leading-relaxed text-foreground">{breakdownResult.hook}</p>
                        </div>
                    ) : null}

                    {breakdownResult.characters.length > 0 ? (
                        <div className="space-y-2">
                            <h4 className="text-[var(--fs-body)] font-semibold text-foreground">角色卡</h4>
                            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                                {breakdownResult.characters.map((character, index) => (
                                    <div key={`${character.name}-${index}`} className="rounded-lg border border-border bg-surface-secondary p-3">
                                        <p className="text-[var(--fs-caption)] font-medium text-foreground">{character.name || `角色 ${index + 1}`}</p>
                                        {character.description ? (
                                            <p className="mt-1 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">{character.description}</p>
                                        ) : null}
                                    </div>
                                ))}
                            </div>
                        </div>
                    ) : null}

                    {breakdownResult.scenes.length > 0 ? (
                        <div className="space-y-2">
                            <h4 className="text-[var(--fs-body)] font-semibold text-foreground">分镜列表</h4>
                            <ol className="space-y-2">
                                {breakdownResult.scenes.map((scene, index) => {
                                    const frame = scene.frameResourceId ? framesByResourceId.get(scene.frameResourceId) : undefined;
                                    const frameUrl = frame
                                        ? frame.url || resourceFileUrl(frame.resourceId)
                                        : scene.frameResourceId
                                          ? resourceFileUrl(scene.frameResourceId)
                                          : "";
                                    return (
                                        <li key={`${scene.index}-${index}`} className="flex flex-col gap-3 rounded-lg border border-border bg-surface-secondary p-3 sm:flex-row">
                                            {frameUrl ? (
                                                <img
                                                    src={frameUrl}
                                                    alt={`分镜 ${index + 1} 参考帧`}
                                                    loading="lazy"
                                                    decoding="async"
                                                    className="h-24 w-full shrink-0 rounded-md bg-background object-contain sm:w-40"
                                                />
                                            ) : null}
                                            <div className="min-w-0 flex-1 space-y-1">
                                                <div className="flex flex-wrap items-center gap-2 text-[var(--fs-caption)]">
                                                    <span className="font-medium text-foreground">分镜 {index + 1}</span>
                                                    {scene.timeRange ? <span className="tabular-nums text-muted-foreground">{scene.timeRange}</span> : null}
                                                    {scene.camera ? (
                                                        <span className="rounded bg-surface px-1.5 py-0.5 text-muted-foreground">运镜：{scene.camera}</span>
                                                    ) : null}
                                                </div>
                                                <p className="text-[var(--fs-body)] leading-relaxed text-foreground">{scene.visual}</p>
                                                {scene.dialogue ? (
                                                    <p className="text-[var(--fs-caption)] leading-relaxed text-muted-foreground">台词：{scene.dialogue}</p>
                                                ) : null}
                                            </div>
                                        </li>
                                    );
                                })}
                            </ol>
                        </div>
                    ) : null}

                    {breakdownResult.frames.length > 0 ? (
                        <details className="rounded-lg border border-border bg-surface-secondary p-3">
                            <summary className="cursor-pointer text-[var(--fs-caption)] font-medium text-foreground">
                                关键帧参考（{breakdownResult.frames.length}）
                            </summary>
                            <div className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
                                {breakdownResult.frames.map((frame, index) => (
                                    <img
                                        key={`${frame.resourceId}-${index}`}
                                        src={frame.url || resourceFileUrl(frame.resourceId)}
                                        alt={`关键帧 ${index + 1}`}
                                        loading="lazy"
                                        decoding="async"
                                        className="aspect-video w-full rounded-md bg-background object-contain"
                                    />
                                ))}
                            </div>
                        </details>
                    ) : null}

                    {breakdownResult.transcript ? (
                        <details className="rounded-lg border border-border bg-surface-secondary p-3">
                            <summary className="cursor-pointer text-[var(--fs-caption)] font-medium text-foreground">查看完整原文</summary>
                            <p className="mt-2 whitespace-pre-wrap text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                {breakdownResult.transcript}
                            </p>
                        </details>
                    ) : null}
                </section>
            ) : null}
        </div>
    );
}
