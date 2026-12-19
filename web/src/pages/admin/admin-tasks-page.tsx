import { Button, Input, Select } from "antd";
import {
    Activity,
    Clock,
    Hourglass,
    RotateCw,
    Search,
    ShieldAlert,
    TriangleAlert,
    XCircle,
} from "lucide-react";
import { useEffect, useState } from "react";

import { Switch } from "@/components/ui/base/switch";
import { Callout } from "@/components/ui/product/callout";
import type {
    AdminTaskItem,
    AdminTaskSource,
    AdminTasksSummary,
} from "@/services/api/creative-admin";
import { adminTaskAction, listAdminTasks } from "@/services/api/creative-admin";

import { AdminConfirmDialog } from "./admin-dialogs";
import {
    AdminField,
    AdminForbidden,
    AdminModal,
    AdminNotice,
    AdminPage,
    AdminPagination,
    AdminSection,
    AdminStatCard,
    AdminStatusBadge,
    AdminTable,
    freshRequestSignal,
    useAdminQuery,
    type AdminColumn,
    type AdminNoticePayload,
} from "./admin-shared";
import { AdminTaskDiagnosticDrawer } from "./admin-task-drawer";
import {
    ADMIN_TASK_SOURCE_LABELS,
    adminErrorMessage,
    formatDurationSec,
    formatNumber,
    formatStageLabel,
    formatTaskSource,
    formatTaskStatus,
    isActiveTask,
    taskCancelRefundCredits,
    taskOverdueTone,
    taskStatusTone,
} from "./admin-utils";

type TaskStatusFilter = "todo" | "active" | "needs_attention" | "all" | "succeeded" | "failed" | "cancelled";

export function TaskSummaryCards({ summary }: { summary?: AdminTasksSummary | null }) {
    return (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-5">
            <AdminStatCard
                label="待核对（Needs Attention）"
                value={summary ? formatNumber(summary.needsAttention) : "—"}
                detail={
                    summary
                        ? summary.needsAttention > 0
                            ? `预留 ${formatNumber(summary.attentionReservedCredits)} 积分 · 待核对步骤占用 ${formatNumber(summary.attentionInflightCredits)} 积分`
                            : "暂无待核对任务"
                        : "加载中"
                }
                icon={ShieldAlert}
                tone="warning"
            />
            <AdminStatCard
                label="进行中（Running）"
                value={summary ? formatNumber(summary.running) : "—"}
                detail={summary ? `活跃任务合计 ${formatNumber(summary.totalActive)}` : "加载中"}
                icon={Activity}
                tone="info"
            />
            <AdminStatCard
                label="排队中（Queued）"
                value={summary ? formatNumber(summary.queued) : "—"}
                detail="等待调度执行"
                icon={Hourglass}
                tone="warning"
            />
            <AdminStatCard
                label="超时预警（>5分钟）"
                value={summary ? formatNumber(summary.timedOut) : "—"}
                detail="运行超过 5 分钟需关注"
                icon={TriangleAlert}
                tone="warning"
            />
            <AdminStatCard
                label="今日失败"
                value={summary ? formatNumber(summary.failedToday) : "—"}
                detail="今日 0 点以来失败任务"
                icon={XCircle}
                tone="error"
            />
        </div>
    );
}

