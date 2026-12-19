import { Button } from "antd";
import { Clapperboard, Film, Sparkles } from "lucide-react";
import { useEffect, useState, type FormEvent } from "react";
import { useLocation, useNavigate } from "react-router";

import { CreativeJobStatusPanel } from "@/components/creative/creative-job-status-panel";
import { CreativeMediaPicker } from "@/components/creative/creative-media-picker";
import { CreativeQuoteModal, useCreativeQuoteFlow } from "@/components/creative/creative-quote-modal";
import { REFERENCE_RATIOS } from "@/components/creative/creative-studio-constants";
import { CreativeStudioShell } from "@/components/creative/creative-studio-shell";
import { useCreativeStudioWorkspace } from "@/components/creative/use-creative-studio-workspace";
import { Callout } from "@/components/ui/product/callout";
import { clearStudioDraft, draftStringList, loadStudioDraft, saveStudioDraft } from "@/lib/creative-studio-draft";
import { cn } from "@/lib/utils";
import { errorMessageOf, type OneClickInputSummary } from "@/services/api/creative-oneclick";

type ReferenceMode = "reference" | "edit";

type AdReferenceDraft = {
    mode: ReferenceMode;
    referenceVideos: string[];
    editVideo: string[];
    avatarRefs: string[];
    productRefs: string[];
    editImageRefs: string[];
    editAudioRefs: string[];
    productNote: string;
    extraNote: string;
    ratio: string;
    duration: number;
    autoDuration: boolean;
};

const STUDIO_ID = "ad-reference";
const DEFAULT_RATIO = "9:16";
const DEFAULT_DURATION = 8;

const INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-2 text-[var(--fs-body)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none";

function isBlankReferenceDraft(draft: AdReferenceDraft): boolean {
    return (
        draft.mode === "reference" &&
        draft.referenceVideos.length === 0 &&
        draft.editVideo.length === 0 &&
        draft.avatarRefs.length === 0 &&
        draft.productRefs.length === 0 &&
        draft.editImageRefs.length === 0 &&
        draft.editAudioRefs.length === 0 &&
        draft.productNote === "" &&
        draft.extraNote === "" &&
        draft.ratio === DEFAULT_RATIO &&
        draft.duration === DEFAULT_DURATION &&
        draft.autoDuration === false
    );
}

export default function AdReferenceStudioPage() {
    const navigate = useNavigate();
    const location = useLocation();
    const workspace = useCreativeStudioWorkspace({ filterKind: "ad-reference" });
    const quoteFlow = useCreativeQuoteFlow({
        owner: workspace.owner,
        onConfirmed: (job) => {
            navigate(`/studio/reference/${encodeURIComponent(job.id)}`);
        },
        onNotice: workspace.setNotice,
    });

    // 默认优先推荐使用已验通的「参考视频生成新片」模式
    const [mode, setMode] = useState<ReferenceMode>("reference");
    const [referenceVideos, setReferenceVideos] = useState<string[]>([]);
    const [editVideo, setEditVideo] = useState<string[]>([]);
    const [avatarRefs, setAvatarRefs] = useState<string[]>([]);
    const [productRefs, setProductRefs] = useState<string[]>([]);
    const [editImageRefs, setEditImageRefs] = useState<string[]>([]);
    const [editAudioRefs, setEditAudioRefs] = useState<string[]>([]);
    const [productNote, setProductNote] = useState("");
    const [extraNote, setExtraNote] = useState("");
    const [ratio, setRatio] = useState<string>(DEFAULT_RATIO);
    const [duration, setDuration] = useState<number>(DEFAULT_DURATION);
    const [autoDuration, setAutoDuration] = useState(false);
    const [hydratedOwner, setHydratedOwner] = useState("");

    const owner = workspace.owner;

    useEffect(() => {
        if (!owner) return;
        const prefill = (location.state as { prefill?: OneClickInputSummary } | null)?.prefill;
        if (prefill && (prefill.productNote?.trim() || prefill.extraNote?.trim() || prefill.mode)) {
            setMode(prefill.mode === "edit" ? "edit" : "reference");
            setReferenceVideos([]);
            setEditVideo([]);
            setAvatarRefs([]);
            setProductRefs([]);
            setEditImageRefs([]);
            setEditAudioRefs([]);
            setProductNote(prefill.productNote || "");
            setExtraNote(prefill.extraNote || "");
            setRatio(
                prefill.ratio && REFERENCE_RATIOS.some((item) => item.value === prefill.ratio)
                    ? prefill.ratio
                    : DEFAULT_RATIO,
            );
            setDuration(
                prefill.duration && prefill.duration >= 4 && prefill.duration <= 180
                    ? prefill.duration
                    : DEFAULT_DURATION,
            );
            setAutoDuration(false);
            setHydratedOwner(owner);
            workspace.setNotice("已填入复制任务中的文字与参数，请重新选择素材后提交。");
            return;
        }
        const draft = loadStudioDraft<Partial<AdReferenceDraft>>(owner, STUDIO_ID);
        if (draft) {
            const restoredAvatarRefs = draftStringList(draft.avatarRefs).slice(0, 1);
            const restoredProductRefs = draftStringList(draft.productRefs).slice(0, Math.max(0, 4 - restoredAvatarRefs.length));
            const restoredEditImages = Array.isArray(draft.editImageRefs)
                ? draftStringList(draft.editImageRefs).slice(0, 4)
                : [...restoredAvatarRefs, ...restoredProductRefs].slice(0, 4);
            setMode(draft.mode === "edit" ? "edit" : "reference");
            setReferenceVideos(draftStringList(draft.referenceVideos).slice(0, 5));
            setEditVideo(draftStringList(draft.editVideo).slice(0, 1));
            setAvatarRefs(restoredAvatarRefs);
            setProductRefs(restoredProductRefs);
            setEditImageRefs(restoredEditImages);
            setEditAudioRefs(draftStringList(draft.editAudioRefs).slice(0, 4));
            setProductNote(typeof draft.productNote === "string" ? draft.productNote : "");
            setExtraNote(typeof draft.extraNote === "string" ? draft.extraNote : "");
            setRatio(
                typeof draft.ratio === "string" && REFERENCE_RATIOS.some((item) => item.value === draft.ratio)
                    ? draft.ratio
                    : DEFAULT_RATIO,
            );
            setDuration(
                typeof draft.duration === "number" && Number.isFinite(draft.duration) ? draft.duration : DEFAULT_DURATION,
            );
            setAutoDuration(typeof draft.autoDuration === "boolean" ? draft.autoDuration : false);
        } else {
            setMode("reference");
            setReferenceVideos([]);
            setEditVideo([]);
            setAvatarRefs([]);
            setProductRefs([]);
            setEditImageRefs([]);
            setEditAudioRefs([]);
            setProductNote("");
            setExtraNote("");
            setRatio(DEFAULT_RATIO);
            setDuration(DEFAULT_DURATION);
            setAutoDuration(false);
        }
        setHydratedOwner(owner);
    }, [owner]);

    useEffect(() => {
        if (!owner || hydratedOwner !== owner) return;
        const draft: AdReferenceDraft = {
            mode,
            referenceVideos,
            editVideo,
            avatarRefs,
            productRefs,
            editImageRefs,
            editAudioRefs,
            productNote,
            extraNote,
            ratio,
            duration,
            autoDuration,
        };
        const timer = window.setTimeout(() => {
            if (isBlankReferenceDraft(draft)) clearStudioDraft(owner, STUDIO_ID);
            else saveStudioDraft(owner, STUDIO_ID, draft);
        }, 400);
        return () => window.clearTimeout(timer);
    }, [owner, hydratedOwner, mode, referenceVideos, editVideo, avatarRefs, productRefs, editImageRefs, editAudioRefs, productNote, extraNote, ratio, duration, autoDuration]);

    function handleClearDraft() {
        if (owner) clearStudioDraft(owner, STUDIO_ID);
        setMode("reference");
        setReferenceVideos([]);
        setEditVideo([]);
        setAvatarRefs([]);
        setProductRefs([]);
        setEditImageRefs([]);
        setEditAudioRefs([]);
        setProductNote("");
        setExtraNote("");
        setRatio(DEFAULT_RATIO);
        setDuration(DEFAULT_DURATION);
        setAutoDuration(false);
        workspace.setNotice("已清空草稿并重置表单。");
    }

    const serviceReady = Boolean(workspace.available["ad-reference"]);
    const busy = quoteFlow.busy || workspace.actionBusy;
    const totalImageCount = productRefs.length + avatarRefs.length;
    const maxProductAllowed = Math.max(0, 4 - avatarRefs.length);
    const safeDuration = Number.isFinite(duration) ? Math.max(4, Math.min(180, Math.round(duration))) : 4;
    const referenceSegmentCount = !autoDuration && safeDuration > 30 ? Math.ceil(safeDuration / 15) : 0;

    function handleAvatarChange(next: string[]) {
        setAvatarRefs(next);
        if (next.length + productRefs.length > 4) {
            setProductRefs((prev) => prev.slice(0, Math.max(0, 4 - next.length)));
        }
    }

    function handleSubmit(event: FormEvent) {
        event.preventDefault();
        if (totalImageCount > 4) {
            workspace.setNotice("人物参考图与产品图片合计最多 4 张。");
            return;
        }
        if (mode === "reference") {
            if (referenceVideos.length < 1 || referenceVideos.length > 5) {
                workspace.setNotice("请选择 1 至 5 个参考视频。");
                return;
            }
            if (!productNote.trim() && !extraNote.trim()) {
                workspace.setNotice("请填写新片画面要求或需保留的镜头说明。");
                return;
            }
            if (!autoDuration && (!Number.isFinite(duration) || duration < 4 || duration > 180)) {
                workspace.setNotice("新片时长需在 4 至 180 秒之间；超过 30 秒会自动分段生成并合并。");
                return;
            }
            void quoteFlow.requestQuote("ad-reference", {
                referenceMode: "reference",
                referenceVideos,
                avatarRef: avatarRefs[0] || "",
                productRefs,
                productNote: productNote.trim(),
                extraNote: extraNote.trim(),
                duration: autoDuration ? -1 : Math.round(duration),
                ratio,
            });
            return;
        }

        if (!editVideo[0]) {
            workspace.setNotice("请选择 1 个需要编辑的原视频。");
            return;
        }
        if (editImageRefs.length > 4 || editAudioRefs.length > 4) {
            workspace.setNotice("参考图片与参考音频分别最多选择 4 个。");
            return;
        }
        if (!productNote.trim() && !extraNote.trim()) {
            workspace.setNotice("请填写明确的编辑指令，说明要修改的目标和保留内容。");
            return;
        }
        void quoteFlow.requestQuote("ad-reference", {
            referenceMode: "edit",
            referenceVideo: editVideo[0],
            avatarRef: "",
            productRefs: editImageRefs,
            audioRefs: editAudioRefs,
            newVoice: false,
            voiceText: "",
            productNote: productNote.trim(),
            extraNote: extraNote.trim(),
        });
    }

    return (
        <>
            <CreativeStudioShell
                title="参考广告创作"
                description="参考爆款广告视频生成同风格新片，或在原视频基础上局部修改主体、人物、物体与场景。"
                serviceReady={serviceReady}
                loading={workspace.loading}
                notice={workspace.notice}
                onDismissNotice={() => workspace.setNotice("")}
                headerActions={
                    <Button size="small" onClick={handleClearDraft} disabled={!owner}>
                        清空草稿
                    </Button>
                }
                listHref="/studio/reference"
                left={
                    <form onSubmit={handleSubmit} className="space-y-5">
                        <section className="space-y-3 rounded-xl border border-border bg-surface p-5">
                            <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">选择创作模式</h2>
                            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                                <button
                                    type="button"
                                    aria-pressed={mode === "reference"}
                                    data-state={mode === "reference" ? "selected" : "idle"}
                                    onClick={() => setMode("reference")}
                                    className={cn(
                                        "flex flex-col items-start gap-1.5 rounded-xl border p-4 text-left transition-colors",
                                        mode === "reference"
                                            ? "border-primary bg-primary/8"
                                            : "border-border bg-surface-secondary/50 hover:bg-surface-hover",
                                    )}
                                >
                                    <div className="flex w-full items-center justify-between gap-2">
                                        <span className="inline-flex items-center gap-2 text-[var(--fs-body)] font-semibold text-foreground">
                                            <Film className="size-4 text-primary" />
                                            参考视频生成新片
                                        </span>
                                        <span className="rounded-full bg-primary/15 px-2 py-0.5 text-[var(--fs-caption)] font-medium text-primary">
                                            推荐
                                        </span>
                                    </div>
                                    <p className="text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                        选取 1–5 个参考视频学习运镜与节奏，结合你的产品/人物图生成全新成片，支持 4–180 秒自选画幅与时长，长视频自动分段生成并合并。
                                    </p>
                                </button>

                                <button
                                    type="button"
                                    aria-pressed={mode === "edit"}
                                    data-state={mode === "edit" ? "selected" : "idle"}
                                    onClick={() => setMode("edit")}
                                    className={cn(
                                        "flex flex-col items-start gap-1.5 rounded-xl border p-4 text-left transition-colors",
                                        mode === "edit"
                                            ? "border-primary bg-primary/8"
                                            : "border-border bg-surface-secondary/50 hover:bg-surface-hover",
                                    )}
                                >
                                    <div className="flex w-full items-center justify-between gap-2">
                                        <span className="inline-flex items-center gap-2 text-[var(--fs-body)] font-semibold text-foreground">
                                            <Clapperboard className="size-4 text-muted-foreground" />
                                            编辑原视频
                                        </span>
                                        <span className="rounded-full bg-surface-secondary px-2 py-0.5 text-[var(--fs-caption)] text-muted-foreground">
                                            局部编辑
                                        </span>
                                    </div>
                                    <p className="text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                        在 1 个 4–180 秒原片中修改主体、人物、物体或场景，保留原镜头、剪辑与原声；自动识别命中目标画面并按镜头切分编辑，再合并回原片时长，参考图片和参考音频均可选。
                                    </p>
                                </button>
                            </div>
                        </section>

                        <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                            <div className="flex items-center gap-2">
                                <span className="flex size-6 items-center justify-center rounded-full bg-primary text-[var(--fs-caption)] font-semibold text-primary-foreground">
                                    1
                                </span>
                                <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">
                                    {mode === "reference" ? "选择参考视频与主体素材" : "选择原视频与替换素材"}
                                </h2>
                            </div>

                            {mode === "reference" ? (
                                <CreativeMediaPicker
                                    label="参考视频（1–5 个）"
                                    hint="支持上传本地 MP4/WebM 视频或从素材库点选多段爆款参考视频。"
                                    mediaKind="video"
                                    maxSelect={5}
                                    selectedIds={referenceVideos}
                                    onChange={setReferenceVideos}
                                    resources={workspace.resources}
                                    page={workspace.resourcePage}
                                    hasNext={workspace.hasNextResources}
                                    onPageChange={(nextPage) =>
                                        void workspace.loadResources(nextPage).catch((e) => workspace.setNotice(errorMessageOf(e)))
                                    }
                                    onUploaded={() => workspace.loadResources(1)}
                                    disabled={busy}
                                />
                            ) : (
                                <>
                                    <Callout tone="warning" title="原视频编辑要求">
                                        原视频需为 4–180 秒并可由服务端真实探测时长与比例。系统会先识别需要修改的命中片段并按真实镜头切分：一镜到底的连续镜头保持完整（最多 30 秒），多镜头按整秒镜头切点拆分，最多 12 段，未命中片段保留原片画面，最后合并回原片时长并保留原片音轨；分段按实际生成段数计费，已完成分段不会重复收费，失败时仅未完成步骤可补跑。参考图片最多 4 张，参考音频最多 4 段且合计不超过 15 秒；同一原视频成功编辑一次后，如需继续修改请重新生成。
                                    </Callout>
                                    <CreativeMediaPicker
                                        label="待编辑的原视频"
                                        hint="选择 1 个需要修改的原视频；仅填写编辑指令也可直接提交。"
                                        mediaKind="video"
                                        maxSelect={1}
                                        selectedIds={editVideo}
                                        onChange={setEditVideo}
                                        resources={workspace.resources}
                                        page={workspace.resourcePage}
                                        hasNext={workspace.hasNextResources}
                                        onPageChange={(nextPage) =>
                                            void workspace.loadResources(nextPage).catch((e) => workspace.setNotice(errorMessageOf(e)))
                                        }
                                        onUploaded={() => workspace.loadResources(1)}
                                        disabled={busy}
                                    />
                                </>
                            )}

                            {mode === "reference" ? (
                                <>
                                    <div className="flex items-center justify-between text-[var(--fs-caption)] text-muted-foreground">
                                        <span>人物参考图与产品图片合计最多 4 张</span>
                                        <span className="tabular-nums font-medium text-foreground">当前已选 {totalImageCount} / 4 张</span>
                                    </div>

                                    <CreativeMediaPicker
                                        label="人物参考图（可选）"
                                        hint="最多 1 张，用于指定出镜人物形象。"
                                        mediaKind="image"
                                        maxSelect={1}
                                        selectedIds={avatarRefs}
                                        onChange={handleAvatarChange}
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
                                        label="产品参考图（可选）"
                                        hint={`当前最多还可选择 ${maxProductAllowed} 张产品图片。`}
                                        mediaKind="image"
                                        maxSelect={Math.max(1, maxProductAllowed)}
                                        selectedIds={productRefs}
                                        onChange={(next) => setProductRefs(next.slice(0, maxProductAllowed))}
                                        resources={workspace.resources}
                                        page={workspace.resourcePage}
                                        hasNext={workspace.hasNextResources}
                                        onPageChange={(nextPage) =>
                                            void workspace.loadResources(nextPage).catch((e) => workspace.setNotice(errorMessageOf(e)))
                                        }
                                        onUploaded={() => workspace.loadResources(1)}
                                        disabled={busy || maxProductAllowed === 0}
                                    />
                                </>
                            ) : (
                                <>
                                    <div className="flex items-center justify-between text-[var(--fs-caption)] text-muted-foreground">
                                        <span>参考图片均可选，最多 4 张；服务端会校验真实格式与大小</span>
                                        <span className="tabular-nums font-medium text-foreground">当前已选 {editImageRefs.length} / 4 张</span>
                                    </div>

                                    <CreativeMediaPicker
                                        label="参考图片（可选）"
                                        hint="用于替换主体、人物或商品外观；不选则仅按文字指令修改原片。"
                                        mediaKind="image"
                                        maxSelect={4}
                                        selectedIds={editImageRefs}
                                        onChange={(next) => setEditImageRefs(next.slice(0, 4))}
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
                                        label="参考音频（可选）"
                                        hint="最多 4 段，合计不超过 15 秒；服务端会探测每段真实时长。"
                                        mediaKind="audio"
                                        maxSelect={4}
                                        selectedIds={editAudioRefs}
                                        onChange={(next) => setEditAudioRefs(next.slice(0, 4))}
                                        resources={workspace.resources}
                                        page={workspace.resourcePage}
                                        hasNext={workspace.hasNextResources}
                                        onPageChange={(nextPage) =>
                                            void workspace.loadResources(nextPage).catch((e) => workspace.setNotice(errorMessageOf(e)))
                                        }
                                        onUploaded={() => workspace.loadResources(1)}
                                        disabled={busy}
                                    />
                                </>
                            )}
                        </section>

                        <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                            <div className="flex items-center gap-2">
                                <span className="flex size-6 items-center justify-center rounded-full bg-primary text-[var(--fs-caption)] font-semibold text-primary-foreground">
                                    2
                                </span>
                                <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">画面指令与输出设置</h2>
                            </div>

                            <div>
                                <label htmlFor="ref-product-note" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                    {mode === "reference" ? "核心画面要求" : "编辑指令（必填）"}
                                </label>
                                <textarea
                                    id="ref-product-note"
                                    rows={3}
                                    value={productNote}
                                    onChange={(e) => setProductNote(e.target.value)}
                                    placeholder={
                                        mode === "reference"
                                            ? "例如：参考视频的快节奏开箱运镜，展示我的绿色保湿面霜瓶身特写与涂抹质地，整体明亮清爽。"
                                            : "例如：只删除画面中桌上的红色杯子，保持其余画面、人物、镜头运动、剪辑和原声不变。"
                                    }
                                    className={INPUT_CLASS}
                                />
                            </div>

                            <div>
                                <label htmlFor="ref-extra-note" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                    需保留内容与补充约束（可选）
                                </label>
                                <textarea
                                    id="ref-extra-note"
                                    rows={2}
                                    value={extraNote}
                                    onChange={(e) => setExtraNote(e.target.value)}
                                    placeholder={
                                        mode === "reference"
                                            ? "例如：保留原背景氛围与镜头切换节奏，不要出现多余文字或畸形手指。"
                                            : "例如：保持原片镜头运动、剪辑、台词和环境声不变，不要整体换风格或新增画面元素。"
                                    }
                                    className={INPUT_CLASS}
                                />
                            </div>

                            {mode === "reference" ? (
                                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                                    <div>
                                        <label htmlFor="ref-ratio" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                            新片画幅
                                        </label>
                                        <select id="ref-ratio" value={ratio} onChange={(e) => setRatio(e.target.value)} className={INPUT_CLASS}>
                                            {REFERENCE_RATIOS.map((item) => (
                                                <option key={item.value} value={item.value}>
                                                    {item.label}
                                                </option>
                                            ))}
                                        </select>
                                    </div>

                                    <div>
                                        <label htmlFor="ref-duration" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                            新片时长（4–180 秒）
                                        </label>
                                        <div className="flex items-center gap-3">
                                            <input
                                                id="ref-duration"
                                                type="number"
                                                min={4}
                                                max={180}
                                                disabled={autoDuration}
                                                value={duration}
                                                onChange={(e) => setDuration(Number(e.target.value))}
                                                className={cn(INPUT_CLASS, "w-28 tabular-nums disabled:opacity-50")}
                                            />
                                            <label className="inline-flex cursor-pointer items-center gap-2 text-[var(--fs-caption)] text-foreground">
                                                <input
                                                    type="checkbox"
                                                    checked={autoDuration}
                                                    onChange={(e) => setAutoDuration(e.target.checked)}
                                                />
                                                由模型自动决定
                                            </label>
                                        </div>
                                    </div>
                                    {referenceSegmentCount > 0 ? (
                                        <p className="text-[var(--fs-caption)] text-muted-foreground sm:col-span-2">
                                            超过 30 秒将自动分为 {referenceSegmentCount} 段生成（单段不超过 15 秒）并合并成片；按分段与合并步骤分别计费，已完成分段不会重复收费，失败时可只补跑未完成分段。
                                        </p>
                                    ) : null}
                                </div>
                            ) : null}

                            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border pt-4">
                                <p className="text-[var(--fs-caption)] text-muted-foreground">
                                    {mode === "reference"
                                        ? "按新片生成步骤报价（超过 30 秒按分段与合并步骤分别计费），确认后后台执行。"
                                        : "按原视频编辑步骤报价（命中片段按镜头分段与合并步骤分别计费），失败后仅未完成步骤可补跑。"}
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
                        title="参考广告成片与记录"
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
