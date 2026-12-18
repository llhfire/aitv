import { EmptyState } from "@/components/ui/product/empty-state";
import type {
    AdminAnalyticsDailyTrend,
    AdminAnalyticsFailureReason,
    AdminAnalyticsModelBreakdown,
    AdminAnalyticsScenarioBreakdown,
    AdminAnalyticsTopConsumer,
} from "@/services/api/creative-admin";

import { AdminStatusBadge, AdminTable, type AdminColumn } from "./admin-shared";
import { formatAccountType, formatCredits, formatNumber } from "./admin-utils";

function shortDate(value: string): string {
    const parts = value.split("-");
    return parts.length >= 3 ? `${parts[1]}-${parts[2]}` : value;
}

export function DailyTrendChart({ trend }: { trend: AdminAnalyticsDailyTrend[] }) {
    if (trend.length === 0) {
        return (
            <EmptyState
                size="compact"
                title="暂无趋势数据"
                description="所选时间区间内没有每日任务或积分消耗记录。"
            />
        );
    }
    const maxTasks = Math.max(1, ...trend.map((point) => point.tasksTotal));
    const maxCredits = Math.max(1, ...trend.map((point) => point.creditsConsumed));
    return (
        <div className="flex flex-col gap-3">
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                <span className="inline-flex items-center gap-1.5">
                    <span aria-hidden className="size-2 shrink-0 rounded-sm bg-status-loading" />
                    每日任务吞吐
                </span>
                <span className="inline-flex items-center gap-1.5">
                    <span aria-hidden className="size-2 shrink-0 rounded-sm bg-status-success" />
                    每日积分消耗
                </span>
                <span>柱高各自按区间峰值归一化</span>
            </div>
            <div
                role="list"
                aria-label="每日吞吐与积分消耗趋势"
                className="flex items-end gap-1 overflow-x-auto pb-1"
            >
                {trend.map((point) => {
                    const taskHeight = Math.max(2, Math.round((point.tasksTotal / maxTasks) * 100));
                    const creditHeight =
                        point.creditsConsumed > 0
                            ? Math.max(2, Math.round((point.creditsConsumed / maxCredits) * 100))
                            : 0;
                    const dateLabel = point.date || "未知日期";
                    const description = `${dateLabel}：任务 ${formatNumber(point.tasksTotal)}，成功 ${formatNumber(point.tasksSucceeded)}，失败 ${formatNumber(point.tasksFailed)}，消耗 ${formatNumber(point.creditsConsumed)} 积分，新增用户 ${formatNumber(point.newUsers)}`;
                    return (
                        <div
                            key={point.date}
                            role="listitem"
                            aria-label={description}
                            title={description}
                            className="flex min-w-[30px] flex-1 flex-col items-center gap-1.5 rounded-md px-0.5 py-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                            tabIndex={0}
                        >
                            <div className="flex h-28 w-full items-end justify-center gap-0.5" aria-hidden>
                                <div
                                    className="w-1/2 max-w-2.5 rounded-t-sm bg-status-loading"
                                    style={{ height: `${taskHeight}%` }}
                                />
                                <div
                                    className="w-1/2 max-w-2.5 rounded-t-sm bg-status-success"
                                    style={{ height: `${creditHeight}%` }}
                                />
                            </div>
                            <span className="max-w-full whitespace-nowrap text-[var(--fs-caption)] leading-[16px] tabular-nums text-muted-foreground">
                                {shortDate(point.date)}
                            </span>
                        </div>
                    );
                })}
            </div>
        </div>
    );
}

export type BreakdownBarItem = {
    key: string;
    label: string;
    value: number;
    valueLabel: string;
    detail?: string;
};

export function BreakdownBarList({
    items,
    emptyTitle = "暂无分布数据",
    emptyDescription = "所选时间区间内没有可展示的消耗记录。",
    tone = "info",
}: {
    items: BreakdownBarItem[];
    emptyTitle?: string;
    emptyDescription?: string;
    tone?: "info" | "success" | "error";
}) {
    if (items.length === 0) {
        return <EmptyState size="compact" title={emptyTitle} description={emptyDescription} />;
    }
    const max = Math.max(1, ...items.map((item) => Math.max(0, item.value)));
    const fill =
        tone === "error" ? "var(--status-error)" : tone === "success" ? "var(--status-success)" : "var(--status-loading)";
    return (
        <ul className="flex flex-col gap-3" aria-label="占比分布条形列表">
            {items.map((item) => {
                const widthPct = Math.max(item.value > 0 ? 2 : 0, Math.min(100, Math.round((Math.max(0, item.value) / max) * 100)));
                return (
                    <li key={item.key} className="min-w-0">
                        <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 text-[var(--fs-caption)] leading-[18px]">
                            <span className="min-w-0 font-medium text-foreground [overflow-wrap:anywhere]">{item.label}</span>
                            <span className="shrink-0 tabular-nums text-foreground">
                                {item.valueLabel}
                                {item.detail ? (
                                    <span className="ml-2 font-normal text-muted-foreground">{item.detail}</span>
                                ) : null}
                            </span>
                        </div>
                        <div className="mt-1.5 h-2 w-full overflow-hidden rounded-full bg-surface-secondary" aria-hidden>
                            <div
                                className="h-full rounded-full transition-[width]"
                                style={{ width: `${widthPct}%`, backgroundColor: fill }}
                            />
                        </div>
                    </li>
                );
            })}
        </ul>
    );
}

