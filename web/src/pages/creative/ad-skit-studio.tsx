import { Button } from "antd";
import { CheckCircle2, FileText, Sparkles, Video } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useLocation } from "react-router";

import { CreativeJobStatusPanel } from "@/components/creative/creative-job-status-panel";
import { CreativeMediaPicker } from "@/components/creative/creative-media-picker";
import { CreativeQuoteModal, useCreativeQuoteFlow } from "@/components/creative/creative-quote-modal";
import { formatStudioTime, SKIT_STYLE_PRESETS } from "@/components/creative/creative-studio-constants";
import { CreativeStudioShell } from "@/components/creative/creative-studio-shell";
import { useCreativeStudioWorkspace } from "@/components/creative/use-creative-studio-workspace";
import { Callout } from "@/components/ui/product/callout";
import { clearStudioDraft, draftStringList, loadStudioDraft, saveStudioDraft } from "@/lib/creative-studio-draft";
import { cn } from "@/lib/utils";
import {
    errorMessageOf,
    getOneClickJobDetail,
    normalizeSkitPlan,
    type OneClickInputSummary,
    type OneClickJobDetail,
    type SavedScriptOption,
    type SkitPlan,
} from "@/services/api/creative-oneclick";

type SkitStep = 1 | 2;

type AdSkitDraft = {
    step: SkitStep;
    topic: string;
    style: string;
    productRefs: string[];
    plan: SkitPlan | null;
};

const STUDIO_ID = "ad-skit";
const DEFAULT_STYLE: string = SKIT_STYLE_PRESETS[0].value;

const INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-2 text-[var(--fs-body)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none";

function normalizeDraftPlan(value: unknown): SkitPlan | null {
    if (!value || typeof value !== "object" || Array.isArray(value)) return null;
    const record = value as Record<string, unknown>;
    return {
        idea: typeof record.idea === "string" ? record.idea : "",
        productImagePrompt: typeof record.productImagePrompt === "string" ? record.productImagePrompt : "",
        videoPrompt: typeof record.videoPrompt === "string" ? record.videoPrompt : "",
        caption: typeof record.caption === "string" ? record.caption : "",
    };
}

function isBlankSkitDraft(draft: AdSkitDraft): boolean {
    return (
        draft.step === 1 &&
        draft.topic === "" &&
        draft.style === DEFAULT_STYLE &&
        draft.productRefs.length === 0 &&
        draft.plan === null
    );
}

export default function AdSkitStudioPage() {
    const location = useLocation();
    const [step, setStep] = useState<SkitStep>(1);
    const [topic, setTopic] = useState("");
    const [style, setStyle] = useState<string>(DEFAULT_STYLE);
    const [productRefs, setProductRefs] = useState<string[]>([]);
    const [savedScripts, setSavedScripts] = useState<SavedScriptOption<SkitPlan>[]>([]);
    const [selectedScriptJobId, setSelectedScriptJobId] = useState("");
    const [plan, setPlan] = useState<SkitPlan | null>(null);
    const [hydratedOwner, setHydratedOwner] = useState("");

    const handleJobCompleted = useCallback((completed: OneClickJobDetail) => {
        const parsed = normalizeSkitPlan(completed.result?.script);
        if (parsed) {
            setPlan(parsed);
            setSelectedScriptJobId(completed.job.id);
            setStep(2);
            setSavedScripts((prev) => {
                if (prev.some((item) => item.job.id === completed.job.id)) return prev;
                return [{ job: completed.job, title: parsed.idea, value: parsed }, ...prev];
            });
        }
    }, []);

    const workspace = useCreativeStudioWorkspace({
        filterKind: "ad-skit",
        onJobCompleted: handleJobCompleted,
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
        if (prefill && (prefill.text?.trim() || prefill.planIdea?.trim() || prefill.style?.trim())) {
            setStep(1);
            setTopic((prefill.text?.trim() || prefill.planIdea?.trim() || "").slice(240));
            setStyle(prefill.style?.trim() || DEFAULT_STYLE);
            setProductRefs([]);
            setPlan(null);
            setHydratedOwner(owner);
            workspace.setNotice("已填入复制任务中的文字参数，请重新选择素材后提交。");
            return;
        }
        const draft = loadStudioDraft<Partial<AdSkitDraft>>(owner, STUDIO_ID);
        if (draft) {
            setStep(draft.step === 2 ? 2 : 1);
            setTopic(typeof draft.topic === "string" ? draft.topic : "");
            setStyle(typeof draft.style === "string" ? draft.style : DEFAULT_STYLE);
            setProductRefs(draftStringList(draft.productRefs));
            setPlan(normalizeDraftPlan(draft.plan));
        } else {
            setStep(1);
            setTopic("");
            setStyle(DEFAULT_STYLE);
            setProductRefs([]);
            setPlan(null);
        }
        setHydratedOwner(owner);
    }, [owner]);

    useEffect(() => {
        if (!owner || hydratedOwner !== owner) return;
        const draft: AdSkitDraft = { step, topic, style, productRefs, plan };
        const timer = window.setTimeout(() => {
            if (isBlankSkitDraft(draft)) clearStudioDraft(owner, STUDIO_ID);
            else saveStudioDraft(owner, STUDIO_ID, draft);
        }, 400);
        return () => window.clearTimeout(timer);
    }, [owner, hydratedOwner, step, topic, style, productRefs, plan]);

    function handleClearDraft() {
        if (owner) clearStudioDraft(owner, STUDIO_ID);
        setStep(1);
        setTopic("");
        setStyle(DEFAULT_STYLE);
        setProductRefs([]);
        setPlan(null);
        setSelectedScriptJobId("");
        workspace.setNotice("已清空草稿并重置表单。");
    }

    useEffect(() => {
        const completedSkitJobs = workspace.jobs.filter((job) => job.status === "completed").slice(0, 15);
        if (completedSkitJobs.length === 0) {
            setSavedScripts([]);
            return;
        }
        const controller = new AbortController();
        void Promise.all(
            completedSkitJobs.map(async (job) => {
                try {
                    const detail = await getOneClickJobDetail(job.id, controller.signal);
                    const parsed = normalizeSkitPlan(detail.result?.script);
                    return parsed ? { job, title: parsed.idea, value: parsed } : null;
                } catch {
                    return null;
                }
            }),
        ).then((entries) => {
            if (controller.signal.aborted) return;
            const list = entries.filter((item): item is SavedScriptOption<SkitPlan> => item !== null);
            setSavedScripts(list);
        });
        return () => controller.abort();
    }, [workspace.jobs]);

    const serviceReady = Boolean(workspace.available["ad-skit"]);
    const busy = quoteFlow.busy || workspace.actionBusy;

    function handleGenerateScript() {
        if (!topic.trim()) {
            workspace.setNotice("请先填写产品名称、核心卖点或小剧场主题。");
            return;
        }
        void quoteFlow.requestQuote("ad-skit", {
            mode: "script",
            text: topic.trim(),
            style: style.trim(),
            productRefs,
        });
    }

    function handlePickSavedScript(jobId: string) {
        setSelectedScriptJobId(jobId);
        const found = savedScripts.find((item) => item.job.id === jobId);
        if (found) {
            setPlan({ ...found.value });
            setStep(2);
        }
    }

    function handleGenerateVideo() {
        if (!plan || !plan.videoPrompt.trim()) {
            workspace.setNotice("请先生成或填写完整的 15 秒视频分镜提示词。");
            return;
        }
        if (productRefs.length === 0 && !plan.productImagePrompt.trim()) {
            workspace.setNotice("未上传产品图时，需要填写“产品图画面提示词”以便自动生成产品图。");
            return;
        }
        void quoteFlow.requestQuote("ad-skit", {
            plan: {
                idea: plan.idea.trim(),
                productImagePrompt: plan.productImagePrompt.trim(),
                videoPrompt: plan.videoPrompt.trim(),
                caption: plan.caption?.trim() || "",
            },
            productRefs,
        });
    }

    const stepsBar = (
        <nav aria-label="小剧场创作步骤" className="grid grid-cols-1 gap-2 sm:grid-cols-2">
            {[
                { id: 1 as const, label: "步骤 1 · 产品卖点与幽默风格", icon: FileText, ready: true },
                { id: 2 as const, label: "步骤 2 · 确认微调脚本并生成 15 秒成片", icon: Video, ready: Boolean(plan) || savedScripts.length > 0 },
            ].map((item) => {
                const Icon = item.icon;
                const active = step === item.id;
                return (
                    <button
                        key={item.id}
                        type="button"
                        aria-current={active ? "step" : undefined}
                        onClick={() => setStep(item.id)}
                        className={cn(
                            "flex items-center justify-between gap-2 rounded-xl border px-4 py-3 text-left transition-colors",
                            active
                                ? "border-primary bg-primary/8 text-foreground"
                                : "border-border bg-surface text-muted-foreground hover:bg-surface-hover hover:text-foreground",
                        )}
                    >
                        <span className="inline-flex items-center gap-2 text-[var(--fs-body)] font-medium">
                            <Icon className="size-4 shrink-0" />
                            {item.label}
                        </span>
                        {item.id === 2 && plan ? <CheckCircle2 className="size-4 shrink-0 text-status-success" /> : null}
                    </button>
                );
            })}
        </nav>
    );

    return (
        <>
            <CreativeStudioShell
                title="搞笑带货小剧场"
                description="输入产品卖点与笑点风格，确认并微调反转脚本后，一键生成 15 秒强钩子带货广告。"
                serviceReady={serviceReady}
                loading={workspace.loading}
                notice={workspace.notice}
                onDismissNotice={() => workspace.setNotice("")}
                headerActions={
                    <Button size="small" onClick={handleClearDraft} disabled={!owner}>
                        清空草稿
                    </Button>
                }
                listHref="/studio/skit"
                stepsBar={stepsBar}
                left={
                    <div className="space-y-5">
                        {step === 1 ? (
                            <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">产品信息与风格定位</h2>
                                    {savedScripts.length > 0 ? (
                                        <button
                                            type="button"
                                            onClick={() => {
                                                if (!plan && savedScripts[0]) handlePickSavedScript(savedScripts[0].job.id);
                                                else setStep(2);
                                            }}
                                            className="text-[var(--fs-caption)] font-medium text-primary hover:underline"
                                        >
                                            直接使用已有脚本（{savedScripts.length}）→
                                        </button>
                                    ) : null}
                                </div>

                                <div>
                                    <label htmlFor="skit-topic" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                        产品介绍与核心卖点
                                    </label>
                                    <textarea
                                        id="skit-topic"
                                        rows={4}
                                        maxLength={16000}
                                        value={topic}
                                        onChange={(e) => setTopic(e.target.value)}
                                        placeholder="例如：便携除毛粘毛器，养猫家庭痛点，一滚即净、可水洗反复使用，希望前 3 秒有强烈反差笑点，最后自然种草。"
                                        className={INPUT_CLASS}
                                    />
                                </div>

                                <div className="space-y-2">
                                    <span className="block text-[var(--fs-caption)] font-medium text-foreground">喜剧风格预设</span>
                                    <div className="flex flex-wrap gap-2">
                                        {SKIT_STYLE_PRESETS.map((preset) => (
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
                                        aria-label="自定义风格"
                                        maxLength={200}
                                        value={style}
                                        onChange={(e) => setStyle(e.target.value)}
                                        placeholder="也可直接输入自定义幽默风格…"
                                        className={INPUT_CLASS}
                                    />
                                </div>

                                <CreativeMediaPicker
                                    label="产品实拍图（可选，最多 4 张）"
                                    hint="提供产品图后将直接以此出片；若不上传，步骤 2 会按脚本自动生成产品图再出片。"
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
                                        先由编导模型生成并润色小剧场脚本，完成后自动进入步骤 2 供你微调确认。
                                    </p>
                                    <Button
                                        type="primary"
                                        loading={busy}
                                        disabled={!serviceReady}
                                        icon={<Sparkles className="size-4" />}
                                        onClick={handleGenerateScript}
                                    >
                                        生成创意脚本并查看报价
                                    </Button>
                                </div>
                            </section>
                        ) : (
                            <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">脚本确认与微调</h2>
                                    <button
                                        type="button"
                                        onClick={() => setStep(1)}
                                        className="text-[var(--fs-caption)] font-medium text-muted-foreground hover:text-foreground"
                                    >
                                        ← 返回修改卖点或重新构思
                                    </button>
                                </div>

                                {savedScripts.length > 0 ? (
                                    <div>
                                        <label htmlFor="skit-saved-select" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                            载入已生成的小剧场脚本
                                        </label>
                                        <select
                                            id="skit-saved-select"
                                            value={selectedScriptJobId}
                                            onChange={(e) => handlePickSavedScript(e.target.value)}
                                            className={INPUT_CLASS}
                                        >
                                            <option value="">选择历史脚本载入编辑…</option>
                                            {savedScripts.map((item) => (
                                                <option key={item.job.id} value={item.job.id}>
                                                    {item.title.slice(0, 42)} · {formatStudioTime(item.job.createdAt)}
                                                </option>
                                            ))}
                                        </select>
                                    </div>
                                ) : null}

                                {!plan ? (
                                    <Callout tone="info" title="尚未载入脚本">
                                        请先在步骤 1 生成一条搞笑小剧场脚本，或从上方下拉框载入历史脚本；也可以点击下方直接新建空白脚本手写。
                                        <div className="mt-2">
                                            <Button
                                                size="small"
                                                onClick={() =>
                                                    setPlan({ idea: "", productImagePrompt: "", videoPrompt: "", caption: "" })
                                                }
                                            >
                                                手动填写脚本
                                            </Button>
                                        </div>
                                    </Callout>
                                ) : (
                                    <div className="space-y-4">
                                        <div>
                                            <label htmlFor="skit-idea" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                                创意核心（Idea）
                                            </label>
                                            <input
                                                id="skit-idea"
                                                value={plan.idea}
                                                onChange={(e) => setPlan({ ...plan, idea: e.target.value })}
                                                className={INPUT_CLASS}
                                            />
                                        </div>

                                        <div>
                                            <label htmlFor="skit-video-prompt" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                                15 秒视频分镜与台词提示词
                                            </label>
                                            <textarea
                                                id="skit-video-prompt"
                                                rows={6}
                                                value={plan.videoPrompt}
                                                onChange={(e) => setPlan({ ...plan, videoPrompt: e.target.value })}
                                                className={INPUT_CLASS}
                                            />
                                        </div>

                                        <div>
                                            <label htmlFor="skit-caption" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                                配套发布文案（可选）
                                            </label>
                                            <input
                                                id="skit-caption"
                                                value={plan.caption || ""}
                                                onChange={(e) => setPlan({ ...plan, caption: e.target.value })}
                                                className={INPUT_CLASS}
                                            />
                                        </div>

                                        <div>
                                            <label htmlFor="skit-product-prompt" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                                产品图画面提示词{productRefs.length > 0 ? "（已选产品实拍图，本项可留空）" : "（未选产品图时必填）"}
                                            </label>
                                            <textarea
                                                id="skit-product-prompt"
                                                rows={2}
                                                value={plan.productImagePrompt}
                                                onChange={(e) => setPlan({ ...plan, productImagePrompt: e.target.value })}
                                                className={INPUT_CLASS}
                                            />
                                        </div>

                                        <CreativeMediaPicker
                                            label="出片参考产品图（可选，最多 4 张）"
                                            hint={
                                                productRefs.length > 0
                                                    ? "已提供实拍图，将直接跳过产品图生成步骤，仅按 15 秒视频生成计费。"
                                                    : "未选择产品图，后台将先根据上方提示词生成产品图，再生成 15 秒视频。"
                                            }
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
                                                修改后的脚本内容将直接用于本次 15 秒广告成片生成。
                                            </p>
                                            <Button
                                                type="primary"
                                                loading={busy}
                                                disabled={!serviceReady}
                                                icon={<Video className="size-4" />}
                                                onClick={handleGenerateVideo}
                                            >
                                                确认脚本并查看成片报价
                                            </Button>
                                        </div>
                                    </div>
                                )}
                            </section>
                        )}
                    </div>
                }
                right={
                    <CreativeJobStatusPanel
                        title="小剧场产物与记录"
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
                            const parsed = normalizeSkitPlan(detail.result?.script);
                            if (!parsed) return null;
                            return (
                                <div className="space-y-2 rounded-lg border border-border bg-surface p-3">
                                    <div className="flex items-center justify-between gap-2">
                                        <span className="text-[var(--fs-caption)] font-semibold text-foreground">剧本产物：{parsed.idea}</span>
                                        <Button
                                            size="small"
                                            onClick={() => {
                                                setPlan({ ...parsed });
                                                setSelectedScriptJobId(detail.job.id);
                                                setStep(2);
                                            }}
                                        >
                                            载入编辑
                                        </Button>
                                    </div>
                                    <p className="line-clamp-4 whitespace-pre-wrap text-[var(--fs-caption)] text-muted-foreground">
                                        {parsed.videoPrompt}
                                    </p>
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
