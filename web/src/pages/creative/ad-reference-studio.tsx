import { Link as MediaLink } from "react-router";
import { Button } from "antd";
import { Sparkles } from "lucide-react";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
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
import { ReferencePromptReview, useReferencePrompt } from "./reference-prompt";
import { ReferenceModes, replicaRequest, restoreMode, type ReferenceMode } from "./reference-modes";

type EditVideos = {
    editVideo: string[];
    editMask: string[];
    editCorrection: string[];
};

export function restoreEditVideos(draft: Partial<EditVideos> = {}): EditVideos {
    const editVideo = draftStringList(draft.editVideo).slice(0, 1);
    const editMask = editVideo[0] ? draftStringList(draft.editMask).slice(0, 1) : [];
    const editCorrection = editMask[0] ? draftStringList(draft.editCorrection).slice(0, 1) : [];
    return { editVideo, editMask, editCorrection };
}

export function changeEditVideos(current: EditVideos, field: keyof EditVideos, next: string[]): EditVideos {
    if (current[field][0] === next[0]) return current;
    if (field === "editVideo") return restoreEditVideos({ editVideo: next });
    if (field === "editMask") return restoreEditVideos({ editVideo: current.editVideo, editMask: next });
    return restoreEditVideos({ ...current, editCorrection: next });
}

