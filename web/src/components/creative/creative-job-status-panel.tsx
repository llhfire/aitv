import { Link } from "react-router";
import { Button } from "antd";
import { Check, Copy, Download, Eye, EyeOff, RefreshCw, RotateCcw } from "lucide-react";
import copy from "copy-to-clipboard";
import { useState, type ReactNode } from "react";

import { StatusBadge } from "@/components/ui/base/badges";
import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import { CanvasTargetPicker } from "@/pages/creative/canvas-target-picker";
import {
    isActiveOneClickStatus,
    type OneClickJob,
    type OneClickJobDetail,
    type OneClickJobHistory,
    type ReplicaResume,
    type ReplicaAsset,
    type ReplicaShot,
} from "@/services/api/creative-oneclick";
import { resourceDownloadUrl, resourceFileUrl } from "@/services/api/resources";
import { formatJobMode } from "./creative-job-meta";
import { ReplicaPlan, approvalImages } from "./replica-plan";
import { CreativeJobGeneratingStatus } from "./creative-job-generating-status";
import {
    formatStepName,
    formatStudioTime,
    ONECLICK_KIND_NAMES,
    ONECLICK_STATUS_LABELS,
} from "./creative-studio-constants";

function statusTone(status: string): "neutral" | "success" | "warning" | "error" | "loading" {
    if (status === "completed" || status === "ready") return "success";
    if (status === "queued" || status === "running" || status === "submitting" || status === "recovery_requested") return "loading";
    if (status === "needs_attention" || status === "upstream_failed") return "warning";
    if (status === "failed") return "error";
    return "neutral";
}

