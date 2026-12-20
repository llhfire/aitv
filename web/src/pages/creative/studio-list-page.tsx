import { Button } from "antd";
import { Film, Loader2, Music, Plus, RotateCcw, Search, Trash2 } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router";

import { CreativeJobGeneratingStatus } from "@/components/creative/creative-job-generating-status";
import { formatJobMode, formatJobSpec } from "@/components/creative/creative-job-meta";
import { CORE_STUDIOS, ONECLICK_ACTIVE_POLL_INTERVAL_MS, ONECLICK_STATUS_LABELS } from "@/components/creative/creative-studio-constants";
import { PageHeader, PaginationBar, WorkspacePage } from "@/components/layout/workspace-page";
import { StatusBadge } from "@/components/ui/base/badges";
import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import { resourceFileUrl } from "@/services/api/resources";
import {
    errorMessageOf,
    hideOneClickJob,
    isActiveOneClickStatus,
    listOneClickJobsPage,
    restoreOneClickJob,
    type CoreStudioKind,
    type OneClickJob,
} from "@/services/api/creative-oneclick";
import { formatStudioTime } from "@/components/creative/creative-studio-constants";

type ListFilter = "all" | "active" | "completed" | "failed" | "needs_attention" | "archived";

const FILTER_OPTIONS: Array<{ value: ListFilter; label: string }> = [
    { value: "all", label: "全部" },
    { value: "active", label: "进行中" },
    { value: "completed", label: "已完成" },
    { value: "failed", label: "失败" },
    { value: "needs_attention", label: "待核对" },
    { value: "archived", label: "已归档" },
];

function statusTone(job: OneClickJob): "neutral" | "success" | "warning" | "error" | "loading" {
    if (job.status === "completed") return "success";
    if (isActiveOneClickStatus(job.status)) return "loading";
    if (job.status === "needs_attention" || job.status === "upstream_failed") return "warning";
    if (job.status === "failed") return "error";
    return "neutral";
}

function JobCard({ job, busy, onArchive, archived = false }: { job: OneClickJob; busy: boolean; onArchive: (id: string) => void; archived?: boolean }) {
    const detailPath = `${CORE_STUDIOS.find((item) => item.kind === job.kind)?.path || "/tasks"}/${encodeURIComponent(job.id)}`;
    const coverId = job.coverResourceId || "";
    const isAudio = job.kind === "voice-only";
    const isActive = isActiveOneClickStatus(job.status);
    const modeLabel = formatJobMode(job.kind, job.mode);
    const spec = formatJobSpec(job);
    const canArchive = !archived && (job.status === "completed" || job.status === "failed");
    return (
        <article className="flex min-w-0 flex-col overflow-hidden rounded-xl border border-border bg-surface transition-colors hover:border-primary/50" data-state={statusTone(job)}>
            <Link
                to={detailPath}
                className="relative flex aspect-video w-full items-center justify-center overflow-hidden bg-surface-secondary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                aria-label={`查看任务 ${job.title || "未命名任务"}`}
            >
                {coverId && !isAudio ? (
                    <video
                        src={`${resourceFileUrl(coverId)}#t=0.1`}
                        muted
                        playsInline
                        preload="metadata"
                        className="h-full w-full object-contain"
                        aria-hidden
                    />
                ) : isActive ? (
                    <CreativeJobGeneratingStatus kind={job.kind} compact />
                ) : (
                    <span className="flex h-full w-full items-center justify-center text-muted-foreground">
                        {coverId ? <Music className="size-8" aria-hidden /> : <Film className="size-8" aria-hidden />}
                    </span>
                )}
            </Link>
            <div className="flex flex-1 flex-col gap-2 p-3.5">
                <div className="min-w-0 space-y-1">
                    <Link
                        to={detailPath}
                        className="block truncate text-[var(--fs-body)] font-medium text-foreground hover:underline focus-visible:outline-none focus-visible:underline"
                        title={job.title || "未命名任务"}
                    >
                        {job.title?.trim() || "未命名任务"}
                    </Link>
                    {job.summary ? (
                        <p className="line-clamp-2 text-[var(--fs-caption)] leading-5 text-muted-foreground" title={job.summary}>
                            {job.summary}
                        </p>
                    ) : null}
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                    <StatusBadge tone={statusTone(job)}>
                        {ONECLICK_STATUS_LABELS[job.status] || job.status}
                    </StatusBadge>
                    {modeLabel ? (
                        <span className="rounded-md border border-border bg-surface-secondary px-1.5 py-0.5 text-[var(--fs-caption)] text-muted-foreground">
                            {modeLabel}
                        </span>
                    ) : null}
                    {spec ? (
                        <span className="rounded-md border border-border bg-surface-secondary px-1.5 py-0.5 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                            {spec}
                        </span>
                    ) : null}
                </div>
                <div className="flex flex-wrap items-center justify-between gap-2 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                    <span>创建于 {formatStudioTime(job.createdAt)}</span>
                    {job.creditTotal ? <span>已用 {job.creditTotal} 积分</span> : null}
                </div>
                <div className="mt-auto flex items-center justify-between gap-2 pt-1">
                    <Link
                        to={detailPath}
                        className="inline-flex h-8 flex-1 items-center justify-center rounded-lg border border-border bg-surface px-3 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    >
                        查看详情
                    </Link>
                    {canArchive ? (
                        <button
                            type="button"
                            disabled={busy}
                            onClick={() => onArchive(job.id)}
                            aria-label={`归档任务 ${job.title || "未命名任务"}`}
                            title="归档"
                            className="inline-flex size-8 shrink-0 items-center justify-center rounded-lg border border-border bg-surface text-muted-foreground transition-colors hover:bg-surface-hover hover:text-foreground disabled:opacity-50"
                        >
                            <Trash2 className="size-3.5" aria-hidden />
                        </button>
                    ) : null}
                </div>
            </div>
        </article>
    );
}