export function AdminTasksTable({
    tasks,
    loading = false,
    error = "",
    busyTaskId = null,
    onOpen,
    onRecover,
    onCancel,
    onRetry,
}: {
    tasks: AdminTaskItem[];
    loading?: boolean;
    error?: string;
    busyTaskId?: string | null;
    onOpen?: (task: AdminTaskItem) => void;
    onRecover?: (task: AdminTaskItem) => void;
    onCancel?: (task: AdminTaskItem) => void;
    onRetry?: (task: AdminTaskItem) => void;
}) {
    const columns: Array<AdminColumn<AdminTaskItem>> = [
        {
            key: "id",
            header: "任务 ID",
            cell: (task) => (
                <button
                    type="button"
                    onClick={() => onOpen?.(task)}
                    className="max-w-[170px] text-left font-mono text-[var(--fs-caption)] font-medium leading-[18px] text-foreground underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    title={task.id}
                >
                    <span className="[overflow-wrap:anywhere]">{task.id || "—"}</span>
                </button>
            ),
        },
        {
            key: "source",
            header: "来源标签",
            cell: (task) => (
                <AdminStatusBadge tone="info">{formatTaskSource(task.source)}</AdminStatusBadge>
            ),
        },
        {
            key: "stageModel",
            header: "阶段 / 模型",
            cell: (task) => (
                <div className="min-w-[140px]">
                    <p className="text-[var(--fs-caption)] leading-[18px] text-foreground">{formatStageLabel(task.stage)}</p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {task.model || "—"}
                    </p>
                </div>
            ),
        },
        {
            key: "user",
            header: "用户与企业",
            cell: (task) => (
                <div className="min-w-[120px]">
                    <p className="text-[var(--fs-caption)] leading-[18px] text-foreground">{task.username || task.userId || "—"}</p>
                    {task.orgName ? (
                        <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">{task.orgName}</p>
                    ) : (
                        <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">个人</p>
                    )}
                </div>
            ),
        },
        {
            key: "status",
            header: "状态与进度",
            cell: (task) => {
                const progress = Math.max(0, Math.min(100, Math.round(task.progress)));
                return (
                    <div className="min-w-[120px]">
                        <AdminStatusBadge tone={taskStatusTone(task.status)}>{formatTaskStatus(task.status)}</AdminStatusBadge>
                        {task.reservedCredits > 0 ? (
                            <p className="mt-1 text-[var(--fs-caption)] leading-[18px] tabular-nums text-muted-foreground">
                                预留 {formatNumber(task.reservedCredits)} · 已消耗 {formatNumber(task.committedCredits)}
                                {task.inflightCredits > 0 ? ` · 待核对 ${formatNumber(task.inflightCredits)}` : ""}
                            </p>
                        ) : null}
                        {isActiveTask(task.status) ? (
                            <div className="mt-1.5 flex items-center gap-2">
                                <div
                                    className="h-1.5 w-16 overflow-hidden rounded-full bg-surface-tertiary"
                                    role="progressbar"
                                    aria-valuenow={progress}
                                    aria-valuemin={0}
                                    aria-valuemax={100}
                                    aria-label={`任务进度 ${progress}%`}
                                >
                                    <div className="h-full rounded-full bg-status-loading" style={{ width: `${progress}%` }} />
                                </div>
                                <span className="text-[var(--fs-caption)] leading-[18px] tabular-nums text-muted-foreground">{progress}%</span>
                            </div>
                        ) : null}
                    </div>
                );
            },
        },
        {
            key: "duration",
            header: "已耗时",
            cell: (task) => {
                const overdueTone = taskOverdueTone(task);
                return (
                    <div className="min-w-[100px]" data-overdue={overdueTone}>
                        <span
                            className="inline-flex items-center gap-1 whitespace-nowrap text-[var(--fs-caption)] leading-[18px] tabular-nums"
                            style={{
                                color:
                                    overdueTone === "danger"
                                        ? "var(--status-error)"
                                        : overdueTone === "warning"
                                          ? "color-mix(in srgb, var(--status-warning) 62%, var(--foreground))"
                                          : "var(--foreground)",
                            }}
                        >
                            <Clock className="size-3.5 shrink-0" aria-hidden />
                            {formatDurationSec(task.durationSec)}
                        </span>
                        {overdueTone !== "none" ? (
                            <p
                                className="mt-0.5 text-[var(--fs-caption)] leading-[18px] font-medium"
                                style={{
                                    color:
                                        overdueTone === "danger"
                                            ? "var(--status-error)"
                                            : "color-mix(in srgb, var(--status-warning) 62%, var(--foreground))",
                                }}
                            >
                                {overdueTone === "danger" ? "已超时" : "超时预警"}
                            </p>
                        ) : null}
                    </div>
                );
            },
        },
        {
            key: "externalId",
            header: "外部请求 ID",
            cell: (task) =>
                task.externalId ? (
                    <span className="block max-w-[140px] font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {task.externalId}
                    </span>
                ) : (
                    <span className="text-muted-foreground">—</span>
                ),
        },
        {
            key: "error",
            header: "错误信息摘要",
            cell: (task) =>
                task.error ? (
                    <span
                        className={`block max-w-[220px] whitespace-normal text-[var(--fs-caption)] leading-[18px] [overflow-wrap:anywhere] ${
                            task.status === "needs_attention" ? "" : "text-status-error"
                        }`}
                        style={
                            task.status === "needs_attention"
                                ? { color: "color-mix(in srgb, var(--status-warning) 62%, var(--foreground))" }
                                : undefined
                        }
                    >
                        {task.error}
                    </span>
                ) : (
                    <span className="text-muted-foreground">—</span>
                ),
        },
        {
            key: "actions",
            header: "运维干预",
            align: "right",
            cell: (task) => {
                if (!task.canRecover && !task.canCancel && !task.canRetry) {
                    return <span className="text-muted-foreground">—</span>;
                }
                const busy = busyTaskId === task.id;
                return (
                    <div className="flex flex-wrap justify-end gap-1.5">
                        {task.canRecover ? (
                            <Button
                                size="small"
                                loading={busy}
                                disabled={Boolean(busyTaskId) && !busy}
                                onClick={() => onRecover?.(task)}
                            >
                                {task.source === "oneclick" && task.status === "needs_attention" ? "尝试取回" : "续取任务"}
                            </Button>
                        ) : null}
                        {task.canCancel ? (
                            <Button
                                size="small"
                                danger
                                disabled={Boolean(busyTaskId)}
                                onClick={() => onCancel?.(task)}
                            >
                                {task.status === "needs_attention" ? "核对后退款" : "取消并退积分"}
                            </Button>
                        ) : null}
                        {task.canRetry ? (
                            <Button
                                size="small"
                                disabled={Boolean(busyTaskId)}
                                onClick={() => onRetry?.(task)}
                            >
                                重试任务
                            </Button>
                        ) : null}
                    </div>
                );
            },
        },
    ];

    return (
        <AdminTable
            caption="实时任务监控列表"
            columns={columns}
            rows={tasks}
            rowKey={(task) => task.id}
            loading={loading}
            error={error}
            emptyTitle="暂无任务"
            emptyDescription="当前筛选条件下没有任务记录。"
            onRowClick={onOpen}
        />
    );
}