export function CreativeJobStatusPanel({
    title = "当前产物与任务记录",
    jobs,
    selectedJobId,
    detail,
    history,
    showHidden,
    busy,
    showKindLabel = false,
    onSelectJob,
    onRefresh,
    onToggleHidden,
    onRecover,
    onHide,
    onRestore,
    onResume,
    showList = true,
    showVisibilityToggle = true,
    headerActions,
    replicaTrial,
    renderDetails,
    renderExtraResult,
}: {
    title?: string;
    jobs: OneClickJob[];
    selectedJobId: string;
    detail: OneClickJobDetail | null;
    history: OneClickJobHistory | null;
    showHidden: boolean;
    busy: boolean;
    showKindLabel?: boolean;
    onSelectJob: (jobId: string) => void;
    onRefresh: () => void;
    onToggleHidden: () => void;
    onRecover: (jobId: string) => void;
    onHide: (jobId: string) => void;
    onRestore: (jobId: string) => void;
    onResume?: (jobId: string, options?: ReplicaResume) => void;
    showList?: boolean;
    showVisibilityToggle?: boolean;
    headerActions?: ReactNode;
    replicaTrial?: ReactNode;
    renderDetails?: (detail: OneClickJobDetail) => ReactNode;
    renderExtraResult?: (detail: OneClickJobDetail) => ReactNode;
}) {
    const [recoverJobId, setRecoverJobId] = useState("");
    const [resume, setResume] = useState<{ id: string; total: number; approvedImages?: string[] } | null>(null);
    const isReplica = detail?.job.kind === "ad-reference" && detail.job.mode === "replica";
    const images = isReplica && detail?.job.status === "failed" && detail.resume?.available && history?.events?.some((event) => event.status === "review_blocked")
        ? approvalImages(detail.replicaShots ?? [], detail.replicaAssets ?? []) : [];
    const currentResume = resume && resume.id === detail?.job.id && detail.resume?.available && detail.resume.total === resume.total
        && (!resume.approvedImages || (images.length === resume.approvedImages.length && images.every((item, i) => item.resourceId === resume.approvedImages?.[i])));
    const [shareState, setShareState] = useState<"idle" | "copied" | "error">("idle");
    const videoId = detail?.result?.videoResourceId || "";
    const audioId = detail?.result?.audioResourceId || "";
    const hasKnownSubmission = Boolean(history?.steps?.some((step) => step.submissionRecordedAt));

    return (
        <section className="flex flex-col gap-4 rounded-xl border border-border bg-surface p-5">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">{title}</h2>
                <div className="flex flex-wrap items-center gap-2">
                    {headerActions}
                    <Button size="small" icon={<RefreshCw className="size-3.5" />} onClick={onRefresh}>
                        刷新
                    </Button>
                    {showVisibilityToggle ? (
                        <Button
                            size="small"
                            aria-pressed={showHidden}
                            icon={showHidden ? <Eye className="size-3.5" /> : <EyeOff className="size-3.5" />}
                            onClick={onToggleHidden}
                        >
                            {showHidden ? "返回正常任务" : "已隐藏"}
                        </Button>
                    ) : null}
                </div>
            </div>

            {detail ? (
                <div className="space-y-4 rounded-xl border border-border bg-surface-secondary/50 p-4">
                    <div className="flex flex-wrap items-start justify-between gap-2">
                        <div className="min-w-0">
                            <div className="flex flex-wrap items-center gap-2">
                                <span className="text-[var(--fs-body)] font-semibold text-foreground">
                                    {detail.job.toolLabel || ONECLICK_KIND_NAMES[detail.job.kind] || "制作任务"}
                                </span>
                                <StatusBadge tone={statusTone(detail.job.status)} variant="filled">
                                    {ONECLICK_STATUS_LABELS[detail.job.status] || detail.job.status}
                                </StatusBadge>
                            </div>
                            {detail.job.title ? (
                                <p className="mt-1 text-[var(--fs-body)] font-medium text-foreground">{detail.job.title}</p>
                            ) : null}
                            <p className="mt-1 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                创建于 {formatStudioTime(detail.job.createdAt)}
                                {detail.job.mode ? ` · ${formatJobMode(detail.job.kind, detail.job.mode)}` : ""}
                                {detail.job.durationSec ? ` · ${detail.job.durationSec} 秒` : ""}
                                {detail.job.ratio ? ` · ${detail.job.ratio}` : ""}
                                {detail.job.creditTotal ? ` · 已结算 ${detail.job.creditTotal} 积分` : ""}
                                {detail.job.stage ? ` · 当前阶段：${formatStepName(detail.job.stage, detail.replicaShots)}` : ""}
                            </p>
                        </div>
                        {detail.job.status === "needs_attention" && hasKnownSubmission ? (
                            <Button
                                size="small"
                                type="primary"
                                disabled={busy}
                                icon={<RotateCcw className="size-3.5" />}
                                onClick={() => setRecoverJobId(detail.job.id)}
                            >
                                尝试取回并继续
                            </Button>
                        ) : null}
                    </div>

                    {detail.job.kind === "mediakit" && (
                        <Link className="text-primary underline" to={`/studio/tools?media=${encodeURIComponent(detail.result?.media?.input.action || "review")}&job=${encodeURIComponent(detail.job.id)}`}>查看视频处理进度与结果</Link>
                    )}
                    {isActiveOneClickStatus(detail.job.status) ? (
                        <Callout tone="info" title="任务正在后台生成">
                            {isReplica ? <span role="status">已完成的镜头和复核记录将在下方更新。</span>
                                : <CreativeJobGeneratingStatus kind={detail.job.kind} />}
                        </Callout>
                    ) : null}

                    {detail.job.status === "needs_attention" ? (
                        <Callout tone="warning" title="结果待核对，请勿重复提交">
                            {detail.job.error && detail.job.error !== "结果待核对，请勿重复提交" ? (
                                <p>{detail.job.error}</p>
                            ) : null}
                            <p>
                                待核对的是上游是否已受理本次请求、生成成片或产生扣费，不是检查你填写的素材或参数。系统没有收到上游明确的成功或失败结果，因此暂停后续步骤并保留已预占积分。
                            </p>
                            <p className="mt-1">
                                {hasKnownSubmission
                                    ? "可点击「尝试取回并继续」只恢复原任务进度；确认结果前不要重新提交，以免重复扣费。"
                                    : "该任务没有可自动恢复的上游任务号，请联系运营人员核对上游记录，确认未生成且未扣费后再重新提交。"}
                            </p>
                        </Callout>
                    ) : detail.job.error ? (
                        <Callout tone="error" title="执行提示">
                            {detail.job.error}
                        </Callout>
                    ) : null}

                    {isReplica && detail.replicaShots?.length ? (
                        <ReplicaPlan
                            key={detail.job.id}
                            shots={detail.replicaShots}
                            assets={detail.replicaAssets}
                            history={history}
                            busy={busy || detail.job.id !== selectedJobId}
                            onRevise={detail.job.status === "failed" && onResume
                                ? (options) => onResume(detail.job.id, options) : undefined}
                        />
                    ) : null}

                    {replicaTrial}
                    {images.length > 0 && detail.resume && onResume && (
                        <ImageApproval
                            key={[detail.job.id, detail.resume.total, ...images.map((item) => item.resourceId)].join("-")}
                            images={images}
                            shots={detail.replicaShots ?? []}
                            busy={busy || selectedJobId !== detail.job.id}
                            total={detail.resume.total}
                            onApprove={() => detail.resume && setResume({
                                id: detail.job.id, total: detail.resume.total, approvedImages: images.map((item) => item.resourceId),
                            })}
                        />
                    )}
                    {detail.job.status === "failed" && detail.resume?.available && onResume ? (
                        <Callout tone="info" title="可按未完成步骤补跑">
                            <p>原任务只有部分步骤完成，已完成步骤不会重复提交或重复扣费，仅补跑下列步骤：</p>
                            {detail.resume.lines?.length ? (
                                <ul className="mt-1.5 space-y-1">
                                    {detail.resume.lines.map((line, index) => (
                                        <li key={`${line.name || line.stage}-${index}`} className="flex items-center justify-between gap-2 tabular-nums">
                                            <span>{line.name ? formatStepName(line.name, detail.replicaShots) : formatStepName(line.stage)}</span>
                                            <span>{line.price} 积分</span>
                                        </li>
                                    ))}
                                </ul>
                            ) : null}
                            <div className="mt-2 flex flex-wrap items-center justify-between gap-2">
                                <span className="font-medium tabular-nums">本次预计最多补扣 {detail.resume.total} 积分</span>
                                <Button size="small" type="primary" disabled={busy || selectedJobId !== detail.job.id} onClick={() => detail.resume && setResume({ id: detail.job.id, total: detail.resume.total })}>
                                    补跑未完成步骤
                                </Button>
                            </div>
                        </Callout>
                    ) : null}

                    {renderDetails ? renderDetails(detail) : null}

                    {videoId ? (
                        <div className="space-y-3">
                            <div className="overflow-hidden rounded-lg border border-border bg-background">
                                <video
                                    key={videoId}
                                    src={resourceFileUrl(videoId)}
                                    controls
                                    playsInline
                                    preload="metadata"
                                    className="max-h-96 w-full object-contain"
                                />
                            </div>
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <a
                                    href={resourceDownloadUrl(videoId)}
                                    target="_blank"
                                    rel="noreferrer"
                                    className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-border bg-surface px-3 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover sm:min-h-8"
                                >
                                    <Download className="size-3.5" />
                                    打开 / 下载成片
                                </a>
                                <button
                                    type="button"
                                    onClick={() => {
                                        void Promise.resolve(copy(window.location.href)).then((ok) => {
                                            setShareState(ok ? "copied" : "error");
                                            if (ok) window.setTimeout(() => setShareState("idle"), 2000);
                                        });
                                    }}
                                    className="inline-flex min-h-9 items-center gap-1.5 rounded-lg border border-border bg-surface px-3 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover sm:min-h-8"
                                >
                                    {shareState === "copied" ? <Check className="size-3.5 text-status-success" /> : <Copy className="size-3.5" />}
                                    {shareState === "copied" ? "已复制分享链接" : shareState === "error" ? "复制失败，请手动复制" : "复制分享链接"}
                                </button>
                            </div>
                            <p className="text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                手机端可长按视频画面保存到相册，或点击「打开 / 下载成片」；复制分享链接即可发送当前任务页面。
                            </p>
                            <CanvasTargetPicker key={videoId} resourceId={videoId} />
                        </div>
                    ) : null}

                    {audioId ? (
                        <div className="space-y-2 rounded-lg border border-border bg-surface p-3">
                            <audio key={audioId} src={resourceFileUrl(audioId)} controls preload="metadata" className="w-full" />
                            <a
                                href={resourceFileUrl(audioId)}
                                target="_blank"
                                rel="noreferrer"
                                className="inline-flex items-center gap-1.5 text-[var(--fs-caption)] font-medium text-primary hover:underline"
                            >
                                <Download className="size-3.5" />
                                下载配音原文件
                            </a>
                        </div>
                    ) : null}

                    {renderExtraResult ? renderExtraResult(detail) : null}

                    {history?.steps && history.steps.length > 0 ? (
                        <div>
                            <h3 className="mb-2 text-[var(--fs-caption)] font-medium text-muted-foreground">阶段执行记录</h3>
                            <ul className="space-y-1.5">
                                {history.steps.map((step) => (
                                    <li
                                        key={step.name}
                                        className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface px-3 py-2 text-[var(--fs-caption)]"
                                    >
                                        <span className="font-medium text-foreground">{formatStepName(step.name, detail.replicaShots)}</span>
                                        <div className="flex flex-wrap items-center gap-2 text-muted-foreground tabular-nums">
                                            <StatusBadge tone={statusTone(step.status)}>
                                                {ONECLICK_STATUS_LABELS[step.status] || step.status}
                                            </StatusBadge>
                                            {step.elapsedMillis != null ? (
                                                <span>{(step.elapsedMillis / 1000).toFixed(1)}s</span>
                                            ) : null}
                                        </div>
                                    </li>
                                ))}
                            </ul>
                        </div>
                    ) : null}

                    {history?.events && history.events.length > 0 ? (
                        <details className="rounded-lg border border-border bg-surface px-3 py-2">
                            <summary className="cursor-pointer text-[var(--fs-caption)] font-medium text-muted-foreground">
                                生成日志（{history.events.length} 条）
                            </summary>
                            <ul className="mt-2 space-y-1.5 border-t border-border pt-2 text-[var(--fs-caption)] text-muted-foreground">
                                {history.events.map((event) => (
                                    <li key={event.id} className="leading-relaxed">
                                        <span className="tabular-nums">{formatStudioTime(event.createdAt)}</span>
                                        {" · "}
                                        <span className="text-foreground">{formatStepName(event.stage, detail.replicaShots)}</span>
                                        {" · "}
                                        <span>{ONECLICK_STATUS_LABELS[event.status] || event.status}</span>
                                        {event.message ? ` · ${event.message}` : ""}
                                    </li>
                                ))}
                            </ul>
                        </details>
                    ) : null}
                </div>
            ) : null}

            {showList ? (
            <div>
                <h3 className="mb-2 text-[var(--fs-caption)] font-medium text-muted-foreground">
                    {showHidden ? "已隐藏任务" : "最近记录"}（{jobs.length}）
                </h3>
                {jobs.length > 0 ? (
                    <ul className="space-y-2">
                        {jobs.map((job) => {
                            const active = job.id === selectedJobId;
                            const canToggleVisibility = showHidden || job.status === "completed" || job.status === "failed";
                            return (
                                <li
                                    key={job.id}
                                    data-state={active ? "selected" : "idle"}
                                    className={cn(
                                        "rounded-lg border p-3 transition-colors",
                                        active ? "border-primary bg-primary/5" : "border-border bg-surface hover:bg-surface-hover",
                                    )}
                                >
                                    <div className="flex items-center justify-between gap-2">
                                        <button
                                            type="button"
                                            onClick={() => onSelectJob(job.id)}
                                            className="min-w-0 flex-1 text-left"
                                        >
                                            <div className="flex flex-wrap items-center gap-2">
                                                {showKindLabel ? (
                                                    <span className="text-[var(--fs-body)] font-medium text-foreground">
                                                        {job.toolLabel || ONECLICK_KIND_NAMES[job.kind] || "制作任务"}
                                                    </span>
                                                ) : null}
                                                <StatusBadge tone={statusTone(job.status)}>
                                                    {ONECLICK_STATUS_LABELS[job.status] || job.status}
                                                </StatusBadge>
                                                {job.stage ? (
                                                    <span className="text-[var(--fs-caption)] text-muted-foreground">
                                                        {formatStepName(job.stage)}
                                                    </span>
                                                ) : null}
                                            </div>
                                            <p className="mt-1 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                                {formatStudioTime(job.createdAt)}
                                            </p>
                                        </button>
                                        {canToggleVisibility ? (
                                            <Button
                                                size="small"
                                                disabled={busy}
                                                onClick={() => (showHidden ? onRestore(job.id) : onHide(job.id))}
                                            >
                                                {showHidden ? "恢复" : "隐藏"}
                                            </Button>
                                        ) : null}
                                    </div>
                                </li>
                            );
                        })}
                    </ul>
                ) : (
                    <EmptyState
                        title={showHidden ? "没有已隐藏的任务" : "暂无制作记录"}
                        description={showHidden ? "隐藏后的任务可在这里随时恢复。" : "在左侧填写创作需求并确认报价后，任务会显示在这里。"}
                    />
                )}
            </div>
            ) : null}

            <AppModal
                open={Boolean(currentResume)}
                scrollBody
                title={resume?.approvedImages ? "确认人工批准关键帧" : "补跑未完成步骤"}
                onCancel={() => !busy && setResume(null)}
                footer={
                    <div className="flex flex-wrap justify-end gap-2">
                        <Button disabled={busy} onClick={() => setResume(null)}>
                            取消
                        </Button>
                        <Button
                            type="primary"
                            loading={busy}
                            disabled={!currentResume}
                            onClick={() => {
                                if (!currentResume || !resume || busy || selectedJobId !== resume.id) return;
                                setResume(null);
                                onResume?.(resume.id, isReplica ? {
                                    maxCredits: resume.total, ...(resume.approvedImages ? { approvedImages: resume.approvedImages } : {}),
                                } : undefined);
                            }}
                        >
                            确认补跑{resume ? ` · 最多 ${resume.total} 积分` : ""}
                        </Button>
                    </div>
                }
            >
                <p className="text-[var(--fs-body)] leading-relaxed text-muted-foreground">
                    {resume?.approvedImages && <strong className="block text-foreground">批准本次全部 {resume.approvedImages.length} 张当前关键帧，略过这些图片的自动复核。视频仍需通过复核。</strong>}
                    {detail?.resume?.lines?.length
                        ? `将只重新提交未完成的 ${detail.resume.lines.length} 个步骤，预计最多补扣 ${detail.resume.total} 积分；已完成并结算的分段会直接复用。`
                        : `将只重新提交未完成的步骤，预计最多补扣 ${detail?.resume?.total ?? 0} 积分；已完成并结算的分段会直接复用。`}
                </p>
            </AppModal>

            <AppModal
                open={Boolean(recoverJobId)}
                title="尝试取回并继续制作"
                onCancel={() => !busy && setRecoverJobId("")}
                footer={
                    <div className="flex justify-end gap-2">
                        <Button disabled={busy} onClick={() => setRecoverJobId("")}>
                            取消
                        </Button>
                        <Button
                            type="primary"
                            loading={busy}
                            onClick={() => {
                                const targetId = recoverJobId;
                                setRecoverJobId("");
                                if (targetId) onRecover(targetId);
                            }}
                        >
                            确认取回并继续
                        </Button>
                    </div>
                }
            >
                <p className="text-[var(--fs-body)] leading-relaxed text-muted-foreground">
                    系统将优先查询已记录的上游任务结果，并继续执行尚未提交的步骤。如果某步骤上游提交结果不明，系统会拒绝自动重提，避免重复扣费。
                </p>
            </AppModal>
        </section>
    );
}


