import { Button } from "antd";
import {
    Activity,
    Building2,
    Coins,
    Download,
    RefreshCw,
    TrendingUp,
    Users,
    Wallet,
} from "lucide-react";
import { useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";
import type { AdminAnalyticsData, AdminAnalyticsRange } from "@/services/api/creative-admin";
import { adminAnalyticsExportUrl, getAdminAnalytics } from "@/services/api/creative-admin";

import {
    DailyTrendChart,
    FailureReasonsChart,
    ModelBreakdownChart,
    ScenarioBreakdownChart,
    TopConsumersTable,
} from "./admin-analytics-charts";
import {
    ADMIN_SECONDARY_BUTTON_CLASS,
    AdminForbidden,
    AdminLoadingBlock,
    AdminPage,
    AdminSection,
    AdminStatCard,
    MarginBadge,
    useAdminQuery,
} from "./admin-shared";
import {
    ADMIN_ANALYTICS_RANGE_LABELS,
    formatDurationSec,
    formatNumber,
    formatPercent,
    formatYuanFromFen,
    evaluateMarginTone,
} from "./admin-utils";

const RANGE_OPTIONS: Array<{ value: AdminAnalyticsRange; label: string }> = [
    { value: "today", label: ADMIN_ANALYTICS_RANGE_LABELS.today },
    { value: "7d", label: ADMIN_ANALYTICS_RANGE_LABELS["7d"] },
    { value: "30d", label: ADMIN_ANALYTICS_RANGE_LABELS["30d"] },
];

export function AnalyticsKpiCards({ kpi }: { kpi: AdminAnalyticsData["kpi"] }) {
    const marginTone = evaluateMarginTone(kpi.grossMarginPct);
    return (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
            <AdminStatCard
                label="总用户 / 新增"
                value={formatNumber(kpi.totalUsers)}
                detail={`区间新增 ${formatNumber(kpi.newUsers)} 人`}
                icon={Users}
                tone="info"
            />
            <AdminStatCard
                label="活跃用户 / 活跃企业"
                value={formatNumber(kpi.activeUsers)}
                detail={`活跃企业 ${formatNumber(kpi.activeOrgs)} / 企业总数 ${formatNumber(kpi.totalOrgs)}`}
                icon={Building2}
                tone="success"
            />
            <AdminStatCard
                label="任务总量 / 成功率 / 平均耗时"
                value={formatNumber(kpi.totalTasks)}
                detail={`成功率 ${formatPercent(kpi.successRatePct)} · 平均耗时 ${formatDurationSec(kpi.avgDurationSec)} · 失败 ${formatNumber(kpi.failedTasks)}`}
                icon={Activity}
                tone="info"
            />
            <AdminStatCard
                label="总充值 vs 总消耗积分"
                value={formatNumber(kpi.creditsRecharged)}
                detail={`总充值积分 · 总消耗 ${formatNumber(kpi.creditsConsumed)} 积分`}
                icon={Coins}
                tone="neutral"
            />
            <AdminStatCard
                label="预估营收 vs 成本"
                value={formatYuanFromFen(kpi.estimatedRevenueFen)}
                detail={`预估上游成本 ${formatYuanFromFen(kpi.estimatedCostFen)}`}
                icon={Wallet}
                tone="neutral"
            />
            <AdminStatCard
                label="综合毛利率"
                value={
                    <span
                        data-margin-tone={marginTone}
                        style={{
                            color:
                                marginTone === "negative"
                                    ? "var(--status-error)"
                                    : marginTone === "low"
                                      ? "color-mix(in srgb, var(--status-warning) 62%, var(--foreground))"
                                      : undefined,
                        }}
                    >
                        {formatPercent(kpi.grossMarginPct)}
                    </span>
                }
                detail={
                    <span className="inline-flex flex-wrap items-center gap-2">
                        <MarginBadge marginPct={kpi.grossMarginPct} />
                        <span>低于 20% 自动预警</span>
                    </span>
                }
                icon={TrendingUp}
                tone={marginTone === "negative" ? "error" : marginTone === "low" ? "warning" : "neutral"}
            />
        </div>
    );
}

export default function AdminAnalyticsPage() {
    const [range, setRange] = useState<AdminAnalyticsRange>("7d");
    const result = useAdminQuery(
        (signal) => getAdminAnalytics(range, signal),
        [range],
        "数据分析加载失败，请稍后重试。",
    );

    if (result.forbidden) {
        return (
            <AdminPage title="数据分析" description="平台核心经营指标与任务、消耗、毛利监控。">
                <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看经营分析数据。" />
            </AdminPage>
        );
    }

    const data = result.data;
    const rangeLabel = ADMIN_ANALYTICS_RANGE_LABELS[range];

    return (
        <AdminPage
            title="数据分析"
            description={`平台核心经营指标与任务、消耗、毛利监控（${rangeLabel}）。`}
            actions={
                <>
                    <a
                        href={adminAnalyticsExportUrl(range)}
                        download
                        className={ADMIN_SECONDARY_BUTTON_CLASS}
                        aria-label={`导出 CSV 报表（${rangeLabel}）`}
                    >
                        <Download className="size-4" aria-hidden />
                        导出 CSV 报表
                    </a>
                    <Button
                        icon={<RefreshCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                        loading={result.loading && !result.initialLoading}
                        onClick={result.reload}
                    >
                        刷新数据
                    </Button>
                </>
            }
        >
            <div className="flex flex-wrap items-center justify-between gap-3">
                <SegmentedControl<AdminAnalyticsRange>
                    value={range}
                    onChange={setRange}
                    ariaLabel="统计时间区间"
                    options={RANGE_OPTIONS}
                />
                <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    当前区间：{rangeLabel}
                </span>
            </div>

            {result.error && data ? <Callout tone="error">{result.error}</Callout> : null}

            {result.initialLoading ? (
                <AdminLoadingBlock label="正在加载数据分析…" />
            ) : !data ? (
                result.error ? (
                    <Callout tone="error" title="数据分析加载失败">
                        {result.error}
                    </Callout>
                ) : (
                    <AdminLoadingBlock label="暂无分析数据" />
                )
            ) : (
                <>
                    <AnalyticsKpiCards kpi={data.kpi} />

                    <AdminSection
                        title="每日吞吐与积分消耗趋势"
                        description="统计区间内每日任务吞吐量与积分消耗走势，用于观察运营波动。"
                    >
                        <DailyTrendChart trend={data.dailyTrend} />
                    </AdminSection>

                    <div className="grid grid-cols-1 gap-4 xl:grid-cols-2">
                        <AdminSection title="四大场景消耗占比" description="画布、一键创作、工具箱与达人带货场景积分消耗分布。">
                            <ScenarioBreakdownChart items={data.scenarioBreakdown} />
                        </AdminSection>
                        <AdminSection title="各模型调用分布" description="按模型统计任务数量与成功 / 失败构成。">
                            <ModelBreakdownChart models={data.modelBreakdown} />
                        </AdminSection>
                    </div>

                    <AdminSection title="失败原因 Top10" description="统计区间内出现频次最高的任务失败原因。">
                        <FailureReasonsChart reasons={data.failureReasons} />
                    </AdminSection>

                    <AdminSection title="Top20 高价值客户" description="按消耗积分排序的高价值账号与所属企业。">
                        <TopConsumersTable consumers={data.topConsumers} />
                    </AdminSection>
                </>
            )}
        </AdminPage>
    );
}