export default function StudioListPage({ kind }: { kind: CoreStudioKind }) {
    const meta = useMemo(() => CORE_STUDIOS.find((item) => item.kind === kind)!, [kind]);
    const navigate = useNavigate();
    const [filter, setFilter] = useState<ListFilter>("all");
    const [searchInput, setSearchInput] = useState("");
    const [query, setQuery] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(12);
    const [jobs, setJobs] = useState<OneClickJob[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");
    const [notice, setNotice] = useState("");
    const [busyId, setBusyId] = useState("");
    const requestSeq = useRef(0);

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setQuery(searchInput.trim());
            setPage(1);
        }, 350);
        return () => window.clearTimeout(timer);
    }, [searchInput]);

    useEffect(() => {
        setFilter("all");
        setSearchInput("");
        setQuery("");
        setPage(1);
        setNotice("");
    }, [kind]);

    const fetchJobs = useCallback(
        async (options: { silent?: boolean; signal?: AbortSignal } = {}) => {
            const seq = ++requestSeq.current;
            if (!options.silent) {
                setLoading(true);
                setError("");
            }
            try {
                const hidden = filter === "archived";
                const result = await listOneClickJobsPage({
                    kind,
                    hidden,
                    status: filter === "all" || filter === "archived" ? undefined : filter,
                    q: query || undefined,
                    page,
                    pageSize,
                    signal: options.signal,
                });
                if (seq !== requestSeq.current || options.signal?.aborted) return;
                setJobs(result.jobs);
                setTotal(result.total);
                if (result.total > 0 && (page - 1) * pageSize >= result.total) {
                    setPage(Math.max(1, Math.ceil(result.total / pageSize)));
                }
            } catch (err) {
                if (options.signal?.aborted) return;
                if (!options.silent) setError(errorMessageOf(err, "任务列表加载失败"));
            } finally {
                if (!options.silent && seq === requestSeq.current) setLoading(false);
            }
        },
        [filter, kind, page, pageSize, query],
    );

    useEffect(() => {
        const controller = new AbortController();
        void fetchJobs({ signal: controller.signal });
        return () => controller.abort();
    }, [fetchJobs]);

    const hasActive = useMemo(() => jobs.some((job) => isActiveOneClickStatus(job.status)), [jobs]);
    useEffect(() => {
        if (filter === "archived" || !hasActive) return;
        const timer = window.setInterval(() => {
            void fetchJobs({ silent: true });
        }, ONECLICK_ACTIVE_POLL_INTERVAL_MS);
        return () => window.clearInterval(timer);
    }, [fetchJobs, filter, hasActive]);

    function handleSearchSubmit(event: FormEvent) {
        event.preventDefault();
        setQuery(searchInput.trim());
        setPage(1);
    }

    async function handleArchive(jobId: string) {
        setBusyId(jobId);
        try {
            await hideOneClickJob(jobId);
            setNotice("任务已归档，可在“已归档”中恢复。");
            await fetchJobs({ silent: true });
        } catch (err) {
            setError(errorMessageOf(err, "归档失败"));
        } finally {
            setBusyId("");
        }
    }

    async function handleRestore(jobId: string) {
        setBusyId(jobId);
        try {
            await restoreOneClickJob(jobId);
            setNotice("任务已恢复到正常列表。");
            await fetchJobs({ silent: true });
        } catch (err) {
            setError(errorMessageOf(err, "恢复失败"));
        } finally {
            setBusyId("");
        }
    }

    const hasFilters = Boolean(query) || filter !== "all";
    const isEmptyArchived = filter === "archived";
    const showReset = isEmptyArchived || hasFilters;
    const emptyTitle = isEmptyArchived ? "暂无已归档任务" : hasFilters ? "没有符合条件的任务" : `还没有${meta.shortTitle}任务`;
    const emptyDescription =
        showReset ? "可以调整搜索关键词或筛选条件后再试。" : meta.description;
    function resetFilters() {
        setSearchInput("");
        setQuery("");
        setFilter("all");
        setPage(1);
    }

    return (
        <WorkspacePage>
            <PageHeader
                title={meta.title}
                description={meta.description}
                actions={
                    <div className="flex flex-wrap items-center gap-2">
                        <Link
                            to="/tasks"
                            className="inline-flex h-8 items-center rounded-lg border border-border bg-surface px-3 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                        >
                            前往任务中心
                        </Link>
                        <Button type="primary" icon={<Plus className="size-4" />} onClick={() => navigate(`${meta.path}/new`)}>
                            新建创作
                        </Button>
                    </div>
                }
            />

            <div className="mt-4 space-y-3">
                {notice ? (
                    <Callout tone="info" onClose={() => setNotice("")}>
                        <span role="status" aria-live="polite">{notice}</span>
                    </Callout>
                ) : null}

                <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
                    <form onSubmit={handleSearchSubmit} className="relative w-full max-w-sm" role="search">
                        <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
                        <input
                            value={searchInput}
                            onChange={(event) => setSearchInput(event.target.value)}
                            placeholder={`搜索${meta.shortTitle}任务标题或要求`}
                            aria-label="搜索任务"
                            className="h-9 w-full rounded-lg border border-input bg-background pl-9 pr-3 text-[var(--fs-caption)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none"
                        />
                    </form>
                    <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="按任务状态筛选">
                        {FILTER_OPTIONS.map((option) => (
                            <button
                                key={option.value}
                                type="button"
                                aria-pressed={filter === option.value}
                                onClick={() => {
                                    setFilter(option.value);
                                    setPage(1);
                                }}
                                className={cn(
                                    "rounded-lg border px-2.5 py-1.5 text-[var(--fs-caption)] font-medium transition-colors",
                                    filter === option.value
                                        ? "border-primary bg-primary/10 text-primary"
                                        : "border-border bg-surface text-muted-foreground hover:bg-surface-hover hover:text-foreground",
                                )}
                            >
                                {option.label}
                            </button>
                        ))}
                    </div>
                </div>

                {error ? (
                    <Callout
                        tone="error"
                        title="任务列表加载失败"
                        action={
                            <Button size="small" onClick={() => void fetchJobs()}>
                                重试
                            </Button>
                        }
                    >
                        {error}
                    </Callout>
                ) : null}

                {loading ? (
                    <div role="status" className="flex items-center gap-2 py-16 text-[var(--fs-body)] text-muted-foreground">
                        <Loader2 className="size-4 animate-spin" aria-hidden />
                        正在加载任务列表…
                    </div>
                ) : jobs.length === 0 && !error ? (
                    <div className="rounded-xl border border-border bg-surface p-4 sm:p-5">
                        <EmptyState
                            icon={Film}
                            title={emptyTitle}
                            description={emptyDescription}
                            action={
                                showReset ? (
                                    <Button icon={<RotateCcw className="size-3.5" />} onClick={resetFilters}>
                                        重置筛选
                                    </Button>
                                ) : (
                                    <Button type="primary" icon={<Plus className="size-4" />} onClick={() => navigate(`${meta.path}/new`)}>
                                        新建第一个任务
                                    </Button>
                                )
                            }
                        />
                    </div>
                ) : (
                    <>
                        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
                            {jobs.map((job) =>
                                filter === "archived" ? (
                                    <div key={job.id} className="relative">
                                        <JobCard job={job} busy={busyId === job.id} onArchive={handleArchive} archived />
                                        <button
                                            type="button"
                                            disabled={busyId === job.id}
                                            onClick={() => void handleRestore(job.id)}
                                            className="absolute right-3 top-3 z-10 rounded-md border border-border bg-surface/95 px-2 py-1 text-[var(--fs-caption)] font-medium text-foreground shadow-sm transition-colors hover:bg-surface-hover disabled:opacity-50"
                                        >
                                            恢复
                                        </button>
                                    </div>
                                ) : (
                                    <JobCard key={job.id} job={job} busy={busyId === job.id} onArchive={handleArchive} />
                                ),
                            )}
                        </div>
                        <PaginationBar
                            current={page}
                            pageSize={pageSize}
                            total={total}
                            pageSizeOptions={[12, 24, 48]}
                            itemLabel="条任务"
                            onChange={(nextPage, nextSize) => {
                                setPage(nextPage);
                                setPageSize(nextSize);
                            }}
                        />
                    </>
                )}
            </div>
        </WorkspacePage>
    );
}