export function ImageApproval({ images, shots, busy, total, onApprove }: {
    images: ReplicaAsset[];
    shots: ReplicaShot[];
    busy: boolean;
    total: number;
    onApprove: () => void;
}) {
    const [checked, setChecked] = useState(false);
    return (
        <details className="space-y-3 rounded-lg border border-border bg-surface p-3" onToggle={(event) => {
            if (!event.currentTarget.open) setChecked(false);
        }}>
            <summary className="cursor-pointer py-1 font-medium">人工核对并批准全部 {images.length} 张当前关键帧</summary>
            <div className="grid gap-3 sm:grid-cols-2">
                {images.map((item) => (
                    <figure key={item.step}>
                        <a href={resourceFileUrl(item.resourceId)} target="_blank" rel="noreferrer">
                            <img alt={formatStepName(item.step, shots)} src={resourceFileUrl(item.resourceId)} loading="lazy" className="max-h-72 w-full object-contain" />
                        </a>
                        <figcaption>{formatStepName(item.step, shots)}</figcaption>
                    </figure>
                ))}
            </div>
            <label className="flex items-start gap-2">
                <input type="checkbox" name="approveAllFrames" checked={checked} disabled={busy} onChange={(e) => setChecked(e.target.checked)} />
                我已核对全部当前关键帧并批准使用。视频仍需通过复核。
            </label>
            <Button htmlType="button" disabled={busy || !checked} onClick={() => {
                if (checked && !busy) { setChecked(false); onApprove(); }
            }}>批准并补跑 · 最多 {total} 积分</Button>
        </details>
    );
}
