import { Link as MediaLink } from "react-router";
import { Button } from "antd";
import { CheckCircle2, Clapperboard, FileText, Image as ImageIcon, Layers, Sparkles } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useLocation } from "react-router";

import { CreativeJobStatusPanel } from "@/components/creative/creative-job-status-panel";
import { CreativeMediaPicker } from "@/components/creative/creative-media-picker";
import { CreativeQuoteModal, useCreativeQuoteFlow } from "@/components/creative/creative-quote-modal";
import {
    DRAMA_RATIOS,
    DRAMA_STYLE_PRESETS,
    formatStudioTime,
    VIDEO_RESOLUTIONS,
} from "@/components/creative/creative-studio-constants";
import { CreativeStudioShell } from "@/components/creative/creative-studio-shell";
import { useCreativeStudioWorkspace } from "@/components/creative/use-creative-studio-workspace";
import { Callout } from "@/components/ui/product/callout";
import { clearStudioDraft, draftStringList, loadStudioDraft, saveStudioDraft } from "@/lib/creative-studio-draft";
import { cn } from "@/lib/utils";
import {
    errorMessageOf,
    getOneClickJobDetail,
    normalizeDramaScript,
    type DramaOperation,
    type DramaScript,
    type OneClickInputSummary,
    type OneClickJobDetail,
    type SavedScriptOption,
} from "@/services/api/creative-oneclick";
import { DramaAssetsStep, DramaShotsAndComposeStep, type DramaAssetState } from "./drama-production-board";
import { DramaScriptEditor } from "./drama-script-editor";

type DramaStep = 1 | 2 | 3 | 4;

type DramaStudioDraft = {
    step: DramaStep;
    topic: string;
    style: string;
    segmentsCount: string;
    ratio: (typeof DRAMA_RATIOS)[number];
    resolution: string;
    productRefs: string[];
    script: DramaScript | null;
    assets: DramaAssetState;
};

const STUDIO_ID = "drama-studio";
const DEFAULT_STYLE: string = DRAMA_STYLE_PRESETS[0].value;
const DEFAULT_RATIO: (typeof DRAMA_RATIOS)[number] = "9:16";
const DEFAULT_RESOLUTION = "720p";

const INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-2 text-[var(--fs-body)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none";

const EMPTY_ASSETS: DramaAssetState = { characters: {}, scene: "", shots: [] };

function isDramaStep(value: unknown): value is DramaStep {
    return value === 1 || value === 2 || value === 3 || value === 4;
}

function normalizeDraftAssets(value: unknown, shotCount: number): DramaAssetState {
    if (!value || typeof value !== "object") {
        return { characters: {}, scene: "", shots: Array.from({ length: shotCount }, () => "") };
    }
    const record = value as Record<string, unknown>;
    const characters: Record<string, string> = {};
    const rawCharacters = record.characters;
    if (rawCharacters && typeof rawCharacters === "object" && !Array.isArray(rawCharacters)) {
        for (const [key, entry] of Object.entries(rawCharacters as Record<string, unknown>)) {
            if (typeof entry === "string" && entry) characters[key] = entry;
        }
    }
    const scene = typeof record.scene === "string" ? record.scene : "";
    const rawShots = Array.isArray(record.shots) ? record.shots : [];
    const shots = Array.from({ length: Math.max(shotCount, rawShots.length) }, (_, index) => {
        const shot = rawShots[index];
        return typeof shot === "string" ? shot : "";
    });
    return { characters, scene, shots };
}

function isBlankDramaDraft(draft: DramaStudioDraft): boolean {
    return (
        draft.step === 1 &&
        draft.topic === "" &&
        draft.style === DEFAULT_STYLE &&
        draft.segmentsCount === "" &&
        draft.ratio === DEFAULT_RATIO &&
        draft.resolution === DEFAULT_RESOLUTION &&
        draft.productRefs.length === 0 &&
        draft.script === null &&
        draft.assets.scene === "" &&
        Object.keys(draft.assets.characters).length === 0 &&
        draft.assets.shots.every((shot) => shot === "")
    );
}

export default function DramaStudioPage() {
    const location = useLocation();
    const [step, setStep] = useState<DramaStep>(1);
    const [topic, setTopic] = useState("");
    const [style, setStyle] = useState<string>(DEFAULT_STYLE);
    const [segmentsCount, setSegmentsCount] = useState("");
    const [ratio, setRatio] = useState<(typeof DRAMA_RATIOS)[number]>(DEFAULT_RATIO);
    const [resolution, setResolution] = useState<string>(DEFAULT_RESOLUTION);
    const [productRefs, setProductRefs] = useState<string[]>([]);

    const [savedScripts, setSavedScripts] = useState<SavedScriptOption<DramaScript>[]>([]);
    const [selectedScriptJobId, setSelectedScriptJobId] = useState("");
    const [script, setScript] = useState<DramaScript | null>(null);
    const [assets, setAssets] = useState<DramaAssetState>(EMPTY_ASSETS);
    const [hydratedOwner, setHydratedOwner] = useState("");

    const mergeJobAssets = useCallback((detail: OneClickJobDetail) => {
        const result = detail.result;
        if (!result) return;
        const parsedScript = normalizeDramaScript(result.script);
        if (parsedScript) {
            setScript(parsedScript);
            setAssets({ characters: {}, scene: "", shots: Array(parsedScript.segments.length).fill("") });
            setSelectedScriptJobId(detail.job.id);
            setStep(2);
            setSavedScripts((prev) => {
                if (prev.some((item) => item.job.id === detail.job.id)) return prev;
                return [{ job: detail.job, title: parsedScript.title, value: parsedScript }, ...prev];
            });
            return;
        }
        if (result.characters || result.sceneResourceId || result.shotResourceIds) {
            setAssets((prev) => {
                const nextCharacters = { ...prev.characters, ...(result.characters || {}) };
                const nextScene = result.sceneResourceId || prev.scene;
                const incomingShots = Array.isArray(result.shotResourceIds) ? result.shotResourceIds : [];
                const totalLen = Math.max(prev.shots.length, incomingShots.length);
                const nextShots = Array.from({ length: totalLen }, (_, idx) => incomingShots[idx] || prev.shots[idx] || "");
                return { characters: nextCharacters, scene: nextScene, shots: nextShots };
            });
            if (result.videoResourceId || (result.shotResourceIds && result.shotResourceIds.some(Boolean))) {
                setStep(4);
            } else {
                setStep(3);
            }
        }
    }, []);

    const workspace = useCreativeStudioWorkspace({
        filterKind: "drama-studio",
        onJobCompleted: mergeJobAssets,
    });

    const quoteFlow = useCreativeQuoteFlow({
        owner: workspace.owner,
        onConfirmed: workspace.handleJobSubmitted,
        onNotice: workspace.setNotice,
    });

    const owner = workspace.owner;

    useEffect(() => {
        if (!owner) return;
        setSelectedScriptJobId("");
        const prefill = (location.state as { prefill?: OneClickInputSummary } | null)?.prefill;
        if (prefill && (prefill.text?.trim() || prefill.scriptTitle?.trim() || prefill.planIdea?.trim() || prefill.style?.trim())) {
            setStep(1);
            setTopic(prefill.text?.trim() || prefill.scriptTitle?.trim() || prefill.planIdea?.trim() || "");
            setStyle(prefill.style?.trim() || DEFAULT_STYLE);
            setSegmentsCount("");
            setRatio(
                prefill.ratio && (DRAMA_RATIOS as readonly string[]).includes(prefill.ratio)
                    ? (prefill.ratio as (typeof DRAMA_RATIOS)[number])
                    : DEFAULT_RATIO,
            );
            setResolution(
                prefill.resolution && VIDEO_RESOLUTIONS.some((item) => item.value === prefill.resolution)
                    ? prefill.resolution
                    : DEFAULT_RESOLUTION,
            );
            setProductRefs([]);
            setScript(null);
            setAssets(EMPTY_ASSETS);
            setHydratedOwner(owner);
            workspace.setNotice("已填入复制任务中的文字参数，请重新选择素材后提交。");
            return;
        }
        const draft = loadStudioDraft<Partial<DramaStudioDraft>>(owner, STUDIO_ID);
        if (draft) {
            const restoredScript = draft.script ? normalizeDramaScript(draft.script) : null;
            setStep(isDramaStep(draft.step) ? draft.step : 1);
            setTopic(typeof draft.topic === "string" ? draft.topic : "");
            setStyle(typeof draft.style === "string" ? draft.style : DEFAULT_STYLE);
            setSegmentsCount(typeof draft.segmentsCount === "string" ? draft.segmentsCount : "");
            setRatio(
                typeof draft.ratio === "string" && (DRAMA_RATIOS as readonly string[]).includes(draft.ratio)
                    ? (draft.ratio as (typeof DRAMA_RATIOS)[number])
                    : DEFAULT_RATIO,
            );
            setResolution(
                typeof draft.resolution === "string" && VIDEO_RESOLUTIONS.some((item) => item.value === draft.resolution)
                    ? draft.resolution
                    : DEFAULT_RESOLUTION,
            );
            setProductRefs(draftStringList(draft.productRefs));
            setScript(restoredScript);
            setAssets(normalizeDraftAssets(draft.assets, restoredScript?.segments.length ?? 0));
        } else {
            setStep(1);
            setTopic("");
            setStyle(DEFAULT_STYLE);
            setSegmentsCount("");
            setRatio(DEFAULT_RATIO);
            setResolution(DEFAULT_RESOLUTION);
            setProductRefs([]);
            setScript(null);
            setAssets(EMPTY_ASSETS);
        }
        setHydratedOwner(owner);
    }, [owner]);

    useEffect(() => {
        if (!owner || hydratedOwner !== owner) return;
        const draft: DramaStudioDraft = {
            step,
            topic,
            style,
            segmentsCount,
            ratio,
            resolution,
            productRefs,
            script,
            assets,
        };
        const timer = window.setTimeout(() => {
            if (isBlankDramaDraft(draft)) clearStudioDraft(owner, STUDIO_ID);
            else saveStudioDraft(owner, STUDIO_ID, draft);
        }, 400);
        return () => window.clearTimeout(timer);
    }, [owner, hydratedOwner, step, topic, style, segmentsCount, ratio, resolution, productRefs, script, assets]);

    function handleClearDraft() {
        if (owner) clearStudioDraft(owner, STUDIO_ID);
        setStep(1);
        setTopic("");
        setStyle(DEFAULT_STYLE);
        setSegmentsCount("");
        setRatio(DEFAULT_RATIO);
        setResolution(DEFAULT_RESOLUTION);
        setProductRefs([]);
        setScript(null);
        setAssets(EMPTY_ASSETS);
        setSelectedScriptJobId("");
        workspace.setNotice("已清空草稿并重置表单。");
    }

    useEffect(() => {
        const completedDramaJobs = workspace.jobs.filter((job) => job.status === "completed").slice(0, 20);
        if (completedDramaJobs.length === 0) {
            setSavedScripts([]);
            return;
        }
        const controller = new AbortController();
        void Promise.all(
            completedDramaJobs.map(async (job) => {
                try {
                    const detail = await getOneClickJobDetail(job.id, controller.signal);
                    const parsed = normalizeDramaScript(detail.result?.script);
                    return parsed ? { job, title: parsed.title, value: parsed } : null;
                } catch {
                    return null;
                }
            }),
        ).then((entries) => {
            if (controller.signal.aborted) return;
            setSavedScripts(entries.filter((item): item is SavedScriptOption<DramaScript> => item !== null));
        });
        return () => controller.abort();
    }, [workspace.jobs]);

    const serviceReady = Boolean(workspace.available["drama-studio"]);
    const busy = quoteFlow.busy || workspace.actionBusy;

    function handleGenerateScript() {
        if (!topic.trim()) {
            workspace.setNotice("请填写短剧故事创意、人物冲突或品牌植入需求。");
            return;
        }
        const parsedSegments = segmentsCount.trim() ? Number(segmentsCount) : 0;
        if (parsedSegments && (!Number.isInteger(parsedSegments) || parsedSegments < 2 || parsedSegments > 8)) {
            workspace.setNotice("分镜数量请留空（自动）或填写 2 至 8 之间的整数。");
            return;
        }
        const payload: Record<string, unknown> = {
            mode: "script",
            text: topic.trim(),
            style: style.trim(),
            productRefs,
        };
        if (parsedSegments > 0) payload.segments = parsedSegments;
        void quoteFlow.requestQuote("drama-studio", payload);
    }

    function handlePickSavedScript(jobId: string) {
        setSelectedScriptJobId(jobId);
        const found = savedScripts.find((item) => item.job.id === jobId);
        if (found) {
            const cloned: DramaScript = {
                ...found.value,
                characters: found.value.characters.map((c) => ({ ...c })),
                segments: found.value.segments.map((s) => ({ ...s, cast: [...s.cast] })),
            };
            setScript(cloned);
            setAssets({ characters: {}, scene: "", shots: Array(cloned.segments.length).fill("") });
            setStep(2);
        }
    }

    function runDramaOperation(operation: DramaOperation, target = "") {
        if (!script) {
            workspace.setNotice("请先生成或载入一份短剧剧本。");
            return;
        }
        const normalizedShots = script.segments.map((_, idx) => assets.shots[idx] || "");
        void quoteFlow.requestQuote("drama-studio", {
            script,
            existing: {
                characters: assets.characters,
                scene: assets.scene,
                shots: normalizedShots,
            },
            productRefs,
            operation,
            target,
            ratio,
            resolution,
        });
    }

    const stepItems: Array<{ id: DramaStep; label: string; icon: typeof FileText; done: boolean }> = [
        { id: 1, label: "1. 策划与剧本", icon: FileText, done: Boolean(script) },
        { id: 2, label: "2. 角色与分镜", icon: Clapperboard, done: Boolean(script) },
        {
            id: 3,
            label: "3. 定妆与场景",
            icon: ImageIcon,
            done: Boolean(script && assets.scene && script.characters.every((c) => Boolean(assets.characters[c.key]))),
        },
        {
            id: 4,
            label: "4. 分镜与拼接",
            icon: Layers,
            done: Boolean(script && script.segments.length > 0 && script.segments.every((_, idx) => Boolean(assets.shots[idx]))),
        },
    ];

    const stepsBar = (
        <nav aria-label="短剧创作步骤" className="grid grid-cols-2 gap-2 lg:grid-cols-4">
            {stepItems.map((item) => {
                const Icon = item.icon;
                const active = step === item.id;
                return (
                    <button
                        key={item.id}
                        type="button"
                        aria-current={active ? "step" : undefined}
                        onClick={() => setStep(item.id)}
                        className={cn(
                            "flex items-center justify-between gap-2 rounded-xl border px-3.5 py-2.5 text-left transition-colors",
                            active
                                ? "border-primary bg-primary/8 text-foreground"
                                : "border-border bg-surface text-muted-foreground hover:bg-surface-hover hover:text-foreground",
                        )}
                    >
                        <span className="inline-flex min-w-0 items-center gap-2 text-[var(--fs-body)] font-medium">
                            <Icon className="size-4 shrink-0" />
                            <span className="truncate">{item.label}</span>
                        </span>
                        {item.done ? <CheckCircle2 className="size-4 shrink-0 text-status-success" /> : null}
                    </button>
                );
            })}
        </nav>
    );

    return (
        <>
            <CreativeStudioShell
                title="短剧创作"
                description="分步可控的微型短剧导演台：先编剧审稿，再可视化调整角色与分镜、把关定妆与单镜，最后一键拼接成片。"
                serviceReady={serviceReady}
                loading={workspace.loading}
                notice={workspace.notice}
                onDismissNotice={() => workspace.setNotice("")}
                headerActions={
                    <Button size="small" onClick={handleClearDraft} disabled={!owner}>
                        清空草稿
                    </Button>
                }
                listHref="/studio/drama"
                stepsBar={stepsBar}
                left={
                    <div className="space-y-5">
                        <MediaLink className="text-primary underline" to="/studio/tools?media=generate-highlights-microdrama">从剧集制作预告与解说</MediaLink>
                        {step === 1 ? (
                            <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">短剧策划与剧本生成</h2>
                                    {savedScripts.length > 0 ? (
                                        <button
                                            type="button"
                                            onClick={() => {
                                                if (!script && savedScripts[0]) handlePickSavedScript(savedScripts[0].job.id);
                                                else setStep(2);
                                            }}
                                            className="text-[var(--fs-caption)] font-medium text-primary hover:underline"
                                        >
                                            载入已有短剧剧本（{savedScripts.length}）→
                                        </button>
                                    ) : null}
                                </div>

                                <div>
                                    <label htmlFor="drama-topic" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                        故事主题、人物冲突或植入产品卖点
                                    </label>
                                    <textarea
                                        id="drama-topic"
                                        rows={4}
                                        maxLength={16000}
                                        value={topic}
                                        onChange={(e) => setTopic(e.target.value)}
                                        placeholder="例如：职场新人被总监当众刁难，在客户演示现场掏出便携投影仪逆风翻盘，节奏紧凑有反转，共 4 个镜头。"
                                        className={INPUT_CLASS}
                                    />
                                </div>

                                <div className="space-y-2">
                                    <span className="block text-[var(--fs-caption)] font-medium text-foreground">短剧题材风格</span>
                                    <div className="flex flex-wrap gap-2">
                                        {DRAMA_STYLE_PRESETS.map((preset) => (
                                            <button
                                                key={preset.value}
                                                type="button"
                                                aria-pressed={style === preset.value}
                                                onClick={() => setStyle(preset.value)}
                                                className={cn(
                                                    "rounded-lg border px-3 py-1.5 text-[var(--fs-caption)] font-medium transition-colors",
                                                    style === preset.value
                                                        ? "border-primary bg-primary/10 text-primary"
                                                        : "border-border bg-surface-secondary text-foreground hover:bg-surface-hover",
                                                )}
                                            >
                                                {preset.label}
                                            </button>
                                        ))}
                                    </div>
                                    <input
                                        aria-label="自定义短剧风格"
                                        maxLength={200}
                                        value={style}
                                        onChange={(e) => setStyle(e.target.value)}
                                        placeholder="也可输入自定义叙事与画面风格…"
                                        className={INPUT_CLASS}
                                    />
                                </div>

                                <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
                                    <div>
                                        <label htmlFor="drama-segments" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                            分镜数量（留空自动）
                                        </label>
                                        <input
                                            id="drama-segments"
                                            type="number"
                                            min={2}
                                            max={8}
                                            placeholder="2–8 镜"
                                            value={segmentsCount}
                                            onChange={(e) => setSegmentsCount(e.target.value)}
                                            className={cn(INPUT_CLASS, "tabular-nums")}
                                        />
                                    </div>

                                    <div>
                                        <span className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">短剧画幅</span>
                                        <div className="flex flex-wrap gap-1.5">
                                            {DRAMA_RATIOS.map((item) => (
                                                <button
                                                    key={item}
                                                    type="button"
                                                    aria-pressed={ratio === item}
                                                    onClick={() => setRatio(item)}
                                                    className={cn(
                                                        "rounded-lg border px-2.5 py-1.5 text-[var(--fs-caption)] font-medium tabular-nums transition-colors",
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
                                        <label htmlFor="drama-resolution" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                            视频清晰度
                                        </label>
                                        <select
                                            id="drama-resolution"
                                            value={resolution}
                                            onChange={(e) => setResolution(e.target.value)}
                                            className={INPUT_CLASS}
                                        >
                                            {VIDEO_RESOLUTIONS.map((item) => (
                                                <option key={item.value} value={item.value}>
                                                    {item.label}
                                                </option>
                                            ))}
                                        </select>
                                    </div>
                                </div>

                                <CreativeMediaPicker
                                    label="植入产品图（可选，最多 4 张）"
                                    hint="若剧本包含产品植入镜头，后台将在对应分镜自动带入这些产品参考图。"
                                    mediaKind="image"
                                    maxSelect={4}
                                    selectedIds={productRefs}
                                    onChange={setProductRefs}
                                    resources={workspace.resources}
                                    page={workspace.resourcePage}
                                    hasNext={workspace.hasNextResources}
                                    onPageChange={(nextPage) =>
                                        void workspace.loadResources(nextPage).catch((e) => workspace.setNotice(errorMessageOf(e)))
                                    }
                                    onUploaded={() => workspace.loadResources(1)}
                                    disabled={busy}
                                />

                                <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4">
                                    <p className="text-[var(--fs-caption)] text-muted-foreground">
                                        后台将依次完成“编写初稿 → 审稿把关 → 修订定稿”，完成后自动载入步骤 2 供你逐镜编辑。
                                    </p>
                                    <Button
                                        type="primary"
                                        loading={busy}
                                        disabled={!serviceReady}
                                        icon={<Sparkles className="size-4" />}
                                        onClick={handleGenerateScript}
                                    >
                                        生成短剧剧本并查看报价
                                    </Button>
                                </div>
                            </section>
                        ) : null}

                        {step === 2 ? (
                            <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                                <div className="flex flex-wrap items-center justify-between gap-3">
                                    <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">剧本与分镜编排</h2>
                                    <div className="flex flex-wrap items-center gap-2">
                                        <Button size="small" onClick={() => setStep(1)}>
                                            返回策划
                                        </Button>
                                        {script ? (
                                            <>
                                                <Button size="small" type="primary" onClick={() => setStep(3)}>
                                                    下一步：定妆与场景
                                                </Button>
                                                <Button
                                                    size="small"
                                                    disabled={!serviceReady || busy}
                                                    onClick={() => runDramaOperation("all")}
                                                >
                                                    直接一键全自动出片
                                                </Button>
                                            </>
                                        ) : null}
                                    </div>
                                </div>

                                {savedScripts.length > 0 ? (
                                    <div>
                                        <label htmlFor="drama-saved-script" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                            切换已生成的短剧剧本
                                        </label>
                                        <select
                                            id="drama-saved-script"
                                            value={selectedScriptJobId}
                                            onChange={(e) => handlePickSavedScript(e.target.value)}
                                            className={INPUT_CLASS}
                                        >
                                            <option value="">选择一份短剧剧本载入编辑…</option>
                                            {savedScripts.map((item) => (
                                                <option key={item.job.id} value={item.job.id}>
                                                    《{item.title}》（{item.value.segments.length} 镜）· {formatStudioTime(item.job.createdAt)}
                                                </option>
                                            ))}
                                        </select>
                                    </div>
                                ) : null}

                                {script ? (
                                    <DramaScriptEditor script={script} onChange={setScript} disabled={busy} />
                                ) : (
                                    <Callout tone="info" title="尚未载入短剧剧本">
                                        请先在步骤 1 生成剧本，或从上方下拉框载入历史已完成的剧本。
                                    </Callout>
                                )}
                            </section>
                        ) : null}

                        {step === 3 ? (
                            script ? (
                                <DramaAssetsStep
                                    script={script}
                                    assets={assets}
                                    serviceReady={serviceReady}
                                    busy={busy}
                                    onRunOperation={runDramaOperation}
                                    onClearCharacter={(key) =>
                                        setAssets((prev) => {
                                            const next = { ...prev.characters };
                                            delete next[key];
                                            return { ...prev, characters: next };
                                        })
                                    }
                                    onClearScene={() => setAssets((prev) => ({ ...prev, scene: "" }))}
                                    onNextStep={() => setStep(4)}
                                />
                            ) : (
                                <Callout tone="info" title="请先准备短剧剧本">
                                    完成步骤 1 并在步骤 2 确认剧本后，即可在这里逐个把关角色定妆与主场景底图。
                                </Callout>
                            )
                        ) : null}

                        {step === 4 ? (
                            script ? (
                                <DramaShotsAndComposeStep
                                    script={script}
                                    assets={assets}
                                    serviceReady={serviceReady}
                                    busy={busy}
                                    onRunOperation={runDramaOperation}
                                    onBackToAssets={() => setStep(3)}
                                />
                            ) : (
                                <Callout tone="info" title="请先准备短剧剧本">
                                    完成剧本和定妆后，即可在这里逐镜生成分镜视频并拼接完整短剧。
                                </Callout>
                            )
                        ) : null}
                    </div>
                }
                right={
                    <CreativeJobStatusPanel
                        title="短剧产物与记录"
                        jobs={workspace.jobs}
                        selectedJobId={workspace.selectedJobId}
                        detail={workspace.detail}
                        history={workspace.history}
                        showHidden={workspace.showHidden}
                        busy={busy}
                        onSelectJob={(jobId) => void workspace.loadDetail(jobId).catch((e) => workspace.setNotice(errorMessageOf(e)))}
                        onRefresh={() => void workspace.loadJobs().catch((e) => workspace.setNotice(errorMessageOf(e)))}
                        onToggleHidden={() => void workspace.toggleHidden()}
                        onRecover={(jobId) => void workspace.runJobAction(jobId, "recover")}
                        onHide={(jobId) => void workspace.runJobAction(jobId, "hide")}
                        onRestore={(jobId) => void workspace.runJobAction(jobId, "restore")}
                        onResume={(jobId) => void workspace.runJobAction(jobId, "resume")}
                        renderExtraResult={(detail) => {
                            const parsed = normalizeDramaScript(detail.result?.script);
                            const hasAssets = Boolean(
                                detail.result?.sceneResourceId ||
                                    (detail.result?.characters && Object.keys(detail.result.characters).length > 0) ||
                                    (detail.result?.shotResourceIds && detail.result.shotResourceIds.some(Boolean)),
                            );
                            if (!parsed && !hasAssets) return null;
                            return (
                                <div className="space-y-2 rounded-lg border border-border bg-surface p-3">
                                    {parsed ? (
                                        <div className="flex flex-wrap items-center justify-between gap-2">
                                            <span className="text-[var(--fs-caption)] font-semibold text-foreground">
                                                剧本：《{parsed.title}》（{parsed.characters.length} 角色 · {parsed.segments.length} 镜）
                                            </span>
                                            <Button
                                                size="small"
                                                onClick={() => {
                                                    setScript(parsed);
                                                    setAssets({ characters: {}, scene: "", shots: Array(parsed.segments.length).fill("") });
                                                    setSelectedScriptJobId(detail.job.id);
                                                    setStep(2);
                                                }}
                                            >
                                                载入导演台
                                            </Button>
                                        </div>
                                    ) : null}
                                    {hasAssets ? (
                                        <div className="flex flex-wrap items-center justify-between gap-2">
                                            <span className="text-[var(--fs-caption)] text-muted-foreground">
                                                包含已生成的定妆/场景或分镜产物
                                            </span>
                                            <Button size="small" onClick={() => mergeJobAssets(detail)}>
                                                同步到当前短剧资产
                                            </Button>
                                        </div>
                                    ) : null}
                                </div>
                            );
                        }}
                    />
                }
            />

            <CreativeQuoteModal
                quote={quoteFlow.quote}
                notice={quoteFlow.quoteNotice}
                busy={quoteFlow.busy}
                onCancel={quoteFlow.close}
                onConfirm={() => void quoteFlow.confirm()}
            />
        </>
    );
}