type AdReferenceDraft = EditVideos & {
    mode: ReferenceMode;
    referenceVideos: string[];
    avatarRefs: string[];
    productRefs: string[];
    replicaEnhanced: boolean;
    replicaVideos: string[];
    replicaRefs: string[];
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
        draft.mode === "replica" &&
        draft.replicaEnhanced &&
        draft.replicaVideos.length === 0 &&
        draft.replicaRefs.length === 0 &&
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

function PromptOptions({ replica, custom, reviewing, children }: {
    replica: boolean;
    custom: boolean;
    reviewing: boolean;
    children: ReactNode;
}) {
    const [expanded, setExpanded] = useState(custom);
    if (!replica) return <>{children}</>;
    return (
        <details className="space-y-4" open={expanded || reviewing} onToggle={(e) => setExpanded(e.currentTarget.open)}>
            <summary className="cursor-pointer py-3 text-[var(--fs-body)] font-medium">
                {reviewing ? "查看提示词建议" : custom ? "已填写自定义要求" : "自定义替换范围与保留要求（可选）"}
            </summary>
            {children}
        </details>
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

    const [mode, setMode] = useState<ReferenceMode>("replica");
    const [referenceVideos, setReferenceVideos] = useState<string[]>([]);
    const [editVideos, setEditVideos] = useState(() => restoreEditVideos());
    const { editVideo, editMask, editCorrection } = editVideos;
    const [avatarRefs, setAvatarRefs] = useState<string[]>([]);
    const [productRefs, setProductRefs] = useState<string[]>([]);
    const [replicaEnhanced, setReplicaEnhanced] = useState(true);
    const [replicaLimit, setReplicaLimit] = useState("");
    const credits = Number(replicaLimit);
    const validLimit = /^[0-9]+$/.test(replicaLimit) && Number.isSafeInteger(credits);
    const [replicaVideos, setReplicaVideos] = useState<string[]>([]);
    const [replicaRefs, setReplicaRefs] = useState<string[]>([]);
    const [editImageRefs, setEditImageRefs] = useState<string[]>([]);
    const [editAudioRefs, setEditAudioRefs] = useState<string[]>([]);
    const [productNote, setProductNote] = useState("");
    const [extraNote, setExtraNote] = useState("");
    const [ratio, setRatio] = useState<string>(DEFAULT_RATIO);
    const [duration, setDuration] = useState<number>(DEFAULT_DURATION);
    const [autoDuration, setAutoDuration] = useState(false);
    const [hydratedOwner, setHydratedOwner] = useState("");

    const owner = workspace.owner;
    const promptFlow = useReferencePrompt(owner, {
        referenceVideo: mode === "replica" ? replicaVideos[0] || "" : mode === "edit" ? editVideo[0] || "" : "",
        productRefs: mode === "replica" ? replicaRefs : editImageRefs,
        productNote,
        extraNote,
    }, (notes) => {
        setProductNote(notes.productNote);
        setExtraNote(notes.extraNote);
    });
    const reviewingPrompt = mode !== "reference" && (promptFlow.pending || Boolean(promptFlow.suggestion));

    useEffect(() => {
        if (!owner) return;
        const prefill = (location.state as { prefill?: OneClickInputSummary } | null)?.prefill;
        if (prefill && (prefill.productNote?.trim() || prefill.extraNote?.trim() || prefill.mode)) {
            setMode(restoreMode(prefill.mode));
            setReferenceVideos([]);
            setEditVideos(restoreEditVideos());
            setAvatarRefs([]);
            setProductRefs([]);
            setReplicaEnhanced(true);
            setReplicaVideos([]);
            setReplicaRefs([]);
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
            setMode(restoreMode(draft.mode));
            setReplicaEnhanced(draft.replicaEnhanced !== false);
            setReplicaVideos(draftStringList(draft.replicaVideos).slice(0, 1));
            setReplicaRefs(draftStringList(draft.replicaRefs).slice(0, 1));
            setReferenceVideos(draftStringList(draft.referenceVideos).slice(0, 5));
            setEditVideos(restoreEditVideos(draft));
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
            setMode("replica");
            setReferenceVideos([]);
            setEditVideos(restoreEditVideos());
            setAvatarRefs([]);
            setProductRefs([]);
            setReplicaEnhanced(true);
            setReplicaVideos([]);
            setReplicaRefs([]);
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
            ...editVideos,
            avatarRefs,
            productRefs,
            replicaEnhanced,
            replicaVideos,
            replicaRefs,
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
    }, [owner, hydratedOwner, mode, referenceVideos, editVideos, avatarRefs, productRefs, replicaEnhanced, replicaVideos, replicaRefs, editImageRefs, editAudioRefs, productNote, extraNote, ratio, duration, autoDuration]);

    // A one-time spending decision is never restored from a draft or a copied task.
    useEffect(() => {
        setReplicaLimit("");
    }, [owner, mode, replicaVideos, replicaRefs, replicaEnhanced, productNote, extraNote]);

    function handleClearDraft() {
        if (owner) clearStudioDraft(owner, STUDIO_ID);
        setMode("replica");
        setReferenceVideos([]);
        setEditVideos(restoreEditVideos());
        setAvatarRefs([]);
        setProductRefs([]);
        setReplicaEnhanced(true);
        setReplicaVideos([]);
        setReplicaRefs([]);
        setEditImageRefs([]);
        setEditAudioRefs([]);
        setProductNote("");
        setExtraNote("");
        setRatio(DEFAULT_RATIO);
        setDuration(DEFAULT_DURATION);
        setAutoDuration(false);
        workspace.setNotice("已清空草稿并重置表单。");
    }

    const videoForPlan = (mode === "reference" ? referenceVideos : mode === "replica" ? replicaVideos : editVideo)[0];
    const serviceReady = Boolean(workspace.available["ad-reference"]);
    const busy = quoteFlow.busy || workspace.actionBusy;
    const totalImageCount = productRefs.length + avatarRefs.length;
    const maxProductAllowed = Math.max(0, 4 - avatarRefs.length);
    const safeDuration = Number.isFinite(duration) ? Math.max(4, Math.min(180, Math.round(duration))) : 4;
    const referenceSegmentCount = !autoDuration && safeDuration > 30 ? Math.ceil(safeDuration / 15) : 0;

    const singlePicker = {
        resources: workspace.resources,
        page: workspace.resourcePage,
        hasNext: workspace.hasNextResources,
        onPageChange: (page: number) =>
            void workspace.loadResources(page).catch((e) => workspace.setNotice(errorMessageOf(e))),
        onUploaded: () => workspace.loadResources(1),
        disabled: busy,
        maxSelect: 1,
    };

    function editPicker(field: keyof EditVideos) {
        return {
            ...singlePicker,
            mediaKind: "video" as const,
            selectedIds: editVideos[field],
            onChange: (next: string[]) => setEditVideos((current) => {
                // An upload for a previous source or mask may finish after it changed.
                if (current.editVideo !== editVideo || (field === "editCorrection" && current.editMask !== editMask)) return current;
                return changeEditVideos(current, field, next);
            }),
        };
    }

    function handleAvatarChange(next: string[]) {
        setAvatarRefs(next);
        if (next.length + productRefs.length > 4) {
            setProductRefs((prev) => prev.slice(0, Math.max(0, 4 - next.length)));
        }
    }

    function handleSubmit(event: FormEvent) {
        event.preventDefault();
        if (reviewingPrompt || busy || !owner || owner !== hydratedOwner || !serviceReady) return;
        if (mode === "replica") {
            const request = replicaRequest(replicaVideos, replicaRefs, productNote, extraNote, replicaEnhanced);
            if (request.error) {
                workspace.setNotice(request.error);
                return;
            }
            const limit = replicaLimit === "" ? undefined : credits;
            if (limit !== undefined && !validLimit) {
                workspace.setNotice("请填写有效的非负整数积分上限，或留空先查看报价。");
                return;
            }
            setReplicaLimit("");
            void quoteFlow.requestQuote("ad-reference", request.input, limit);
            return;
        }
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
            editMask: editMask[0],
            editCorrection: editCorrection[0],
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
                description="复刻原片并替换商品包装、参考视频生成新片，或局部编辑原视频。"
                serviceReady={serviceReady}
                loading={workspace.loading}
                notice={workspace.notice}
                onDismissNotice={() => workspace.setNotice("")}
                headerActions={
                    <Button size="small" onClick={handleClearDraft} disabled={!owner || busy}>
                        清空草稿
                    </Button>
                }
                listHref="/studio/reference"
                left={
                    <form aria-label="参考广告创作" onSubmit={handleSubmit} className="space-y-5">
                        <MediaLink className="text-primary underline" to={"/studio/tools?media=adapt"+(videoForPlan ? "&source=" + encodeURIComponent(videoForPlan) : "")}>参考片转拍摄方案</MediaLink>
                        <section className="space-y-3 rounded-xl border border-border bg-surface p-5">
                            <ReferenceModes mode={mode} disabled={busy} onChange={setMode} />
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
                            ) : mode === "replica" ? (
                                <>
                                    <CreativeMediaPicker
                                        {...singlePicker}
                                        mediaKind="video"
                                        selectedIds={replicaVideos}
                                        onChange={(next) => setReplicaVideos((current) => current === replicaVideos ? next : current)}
                                        label="原片（必选）"
                                        hint="选择一条原片。保留原始剪辑与原声，未出现目标的画面直接沿用。"
                                    />
                                    <CreativeMediaPicker
                                        {...singlePicker}
                                        mediaKind="image"
                                        label="新包装商品图（必选）"
                                        hint="选择一张清晰的商品图。默认按新图替换主推商品的包装印刷和配色，保留形状、手部遮挡与人物动作。"
                                        selectedIds={replicaRefs}
                                        onChange={(next) => setReplicaRefs((current) => current === replicaRefs ? next : current)}
                                    />
                                    <label className="flex cursor-pointer items-start gap-2 py-2">
                                        <input
                                            name="replicaEnhanced" type="checkbox" disabled={busy} checked={replicaEnhanced}
                                            onChange={(event) => setReplicaEnhanced(event.target.checked)}
                                        />
                                        <span>
                                            按镜头自动选择制作方式
                                            <span className="mt-1 block text-[var(--fs-caption)] text-muted-foreground">
                                                识别到口播时编辑原片，其他动态镜头用视频参考，动态镜头使用 2–3 张关键帧并独立处理字幕。定帧只生成 1 张图。
                                            </span>
                                        </span>
                                    </label>
                                </>
                            ) : (
                                <>
                                    <Callout tone="warning" title="原视频编辑要求">
                                        原片支持 4–180 秒，可含小数秒。请先配置并验证视觉模型。系统按镜头识别目标，逐段抽查生成画面，未通过则不合成。通过后按每秒 30 帧将修改区域贴回原片，保留未命中画面和原声。
                                        每段最长 30 秒，最多 12 段。按实际生成段数计费，已完成的分段不重复收费。失败后可补跑未完成步骤，成片后继续修改需重新生成。
                                    </Callout>
                                    <CreativeMediaPicker
                                        {...editPicker("editVideo")}
                                        label="待编辑的原视频"
                                        hint="选择 1 个原视频并填写编辑指令。更换原片会清除已选遮罩和校正视频。"
                                    />
                                    <details className="space-y-3">
                                        <summary className="cursor-pointer py-3 text-[var(--fs-body)] font-medium text-foreground">
                                            高级选项 · 遮罩与校正视频{editCorrection[0] ? "（已选 2 个）" : editMask[0] ? "（已选遮罩）" : "（可选）"}
                                        </summary>
                                        <fieldset className="space-y-3" disabled={busy || !editVideo[0]}>
                                            <legend className="text-[var(--fs-caption)] text-muted-foreground">
                                                选择原片后，可分别添加 1 个与原片等长、逐帧对齐的视频。
                                            </legend>
                                            <CreativeMediaPicker
                                                {...editPicker("editMask")}
                                                label="黑白遮罩视频"
                                                hint="黑色区域保留原画面，白色区域允许替换。更换遮罩会清除校正视频。"
                                                disabled={busy || !editVideo[0]}
                                            />
                                            <CreativeMediaPicker
                                                {...editPicker("editCorrection")}
                                                label="校正视频"
                                                hint="需先选择遮罩。视觉抽查发现问题时，仅用此视频替换该段遮罩内的画面，再复核一次。"
                                                disabled={busy || !editMask[0]}
                                            />
                                        </fieldset>
                                    </details>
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
                            ) : mode === "edit" ? (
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
                            ) : null}
                        </section>

                        <section className="space-y-4 rounded-xl border border-border bg-surface p-5">
                            <div className="flex items-center gap-2">
                                <span className="flex size-6 items-center justify-center rounded-full bg-primary text-[var(--fs-caption)] font-semibold text-primary-foreground">
                                    2
                                </span>
                                <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">{mode === "replica" ? "整片复刻" : "画面指令与输出设置"}</h2>
                            </div>

                            <PromptOptions key={mode} replica={mode === "replica"} custom={Boolean(productNote.trim() || extraNote.trim())} reviewing={reviewingPrompt}>
                                <div>
                                    <label htmlFor="ref-product-note" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                        {mode === "reference" ? "核心画面要求" : mode === "replica" ? "包装替换要求（可选）" : "编辑指令（必填）"}
                                    </label>
                                    <textarea
                                        id="ref-product-note"
                                        name="productNote"
                                        disabled={busy}
                                        rows={3}
                                        value={productNote}
                                        onChange={(e) => setProductNote(e.target.value)}
                                        placeholder={
                                            mode === "reference"
                                                ? "例如：参考视频的快节奏开箱运镜，展示我的绿色保湿面霜瓶身特写与涂抹质地，整体明亮清爽。"
                                                : mode === "replica"
                                                    ? "只替换手提大礼盒正面的印刷，保留提绳、手部遮挡和背景中的其他商品。"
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
                                        name="extraNote"
                                        disabled={busy}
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

                                {mode !== "reference" && (mode !== "replica" || productNote.trim() || extraNote.trim()) && (
                                    <ReferencePromptReview flow={promptFlow} disabled={busy || !owner} />
                                )}
                            </PromptOptions>
                            {mode === "replica" && (
                                <div className="space-y-1.5">
                                    <label htmlFor="replica-limit" className="block text-[var(--fs-body)] font-medium">
                                        本次积分上限（可选）
                                    </label>
                                    <input
                                        id="replica-limit" name="replicaLimit" type="text" inputMode="numeric"
                                        pattern="[0-9]+" autoComplete="off" disabled={busy}
                                        aria-describedby="replica-limit-hint" value={replicaLimit}
                                        onChange={(event) => setReplicaLimit(event.target.value)}
                                        placeholder="留空先查看报价" className={cn(INPUT_CLASS, "focus-visible:ring-2 focus-visible:ring-primary")}
                                    />
                                    <p id="replica-limit-hint" className="text-[var(--fs-caption)] text-muted-foreground">
                                        填入上限后，点击一键复刻即授权按限额内的报价预留积分并开始制作。超出上限只展示报价。上限仅本次有效。
                                    </p>
                                </div>
                            )}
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
                                        : mode === "replica"
                                            ? "系统自动审图、制作并复核视频。全部通过后合成，存疑时保留已完成片段。"
                                            : "按原视频编辑步骤报价（命中片段按镜头分段与合并步骤分别计费），失败后仅未完成步骤可补跑。"}
                                </p>
                                <Button type="primary" htmlType="submit" loading={busy} disabled={!serviceReady || reviewingPrompt || !owner || hydratedOwner !== owner} icon={<Sparkles className="size-4" />}>
                                    {mode !== "replica" ? "查看制作报价" : !validLimit
                                        ? "查看镜头计划与报价" : `一键复刻 · 最多 ${credits} 积分`}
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
                        onRefresh={() => void workspace.refreshCurrent().catch((e) => workspace.setNotice(errorMessageOf(e)))}
                        onToggleHidden={() => void workspace.toggleHidden()}
                        onRecover={(jobId) => void workspace.runJobAction(jobId, "recover")}
                        onHide={(jobId) => void workspace.runJobAction(jobId, "hide")}
                        onRestore={(jobId) => void workspace.runJobAction(jobId, "restore")}
                        onResume={(jobId, options) => void workspace.runJobAction(jobId, "resume", options)}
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