export function ScenarioBreakdownChart({ items }: { items: AdminAnalyticsScenarioBreakdown[] }) {
    const totalCredits = items.reduce((sum, item) => sum + Math.max(0, item.credits), 0);
    const bars: BreakdownBarItem[] = items.map((item) => {
        const share = totalCredits > 0 ? (item.credits / totalCredits) * 100 : 0;
        return {
            key: item.category || item.label,
            label: item.label || item.category || "未分类场景",
            value: item.credits,
            valueLabel: `${formatNumber(item.credits)} 积分`,
            detail: `${formatNumber(item.tasks)} 任务 · ${formatPercentSimple(share)}`,
        };
    });
    return (
        <BreakdownBarList
            items={bars}
            tone="info"
            emptyTitle="暂无场景消耗数据"
            emptyDescription="所选时间区间内四个业务场景均无积分消耗记录。"
        />
    );
}

export function ModelBreakdownChart({ models }: { models: AdminAnalyticsModelBreakdown[] }) {
    const bars: BreakdownBarItem[] = [...models]
        .sort((left, right) => right.tasks - left.tasks)
        .map((model) => ({
            key: model.model || "unknown",
            label: model.model || "未知模型",
            value: model.tasks,
            valueLabel: `${formatNumber(model.tasks)} 任务`,
            detail: `成功 ${formatNumber(model.succeeded)} · 失败 ${formatNumber(model.failed)}`,
        }));
    return (
        <BreakdownBarList
            items={bars}
            tone="success"
            emptyTitle="暂无模型调用数据"
            emptyDescription="所选时间区间内没有模型任务记录。"
        />
    );
}

export function FailureReasonsChart({ reasons }: { reasons: AdminAnalyticsFailureReason[] }) {
    const bars: BreakdownBarItem[] = [...reasons]
        .sort((left, right) => right.count - left.count)
        .slice(0, 10)
        .map((reason, index) => ({
            key: `${reason.reason}-${index}`,
            label: reason.reason || "未知失败原因",
            value: reason.count,
            valueLabel: `${formatNumber(reason.count)} 次`,
        }));
    return (
        <BreakdownBarList
            items={bars}
            tone="error"
            emptyTitle="暂无失败记录"
            emptyDescription="所选时间区间内没有失败任务。"
        />
    );
}

function formatPercentSimple(value: number): string {
    if (!Number.isFinite(value)) return "—";
    return `${value.toFixed(1)}%`;
}

export function TopConsumersTable({ consumers }: { consumers: AdminAnalyticsTopConsumer[] }) {
    const columns: Array<AdminColumn<AdminAnalyticsTopConsumer>> = [
        {
            key: "rank",
            header: "排名",
            cell: (_consumer, index) => (
                <span className="tabular-nums text-muted-foreground">#{index + 1}</span>
            ),
        },
        {
            key: "account",
            header: "用户名 / 账号",
            cell: (consumer) => (
                <div className="min-w-[130px]">
                    <p className="text-[var(--fs-caption)] font-medium leading-[18px] text-foreground [overflow-wrap:anywhere]">
                        {consumer.username || consumer.accountId || "—"}
                    </p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {consumer.accountId || "—"}
                    </p>
                </div>
            ),
        },
        {
            key: "type",
            header: "账号类型 / 企业",
            cell: (consumer) => (
                <div className="min-w-[110px]">
                    <AdminStatusBadge tone={consumer.accountType === "enterprise" ? "info" : "neutral"}>
                        {formatAccountType(consumer.accountType)}
                    </AdminStatusBadge>
                    {consumer.orgName ? (
                        <p className="mt-1 text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                            {consumer.orgName}
                        </p>
                    ) : null}
                </div>
            ),
        },
        {
            key: "credits",
            header: "消耗积分",
            align: "right",
            cell: (consumer) => (
                <span className="whitespace-nowrap tabular-nums text-foreground">
                    {formatCredits(consumer.creditsConsumed)}
                </span>
            ),
        },
        {
            key: "tasks",
            header: "任务数",
            align: "right",
            cell: (consumer) => (
                <span className="whitespace-nowrap tabular-nums text-foreground">
                    {formatNumber(consumer.taskCount)}
                </span>
            ),
        },
    ];
    return (
        <AdminTable
            caption="Top20 高价值客户"
            columns={columns}
            rows={consumers}
            rowKey={(consumer) => consumer.accountId || consumer.username}
            emptyTitle="暂无高价值客户"
            emptyDescription="所选时间区间内暂无客户消耗记录。"
        />
    );
}
