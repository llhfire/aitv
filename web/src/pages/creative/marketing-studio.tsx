import { Button } from "antd";
import { Sparkles } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { useLocation, useNavigate } from "react-router";

import { CreativeJobStatusPanel } from "@/components/creative/creative-job-status-panel";
import { CreativeMediaPicker } from "@/components/creative/creative-media-picker";
import { CreativeQuoteModal, useCreativeQuoteFlow } from "@/components/creative/creative-quote-modal";
import {
    MARKETING_DURATIONS,
    MARKETING_RATIOS,
    VIDEO_RESOLUTIONS,
} from "@/components/creative/creative-studio-constants";
import { CreativeStudioShell } from "@/components/creative/creative-studio-shell";
import { useCreativeStudioWorkspace } from "@/components/creative/use-creative-studio-workspace";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { clearStudioDraft, draftStringList, loadStudioDraft, saveStudioDraft } from "@/lib/creative-studio-draft";
import { cn } from "@/lib/utils";
import { errorMessageOf, type OneClickInputSummary } from "@/services/api/creative-oneclick";

type FirstFrameMode = "generate" | "existing";

type MarketingStudioDraft = {
    frameMode: FirstFrameMode;
    imagePrompt: string;
    videoPrompt: string;
    ratio: (typeof MARKETING_RATIOS)[number];
    resolution: string;
    duration: number;
    productRefs: string[];
    avatarRefs: string[];
    existingImages: string[];
};

const STUDIO_ID = "marketing-studio";
const DEFAULT_RATIO: (typeof MARKETING_RATIOS)[number] = "9:16";
const DEFAULT_RESOLUTION = "720p";
const DEFAULT_DURATION = 8;

const INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-2 text-[var(--fs-body)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none";

function isBlankMarketingDraft(draft: MarketingStudioDraft): boolean {
    return (
        draft.frameMode === "generate" &&
        draft.imagePrompt === "" &&
        draft.videoPrompt === "" &&
        draft.ratio === DEFAULT_RATIO &&
        draft.resolution === DEFAULT_RESOLUTION &&
        draft.duration === DEFAULT_DURATION &&
        draft.productRefs.length === 0 &&
        draft.avatarRefs.length === 0 &&
        draft.existingImages.length === 0
    );
}

export default function MarketingStudioPage() {
    const navigate = useNavigate();
    const location = useLocation();
    const workspace = useCreativeStudioWorkspace({ filterKind: "marketing-studio" });
    const quoteFlow = useCreativeQuoteFlow({
        owner: workspace.owner,
        onConfirmed: (job) => {
            navigate(`/studio/marketing/${encodeURIComponent(job.id)}`);
        },
        onNotice: workspace.setNotice,
    });

    const [frameMode, setFrameMode] = useState<FirstFrameMode>("generate");
    const [productRefs, setProductRefs] = useState<string[]>([]);
    const [avatarRefs, setAvatarRefs] = useState<string[]>([]);
    const [existingImages, setExistingImages] = useState<string[]>([]);
    const [imagePrompt, setImagePrompt] = useState("");
    const [videoPrompt, setVideoPrompt] = useState("");
    const [ratio, setRatio] = useState<(typeof MARKETING_RATIOS)[number]>(DEFAULT_RATIO);
    const [resolution, setResolution] = useState<string>(DEFAULT_RESOLUTION);
    const [duration, setDuration] = useState<number>(DEFAULT_DURATION);
    const [hydratedOwner, setHydratedOwner] = useState("");

    const owner = workspace.owner;

    useEffect(() => {
        if (!owner) return;
        const prefill = (location.state as { prefill?: OneClickInputSummary } | null)?.prefill;
        if (prefill && (prefill.videoPrompt?.trim() || prefill.promptOverride?.trim() || prefill.planIdea?.trim())) {
            setFrameMode("generate");
            setVideoPrompt(prefill.videoPrompt?.trim() || prefill.planIdea?.trim() || "");
            setImagePrompt(prefill.promptOverride?.trim() || "");
            setRatio(
                prefill.ratio && (MARKETING_RATIOS as readonly string[]).includes(prefill.ratio)
                    ? (prefill.ratio as (typeof MARKETING_RATIOS)[number])
                    : DEFAULT_RATIO,
            );
            setResolution(
                prefill.resolution && VIDEO_RESOLUTIONS.some((item) => item.value === prefill.resolution)
                    ? prefill.resolution
                    : DEFAULT_RESOLUTION,
            );
            setDuration(
                prefill.duration && (MARKETING_DURATIONS as readonly number[]).includes(prefill.duration)
                    ? prefill.duration
                    : DEFAULT_DURATION,
            );
            setProductRefs([]);
            setAvatarRefs([]);
            setExistingImages([]);
            setHydratedOwner(owner);
            workspace.setNotice("已填入复制任务中的文字参数，请重新选择素材后提交。");
            return;
        }
        const draft = loadStudioDraft<Partial<MarketingStudioDraft>>(owner, STUDIO_ID);
        if (draft) {
            setFrameMode(draft.frameMode === "existing" ? "existing" : "generate");
            setImagePrompt(typeof draft.imagePrompt === "string" ? draft.imagePrompt : "");
            setVideoPrompt(typeof draft.videoPrompt === "string" ? draft.videoPrompt : "");
            setRatio(
                typeof draft.ratio === "string" && (MARKETING_RATIOS as readonly string[]).includes(draft.ratio)
                    ? (draft.ratio as (typeof MARKETING_RATIOS)[number])
                    : DEFAULT_RATIO,
            );
            setResolution(
                typeof draft.resolution === "string" && VIDEO_RESOLUTIONS.some((item) => item.value === draft.resolution)
                    ? draft.resolution
                    : DEFAULT_RESOLUTION,
            );
            setDuration(
                typeof draft.duration === "number" && (MARKETING_DURATIONS as readonly number[]).includes(draft.duration)
                    ? draft.duration
                    : DEFAULT_DURATION,
            );
            setProductRefs(draftStringList(draft.productRefs));
            setAvatarRefs(draftStringList(draft.avatarRefs).slice(0, 1));
            setExistingImages(draftStringList(draft.existingImages).slice(0, 1));
        } else {
            setFrameMode("generate");
            setImagePrompt("");
            setVideoPrompt("");
            setRatio(DEFAULT_RATIO);
            setResolution(DEFAULT_RESOLUTION);
            setDuration(DEFAULT_DURATION);
            setProductRefs([]);
            setAvatarRefs([]);
            setExistingImages([]);
        }
        setHydratedOwner(owner);
    }, [owner]);

    useEffect(() => {
        if (!owner || hydratedOwner !== owner) return;
        const draft: MarketingStudioDraft = {
            frameMode,
            imagePrompt,
            videoPrompt,
            ratio,
            resolution,
            duration,
            productRefs,
            avatarRefs,
            existingImages,
        };
        const timer = window.setTimeout(() => {
            if (isBlankMarketingDraft(draft)) clearStudioDraft(owner, STUDIO_ID);
            else saveStudioDraft(owner, STUDIO_ID, draft);
        }, 400);
        return () => window.clearTimeout(timer);
    }, [owner, hydratedOwner, frameMode, imagePrompt, videoPrompt, ratio, resolution, duration, productRefs, avatarRefs, existingImages]);

    function handleClearDraft() {
        if (owner) clearStudioDraft(owner, STUDIO_ID);
        setFrameMode("generate");
        setImagePrompt("");
        setVideoPrompt("");
        setRatio(DEFAULT_RATIO);
        setResolution(DEFAULT_RESOLUTION);
        setDuration(DEFAULT_DURATION);
        setProductRefs([]);
        setAvatarRefs([]);
        setExistingImages([]);
        workspace.setNotice("已清空草稿并重置表单。");
    }

    const serviceReady = Boolean(workspace.available["marketing-studio"]);
    const busy = quoteFlow.busy || workspace.actionBusy;

    function handleSubmit(event: FormEvent) {
        event.preventDefault();
        if (!videoPrompt.trim()) {
            workspace.setNotice("请填写视频内容与口播对白。");
            return;
        }
        if (frameMode === "existing" && !existingImages[0]) {
            workspace.setNotice("请选择一张已有首帧图片，或切换为“自动生成首帧”。");
            return;
        }
        if (frameMode === "generate" && !imagePrompt.trim()) {
            workspace.setNotice("请填写首帧画面构图要求。");
            return;
        }
        const payload = {
            videoPrompt: videoPrompt.trim(),
            promptOverride: frameMode === "generate" ? imagePrompt.trim() : "",
            existingImage: frameMode === "existing" ? existingImages[0] : "",
            productRefs: frameMode === "generate" ? productRefs : [],
            avatarRef: frameMode === "generate" ? avatarRefs[0] || "" : "",
            plan: { ratio },
            resolution,
            duration,
        };
        void quoteFlow.requestQuote("marketing-studio", payload);
    }

    return (
        <>
            <CreativeStudioShell
                title="产品口播广告"
                description="上传产品和出镜人物素材，选择自动构图首帧或复用已有首帧，一键生成产品口播带货视频。"
                serviceReady={serviceReady}
                loading={workspace.loading}
                notice={workspace.notice}
                onDismissNotice={() => workspace.setNotice("")}
                headerActions={
                    <Button size="small" onClick={handleClearDraft} disabled={!owner}>
                        清空草稿
                    </Button>
                }
                listHref="/studio/marketing"
                left={
                    <form onSubmit={handleSubmit} className="space-y-5">
                        <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                            <div className="flex flex-wrap items-center justify-between gap-3">
                                <div className="flex items-center gap-2">
                                    <span className="flex size-6 items-center justify-center rounded-full bg-primary text-[var(--fs-caption)] font-semibold text-primary-foreground">
                                        1
                                    </span>
                                    <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">首帧与参考素材</h2>
                                </div>
                                <SegmentedControl<FirstFrameMode>
                                    value={frameMode}
                                    onChange={setFrameMode}
                                    size="sm"
                                    ariaLabel="首帧来源方式"
                                    options={[
                                        { value: "generate", label: "自动生成首帧" },
                                        { value: "existing", label: "使用已有首帧" },
                                    ]}
                                />
                            </div>

                            {frameMode === "generate" ? (
                                <div className="space-y-4">
                                    <CreativeMediaPicker
                                        label="产品图片（可选）"
                                        hint="最多选择 4 张产品图；若提供产品图或人物图，首帧将以图生图方式融合主体。"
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

                                    <CreativeMediaPicker
                                        label="出镜人物图（可选）"
                                        hint="选择 1 张主播或模特照片，与产品图共同生成一致的口播首帧。"
                                        mediaKind="image"
                                        maxSelect={1}
                                        selectedIds={avatarRefs}
                                        onChange={setAvatarRefs}
                                        resources={workspace.resources}
                                        page={workspace.resourcePage}
                                        hasNext={workspace.hasNextResources}
                                        onPageChange={(nextPage) =>
                                            void workspace.loadResources(nextPage).catch((e) => workspace.setNotice(errorMessageOf(e)))
                                        }
                                        onUploaded={() => workspace.loadResources(1)}
                                        disabled={busy}
                                    />

                                    <div>
                                        <label htmlFor="marketing-image-prompt" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                            首帧画面构图要求
                                        </label>
                                        <textarea
                                            id="marketing-image-prompt"
                                            rows={3}
                                            value={imagePrompt}
                                            onChange={(e) => setImagePrompt(e.target.value)}
                                            placeholder="例如：自然光居家客厅中景，年轻女性面带微笑手持精华瓶展示特写，画质干净通透，无文字水印。"
                                            className={INPUT_CLASS}
                                        />
                                    </div>
                                </div>
                            ) : (
                                <CreativeMediaPicker
                                    label="选择已有首帧图片"
                                    hint="直接使用素材库中已准备好的首帧图，跳过首帧生图阶段并节省对应积分。"
                                    mediaKind="image"
                                    maxSelect={1}
                                    selectedIds={existingImages}
                                    onChange={setExistingImages}
                                    resources={workspace.resources}
                                    page={workspace.resourcePage}
                                    hasNext={workspace.hasNextResources}
                                    onPageChange={(nextPage) =>
                                        void workspace.loadResources(nextPage).catch((e) => workspace.setNotice(errorMessageOf(e)))
                                    }
                                    onUploaded={() => workspace.loadResources(1)}
                                    disabled={busy}
                                />
                            )}
                        </section>

                        <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                            <div className="flex items-center gap-2">
                                <span className="flex size-6 items-center justify-center rounded-full bg-primary text-[var(--fs-caption)] font-semibold text-primary-foreground">
                                    2
                                </span>
                                <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">口播内容与视频参数</h2>
                            </div>

                            <div>
                                <label htmlFor="marketing-video-prompt" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                    视频动作与口播台词
                                </label>
                                <textarea
                                    id="marketing-video-prompt"
                                    rows={4}
                                    required
                                    value={videoPrompt}
                                    onChange={(e) => setVideoPrompt(e.target.value)}
                                    placeholder="描述镜头动作、情绪和口播文案。例如：主播对着镜头热情分享，举起产品展示质地，说：“换季皮肤泛红卡粉？试试这瓶修护精华……”"
                                    className={INPUT_CLASS}
                                />
                            </div>

                            <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
                                <div>
                                    <span className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">画幅比例</span>
                                    <div className="flex flex-wrap gap-1.5">
                                        {MARKETING_RATIOS.map((item) => (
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
                                    <label htmlFor="marketing-resolution" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                        输出清晰度
                                    </label>
                                    <select
                                        id="marketing-resolution"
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

                                <div>
                                    <span className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">成片时长</span>
                                    <div className="flex flex-wrap gap-1.5">
                                        {MARKETING_DURATIONS.map((sec) => (
                                            <button
                                                key={sec}
                                                type="button"
                                                aria-pressed={duration === sec}
                                                onClick={() => setDuration(sec)}
                                                className={cn(
                                                    "rounded-lg border px-2 py-1.5 text-[var(--fs-caption)] font-medium tabular-nums transition-colors",
                                                    duration === sec
                                                        ? "border-primary bg-primary/10 text-primary"
                                                        : "border-border bg-surface-secondary text-foreground hover:bg-surface-hover",
                                                )}
                                            >
                                                {sec}s
                                            </button>
                                        ))}
                                    </div>
                                </div>
                            </div>

                            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4">
                                <p className="text-[var(--fs-caption)] text-muted-foreground">
                                    将按 {frameMode === "generate" ? "首帧生成 + 视频生成" : "单步视频生成"} 计算预估报价，确认后才扣减积分。
                                </p>
                                <Button type="primary" htmlType="submit" loading={busy} disabled={!serviceReady} icon={<Sparkles className="size-4" />}>
                                    查看制作报价
                                </Button>
                            </div>
                        </section>
                    </form>
                }
                right={
                    <CreativeJobStatusPanel
                        title="口播成片与记录"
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