function CancelTaskDialog({
    task,
    onClose,
    onDone,
}: {
    task: AdminTaskItem | null;
    onClose: () => void;
    onDone: (notice: AdminNoticePayload) => void;
}) {
    const [reason, setReason] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!task) return;
        setReason("");
        setBusy(false);
        setError("");
    }, [task]);

    const needsAttention = task?.status === "needs_attention";
    const refundCredits = task ? taskCancelRefundCredits(task) : 0;
    const showBudget = Boolean(task && task.source === "oneclick" && task.reservedCredits > 0);

    async function handleSubmit() {
        if (!task || busy) return;
        setError("");
        const trimmedReason = reason.trim();
        if (!trimmedReason) {
            setError("请填写取消原因。");
            return;
        }
        setBusy(true);
        try {
            await adminTaskAction(task.source, task.id, "cancel", trimmedReason, freshRequestSignal());
            onDone({
                tone: "success",
                text: refundCredits > 0 ? `任务 ${task.id} 已取消，退回 ${formatNumber(refundCredits)} 积分。` : `任务 ${task.id} 已取消。`,
            });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "取消任务失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={Boolean(task)}
            title={needsAttention ? "核对后取消任务并退积分" : "取消任务并退积分"}
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText={needsAttention ? "确认核对并退款" : "确认取消并退积分"}
            danger
            busy={busy}
            width={480}
        >
            <Callout tone="warning" title={needsAttention ? "待核对任务不可自动重提" : "不可撤销操作"}>
                {needsAttention
                    ? "该任务处于待核对状态，可能包含上游结果不确定的步骤。请先核对上游任务；确认不再取回后，系统将终止任务并退回未消耗的预留积分，已结算阶段不会退回。"
                    : "取消后将立即终止该任务执行并退回已扣积分；请确认已完成排查后再操作。"}
            </Callout>
            {task ? (
                <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    任务 <span className="font-mono text-foreground">{task.id}</span> · {formatTaskSource(task.source)} ·{" "}
                    {formatTaskStatus(task.status)}
                </p>
            ) : null}
            {showBudget && task ? (
                <div className="rounded-lg border border-border bg-surface-secondary p-3 text-[var(--fs-caption)] leading-[18px]">
                    <dl className="grid grid-cols-2 gap-x-4 gap-y-1.5 sm:grid-cols-4">
                        <div>
                            <dt className="text-muted-foreground">预留积分</dt>
                            <dd className="mt-0.5 tabular-nums text-foreground">{formatNumber(task.reservedCredits)}</dd>
                        </div>
                        <div>
                            <dt className="text-muted-foreground">已结算消耗</dt>
                            <dd className="mt-0.5 tabular-nums text-foreground">{formatNumber(task.committedCredits)}</dd>
                        </div>
                        <div>
                            <dt className="text-muted-foreground">待核对占用</dt>
                            <dd className="mt-0.5 tabular-nums text-foreground">{formatNumber(task.inflightCredits)}</dd>
                        </div>
                        <div>
                            <dt className="text-muted-foreground">本次退回</dt>
                            <dd className="mt-0.5 font-medium tabular-nums text-foreground">{formatNumber(refundCredits)}</dd>
                        </div>
                    </dl>
                    {task.inflightCredits > 0 && !needsAttention ? (
                        <p className="mt-2 text-muted-foreground">
                            有 {formatNumber(task.inflightCredits)} 积分的上游步骤仍在执行，此时提交取消会被拒绝；请等待步骤结束，或待任务进入待核对状态后再处理。
                        </p>
                    ) : null}
                    {task.inflightCredits > 0 && needsAttention ? (
                        <p className="mt-2 text-muted-foreground">
                            退回金额包含 {formatNumber(task.inflightCredits)} 积分上游状态待核对步骤；确认退款后不再保留该步骤的追回额度。
                        </p>
                    ) : null}
                </div>
            ) : null}
            <AdminField label="取消原因（必填）" htmlFor="admin-task-cancel-reason">
                <Input.TextArea
                    id="admin-task-cancel-reason"
                    rows={3}
                    maxLength={200}
                    showCount
                    value={reason}
                    onChange={(event) => setReason(event.target.value)}
                    placeholder="例如：上游持续超时，人工取消并退积分"
                    aria-label="任务取消原因"
                />
            </AdminField>
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export default function AdminTasksPage() {
    const [statusFilter, setStatusFilter] = useState<TaskStatusFilter>("todo");
    const [source, setSource] = useState<"" | AdminTaskSource>("");
    const [queryDraft, setQueryDraft] = useState("");
    const [query, setQuery] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [autoRefresh, setAutoRefresh] = useState(true);
    const [notice, setNotice] = useState<AdminNoticePayload | null>(null);
    const [recoveringId, setRecoveringId] = useState<string | null>(null);
    const [cancelTarget, setCancelTarget] = useState<AdminTaskItem | null>(null);
    const [retryTarget, setRetryTarget] = useState<AdminTaskItem | null>(null);
    const [retryBusy, setRetryBusy] = useState(false);
    const [drawerTask, setDrawerTask] = useState<AdminTaskItem | null>(null);

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setQuery(queryDraft.trim());
            setPage(1);
        }, 300);
        return () => window.clearTimeout(timer);
    }, [queryDraft]);

    const result = useAdminQuery(
        (signal) =>
            listAdminTasks(
                {
                    status: statusFilter === "all" ? undefined : statusFilter,
                    source: source || undefined,
                    query: query || undefined,
                    page,
                    pageSize,
                },
                signal,
            ),
        [statusFilter, source, query, page, pageSize],
        "任务列表加载失败，请稍后重试。",
    );

    useEffect(() => {
        if (!autoRefresh) return;
        const timer = window.setInterval(() => result.reload(), 5000);
        return () => window.clearInterval(timer);
    }, [autoRefresh, result.reload]);

    if (result.forbidden) {
        return (
            <AdminPage title="任务监控" description="统一监控来自画布生成、一键创作与达人带货的实时任务。">
                <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看任务监控数据。" />
            </AdminPage>
        );
    }

    const tasks = result.data?.tasks ?? [];
    const total = result.data?.total ?? 0;
    const summary = result.data?.summary ?? null;

    async function handleRecover(task: AdminTaskItem) {
        if (recoveringId) return;
        setRecoveringId(task.id);
        try {
            await adminTaskAction(task.source, task.id, "recover", undefined, freshRequestSignal());
            setNotice({
                tone: "success",
                text:
                    task.source === "oneclick"
                        ? `任务 ${task.id} 已重新排队，正在按已记录的上游结果尝试取回。`
                        : `任务 ${task.id} 已执行续取。`,
            });
            result.reload();
        } catch (caught) {
            setNotice({ tone: "error", text: adminErrorMessage(caught, "任务续取失败，请稍后重试。") });
        } finally {
            setRecoveringId(null);
        }
    }

    async function handleRetry() {
        if (!retryTarget || retryBusy) return;
        setRetryBusy(true);
        try {
            await adminTaskAction(retryTarget.source, retryTarget.id, "retry", undefined, freshRequestSignal());
            setNotice({ tone: "success", text: `任务 ${retryTarget.id} 已重新提交重试。` });
            if (drawerTask?.id === retryTarget.id) setDrawerTask(null);
            setRetryTarget(null);
            result.reload();
        } finally {
            setRetryBusy(false);
        }
    }

    return (
        <AdminPage
            title="任务监控"
            description="统一监控来自画布生成、一键创作与达人带货的实时任务，支持待核对任务安全取回、核对后退款与人工重试。"
        >
            <AdminNotice notice={notice} onClose={() => setNotice(null)} />

            <TaskSummaryCards summary={summary} />

            <AdminSection
                title="任务列表"
                description={`共 ${total} 个任务${
                    statusFilter === "todo"
                        ? "（当前仅看待处理）"
                        : statusFilter === "active"
                          ? "（当前仅看进行中）"
                          : statusFilter === "needs_attention"
                            ? "（当前仅看待核对）"
                            : ""
                }`}
            >
                <div className="flex flex-wrap items-center gap-2">
                    <Select
                        value={statusFilter}
                        aria-label="任务状态筛选"
                        className="w-[220px]"
                        options={[
                            { value: "todo", label: "待处理（含待核对）" },
                            { value: "needs_attention", label: "待核对（needs_attention）" },
                            { value: "active", label: "仅看进行中（active）" },
                            { value: "all", label: "全部状态" },
                            { value: "succeeded", label: "成功" },
                            { value: "failed", label: "失败" },
                            { value: "cancelled", label: "已取消" },
                        ]}
                        onChange={(value) => {
                            setStatusFilter(value as TaskStatusFilter);
                            setPage(1);
                        }}
                    />
                    <Select
                        value={source || "all"}
                        aria-label="任务来源筛选"
                        className="w-[140px]"
                        options={[
                            { value: "all", label: "全部来源" },
                            ...Object.entries(ADMIN_TASK_SOURCE_LABELS).map(([value, label]) => ({ value, label })),
                        ]}
                        onChange={(value) => {
                            setSource(value === "all" ? "" : (value as AdminTaskSource));
                            setPage(1);
                        }}
                    />
                    <Input
                        value={queryDraft}
                        onChange={(event) => setQueryDraft(event.target.value)}
                        allowClear
                        prefix={<Search className="size-4 text-muted-foreground" aria-hidden />}
                        placeholder="搜索任务 ID / 用户 / 模型 / 外部 ID"
                        aria-label="搜索任务"
                        className="w-full sm:w-[260px]"
                    />
                    <label className="inline-flex min-h-9 items-center gap-2 text-[var(--fs-caption)] text-muted-foreground">
                        <Switch
                            checked={autoRefresh}
                            onChange={setAutoRefresh}
                            size="sm"
                            aria-label="5 秒自动刷新"
                        />
                        <span>5 秒自动刷新</span>
                    </label>
                    <Button
                        icon={<RotateCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                        loading={result.loading && !result.initialLoading}
                        onClick={result.reload}
                    >
                        手动刷新
                    </Button>
                </div>
                {result.error && tasks.length > 0 ? (
                    <div className="mt-3">
                        <Callout tone="error">{result.error}</Callout>
                    </div>
                ) : null}
                <div className="mt-3">
                    <AdminTasksTable
                        tasks={tasks}
                        loading={result.initialLoading}
                        error={tasks.length === 0 ? result.error : ""}
                        busyTaskId={recoveringId}
                        onOpen={setDrawerTask}
                        onRecover={(task) => void handleRecover(task)}
                        onCancel={setCancelTarget}
                        onRetry={setRetryTarget}
                    />
                </div>
                <AdminPagination
                    page={page}
                    pageSize={pageSize}
                    total={total}
                    label="任务列表分页"
                    onChange={(nextPage, nextPageSize) => {
                        setPage(nextPageSize === pageSize ? nextPage : 1);
                        setPageSize(nextPageSize);
                    }}
                />
            </AdminSection>

            <CancelTaskDialog
                task={cancelTarget}
                onClose={() => setCancelTarget(null)}
                onDone={(nextNotice) => {
                    setNotice(nextNotice);
                    if (cancelTarget && drawerTask?.id === cancelTarget.id) setDrawerTask(null);
                    result.reload();
                }}
            />
            <AdminConfirmDialog
                open={Boolean(retryTarget)}
                title="重试任务"
                description={
                    retryTarget
                        ? `确认重试任务 ${retryTarget.id}（${formatTaskSource(retryTarget.source)}）？将重新发起该任务的上游生成。`
                        : undefined
                }
                confirmText="确认重试"
                busy={retryBusy}
                onClose={() => setRetryTarget(null)}
                onConfirm={handleRetry}
            />
            <AdminTaskDiagnosticDrawer task={drawerTask} onClose={() => setDrawerTask(null)} />
        </AdminPage>
    );
}
