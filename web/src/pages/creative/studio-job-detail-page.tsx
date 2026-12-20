import { Button } from "antd";
import { ArrowLeft, CopyPlus, Loader2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";

import { CreativeJobStatusPanel } from "@/components/creative/creative-job-status-panel";
import { hasCopyableSummary, inputSummaryRows } from "@/components/creative/creative-job-meta";
import { CORE_STUDIOS, formatStudioTime, ONECLICK_ACTIVE_POLL_INTERVAL_MS } from "@/components/creative/creative-studio-constants";
import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { Callout } from "@/components/ui/product/callout";
import {
    errorMessageOf,
    getOneClickJobDetail,
    getOneClickJobHistory,
    hideOneClickJob,
    isActiveOneClickStatus,
    recoverOneClickJob,
    resumeOneClickJob,
    type CoreStudioKind,
    type OneClickJobDetail,
    type OneClickJobHistory,
    type ResumeOptions,
} from "@/services/api/creative-oneclick";
import { ReplicaTrial, trialTargets } from "./replica-trial";
import { canResumeReferenceReview, ReferenceReviewResume } from "./reference-review-resume";

export default function StudioJobDetailPage({ kind }: { kind: CoreStudioKind }) {
    const { jobId = "" } = useParams();
    return <StudioJobDetail key={jobId} kind={kind} jobId={jobId} />;
}

function StudioJobDetail({ kind, jobId }: { kind: CoreStudioKind; jobId: string }) {
    const meta = useMemo(() => CORE_STUDIOS.find((item) => item.kind === kind)!, [kind]);
    const navigate = useNavigate();
    const [detail, setDetail] = useState<OneClickJobDetail | null>(null);
    const [history, setHistory] = useState<OneClickJobHistory | null>(null);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");
    const [notice, setNotice] = useState("");
    const [busy, setBusy] = useState(false);
    const requestSeq = useRef(0);

    const load = useCallback(
        async (options: { silent?: boolean; signal?: AbortSignal } = {}) => {
            if (!jobId) return;
            const seq = ++requestSeq.current;
            if (!options.silent) {
                setLoading(true);
                setError("");
            }
            try {
                const [item, events] = await Promise.all([
                    getOneClickJobDetail(jobId, options.signal),
                    getOneClickJobHistory(jobId, options.signal),
                ]);
                if (seq !== requestSeq.current || options.signal?.aborted) return;
                setDetail(item);
                setHistory(events);
            } catch (err) {
                if (options.signal?.aborted) return;
                if (!options.silent) setError(errorMessageOf(err, "任务详情加载失败"));
            } finally {
                if (!options.silent && seq === requestSeq.current) setLoading(false);
            }
        },
        [jobId],
    );

    useEffect(() => {
        const controller = new AbortController();
        void load({ signal: controller.signal });
        return () => controller.abort();
    }, [load]);

    const jobStatus = detail?.job.status || "";
    useEffect(() => {
        if (!isActiveOneClickStatus(jobStatus)) return;
        const timer = window.setInterval(() => {
            void load({ silent: true });
        }, ONECLICK_ACTIVE_POLL_INTERVAL_MS);
        return () => window.clearInterval(timer);
    }, [jobStatus, load]);

    async function handleAction(action: "resume" | "recover" | "archive", assets?: ResumeOptions) {
        if (busy) return;
        setBusy(true);
        try {
            if (action === "resume") {
                const result = await resumeOneClickJob(jobId, assets);
                setDetail((current) => current ? { ...current, job: result.job, resume: undefined } : null);
                setNotice(assets && "editMask" in assets ? "已提交校正，将复用已生成片段重新复核。"
                    : assets && "approvedImages" in assets ? "已提交关键帧人工批准，视频仍需复核。"
                    : assets && "replicaStep" in assets ? "已提交镜头更新，请查看复核进度。"
                    : "已按未完成步骤提交补跑，已完成分段不会重复扣费。");
                await load({ silent: true });
            } else if (action === "recover") {
                await recoverOneClickJob(jobId);
                setNotice("已请求取回并继续处理，请关注任务进度。");
                await load({ silent: true });
            } else {
                await hideOneClickJob(jobId);
                navigate(meta.path, { replace: true });
            }
        } catch (err) {
            setNotice(errorMessageOf(err, "操作失败，请稍后重试"));
        } finally {
            setBusy(false);
        }
    }

    const job = detail?.job;
    const title = job?.title?.trim() || meta.title;
    const canCopy = hasCopyableSummary(detail?.inputSummary) && !detail?.replicaShots?.some((shot) => shot.sourceIndex);
    const canArchive = job?.status === "completed" || job?.status === "failed";

    return (
        <WorkspacePage>
            <PageHeader
                title={title}
                description={
                    job
                        ? `创建于 ${formatStudioTime(job.createdAt)} · ${meta.title}`
                        : meta.description
                }
                leading={
                    <Link
                        to={meta.path}
                        aria-label={`返回${meta.title}列表`}
                        title={`返回${meta.title}列表`}
                        className="inline-flex size-8 items-center justify-center rounded-lg border border-border bg-surface text-foreground transition-colors hover:bg-surface-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    >
                        <ArrowLeft className="size-4" aria-hidden />
                    </Link>
                }
                actions={
                    <div className="flex flex-wrap items-center gap-2">
                        <Button
                            icon={<CopyPlus className="size-3.5" />}
                            disabled={!canCopy}
                            title={canCopy ? "用该任务的参数新建，素材需要重新选择" : "该任务没有可复制的文字参数"}
                            onClick={() =>
                                navigate(`${meta.path}/new`, {
                                    state: { prefill: detail?.inputSummary },
                                })
                            }
                        >
                            复制参数新建
                        </Button>
                        {canArchive ? (
                            <Button disabled={busy} onClick={() => void handleAction("archive")}>
                                归档任务
                            </Button>
                        ) : null}
                    </div>
                }
            />

            <div className="mt-4 space-y-4">
                {notice ? (
                    <Callout tone="info" onClose={() => setNotice("")}>
                        <span role="status" aria-live="polite">{notice}</span>
                    </Callout>
                ) : null}

                {error ? (
                    <Callout
                        tone="error"
                        title="任务详情加载失败"
                        action={
                            <Button size="small" onClick={() => void load()}>
                                重试
                            </Button>
                        }
                    >
                        {error}
                    </Callout>
                ) : null}

                {loading && !detail ? (
                    <div role="status" className="flex items-center gap-2 py-16 text-[var(--fs-body)] text-muted-foreground">
                        <Loader2 className="size-4 animate-spin" aria-hidden />
                        正在加载任务详情…
                    </div>
                ) : null}

                {detail ? (
                    <CreativeJobStatusPanel
                        title="任务进度与产物"
                        jobs={[detail.job]}
                        selectedJobId={detail.job.id}
                        detail={detail}
                        history={history}
                        showHidden={false}
                        showList={false}
                        showVisibilityToggle={false}
                        busy={busy}
                        onSelectJob={() => undefined}
                        onRefresh={() => void load()}
                        onToggleHidden={() => undefined}
                        onRecover={() => void handleAction("recover")}
                        onHide={() => void handleAction("archive")}
                        onRestore={() => undefined}
                        onResume={(_, options) => void handleAction("resume", options)}
                        replicaTrial={kind === "ad-reference" && detail.job.mode === "replica" && detail.replicaShots
                            && trialTargets(detail.replicaShots).length > 0
                            ? <ReplicaTrial jobId={jobId} shots={detail.replicaShots} busy={busy} /> : null}
                        renderDetails={(current) => {
                            const summaryRows = inputSummaryRows(current.job.kind, current.inputSummary);
                            const correction = kind === "ad-reference" && canResumeReferenceReview(current) ? (
                                <ReferenceReviewResume jobId={jobId} busy={busy} onResume={(assets) => void handleAction("resume", assets)} />
                            ) : null;
                            if (summaryRows.length === 0) return correction;
                            return (
                                <>
                                    {correction}
                                    <div className="rounded-lg border border-border bg-surface p-3">
                                        <h3 className="mb-2 text-[var(--fs-caption)] font-medium text-muted-foreground">任务参数</h3>
                                        <dl className="grid grid-cols-1 gap-x-6 gap-y-2 sm:grid-cols-2">
                                            {summaryRows.map((row) => (
                                                <div key={row.label} className="min-w-0 text-[var(--fs-caption)]">
                                                    <dt className="text-muted-foreground">{row.label}</dt>
                                                    <dd className="mt-0.5 whitespace-pre-wrap break-words text-foreground [overflow-wrap:anywhere]">{row.value}</dd>
                                                </div>
                                            ))}
                                        </dl>
                                    </div>
                                </>
                            );
                        }}
                    />
                ) : null}

                {!loading && !detail && !error ? (
                    <Callout tone="warning" title="任务不存在或已删除">
                        请返回任务列表重新选择。
                    </Callout>
                ) : null}

            </div>
        </WorkspacePage>
    );
}
