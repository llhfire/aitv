import { Button, Input, Select } from "antd";
import { Pencil, RotateCw } from "lucide-react";
import { useEffect, useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Switch } from "@/components/ui/base/switch";
import { Callout } from "@/components/ui/product/callout";
import type {
    AdminBillingUnit,
    AdminScenarioCategory,
    AdminScenarioPrice,
    AdminScenarioPricePayload,
} from "@/services/api/creative-admin";
import { listAdminPricing, saveAdminScenarioPrice } from "@/services/api/creative-admin";

import {
    AdminField,
    AdminForbidden,
    AdminModal,
    AdminNotice,
    AdminPage,
    AdminSection,
    AdminStatusBadge,
    AdminTable,
    MarginBadge,
    freshRequestSignal,
    useAdminQuery,
    type AdminColumn,
    type AdminNoticePayload,
} from "./admin-shared";
import {
    ADMIN_BILLING_UNIT_LABELS,
    ADMIN_SCENARIO_CATEGORIES,
    ADMIN_SCENARIO_CATEGORY_LABELS,
    adminErrorMessage,
    computeGrossMarginPct,
    evaluateMarginTone,
    formatBillingUnit,
    formatStageLabel,
    formatYuanFromFen,
} from "./admin-utils";

export function AdminScenarioTable({
    scenarios,
    creditYuanRate,
    loading = false,
    error = "",
    onEdit,
}: {
    scenarios: AdminScenarioPrice[];
    creditYuanRate: number;
    loading?: boolean;
    error?: string;
    onEdit?: (scenario: AdminScenarioPrice) => void;
}) {
    const columns: Array<AdminColumn<AdminScenarioPrice>> = [
        {
            key: "label",
            header: "场景名称",
            cell: (scenario) => (
                <div className="min-w-[150px]">
                    <p className="font-medium leading-[22px] text-foreground">{scenario.label}</p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground">{scenario.scenarioKey}</p>
                </div>
            ),
        },
        {
            key: "stageRef",
            header: "关联阶段",
            cell: (scenario) =>
                scenario.stageRef ? (
                    <span title={scenario.stageRef}>{formatStageLabel(scenario.stageRef)}</span>
                ) : (
                    <span className="text-muted-foreground">—</span>
                ),
        },
        {
            key: "credits",
            header: "售价（积分）",
            align: "right",
            cell: (scenario) => <span className="font-medium tabular-nums">{scenario.credits}</span>,
        },
        {
            key: "cost",
            header: "预估上游成本",
            align: "right",
            cell: (scenario) => <span className="whitespace-nowrap tabular-nums">{formatYuanFromFen(scenario.costFen)}</span>,
        },
        {
            key: "unit",
            header: "计费单位",
            cell: (scenario) => <span className="whitespace-nowrap">{formatBillingUnit(scenario.billingUnit)}</span>,
        },
        {
            key: "margin",
            header: "毛利率",
            align: "right",
            cell: (scenario) => {
                const margin = computeGrossMarginPct(scenario.credits, scenario.costFen, creditYuanRate);
                const free = scenario.credits <= 0 && scenario.costFen <= 0;
                return <MarginBadge marginPct={margin} free={free} />;
            },
        },
        {
            key: "enabled",
            header: "启用状态",
            cell: (scenario) => (
                <AdminStatusBadge tone={scenario.enabled ? "success" : "neutral"}>
                    {scenario.enabled ? "已启用" : "已停用"}
                </AdminStatusBadge>
            ),
        },
        {
            key: "version",
            header: "版本号",
            align: "right",
            cell: (scenario) => <span className="tabular-nums text-muted-foreground">v{scenario.version}</span>,
        },
        {
            key: "actions",
            header: "操作",
            align: "right",
            cell: (scenario) => (
                <Button size="small" icon={<Pencil className="size-3.5" />} onClick={() => onEdit?.(scenario)}>
                    编辑定价
                </Button>
            ),
        },
    ];

    return (
        <AdminTable
            caption="场景定价列表"
            columns={columns}
            rows={scenarios}
            rowKey={(scenario) => scenario.scenarioKey}
            loading={loading}
            error={error}
            emptyTitle="该场景暂无定价项"
            emptyDescription="请检查后端场景目录或切换其他场景分组。"
        />
    );
}

function EditScenarioDialog({
    scenario,
    creditYuanRate,
    onClose,
    onSaved,
}: {
    scenario: AdminScenarioPrice | null;
    creditYuanRate: number;
    onClose: () => void;
    onSaved: (notice: AdminNoticePayload) => void;
}) {
    const [credits, setCredits] = useState("0");
    const [costFen, setCostFen] = useState("0");
    const [billingUnit, setBillingUnit] = useState<string>("per_call");
    const [enabled, setEnabled] = useState(true);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!scenario) return;
        setCredits(String(scenario.credits));
        setCostFen(String(scenario.costFen));
        setBillingUnit(scenario.billingUnit);
        setEnabled(scenario.enabled);
        setBusy(false);
        setError("");
    }, [scenario]);

    const previewCredits = Number(credits);
    const previewCost = Number(costFen);
    const previewMargin =
        Number.isFinite(previewCredits) && Number.isFinite(previewCost) && previewCredits >= 0 && previewCost >= 0
            ? computeGrossMarginPct(previewCredits, previewCost, creditYuanRate)
            : null;

    async function handleSubmit() {
        if (!scenario || busy) return;
        setError("");
        if (!/^\d+$/.test(credits.trim()) || !Number.isInteger(Number(credits))) {
            setError("售价（积分）需为不小于 0 的整数。");
            return;
        }
        if (!/^\d+$/.test(costFen.trim()) || !Number.isInteger(Number(costFen))) {
            setError("预估上游成本需为不小于 0 的整数（单位：分）。");
            return;
        }
        const payload: AdminScenarioPricePayload = {
            scenarioKey: scenario.scenarioKey,
            credits: Number(credits),
            costFen: Number(costFen),
            billingUnit,
            enabled,
        };
        setBusy(true);
        try {
            await saveAdminScenarioPrice(payload, freshRequestSignal());
            onSaved({ tone: "success", text: `场景「${scenario.label}」定价已保存。` });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "场景定价保存失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={Boolean(scenario)}
            title="编辑场景定价"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="保存定价"
            busy={busy}
            width={500}
        >
            {scenario ? (
                <div className="rounded-lg border border-border bg-surface-secondary px-3 py-2 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    场景：<span className="font-medium text-foreground">{scenario.label}</span>
                    <span className="ml-2 font-mono">{scenario.scenarioKey}</span>
                    <span className="ml-2">· 当前版本 v{scenario.version}</span>
                </div>
            ) : null}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label="售价（积分）" htmlFor="admin-pricing-credits">
                    <Input
                        id="admin-pricing-credits"
                        type="number"
                        min={0}
                        step={1}
                        value={credits}
                        onChange={(event) => setCredits(event.target.value)}
                        aria-label="售价积分"
                    />
                </AdminField>
                <AdminField label="预估上游成本（分）" htmlFor="admin-pricing-cost" hint="例如 30 表示 ¥0.30。">
                    <Input
                        id="admin-pricing-cost"
                        type="number"
                        min={0}
                        step={1}
                        value={costFen}
                        onChange={(event) => setCostFen(event.target.value)}
                        aria-label="预估上游成本"
                    />
                </AdminField>
                <AdminField label="计费单位">
                    <Select
                        value={billingUnit}
                        disabled={scenario?.fixedBillingUnit}
                        aria-label="计费单位"
                        options={(Object.keys(ADMIN_BILLING_UNIT_LABELS) as AdminBillingUnit[]).map((value) => ({
                            value,
                            label: ADMIN_BILLING_UNIT_LABELS[value],
                        }))}
                        onChange={(value) => setBillingUnit(String(value))}
                    />
                </AdminField>
                <AdminField label="启用状态" hint={enabled ? "已启用：前台可选用该场景。" : "已停用：前台不可用该场景。"}>
                    <div className="flex min-h-9 items-center">
                        <Switch
                            checked={enabled}
                            onChange={setEnabled}
                            aria-label="启用该场景定价"
                            checkedChildren="启用"
                            unCheckedChildren="停用"
                        />
                    </div>
                </AdminField>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface-secondary px-3 py-2">
                <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    实时毛利率预览（汇率 1 元 = {creditYuanRate || 10} 积分）
                </span>
                {previewMargin !== null ? (
                    <MarginBadge marginPct={previewMargin} free={previewCredits <= 0 && previewCost <= 0} />
                ) : (
                    <span className="text-[var(--fs-caption)] text-muted-foreground">—</span>
                )}
            </div>
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export default function AdminPricingPage() {
    const [category, setCategory] = useState<AdminScenarioCategory>("canvas");
    const [notice, setNotice] = useState<AdminNoticePayload | null>(null);
    const [editScenario, setEditScenario] = useState<AdminScenarioPrice | null>(null);

    const result = useAdminQuery(
        (signal) => listAdminPricing(signal),
        [],
        "定价配置加载失败，请稍后重试。",
    );

    if (result.forbidden) {
        return (
            <AdminPage title="定价管理" description="按场景配置积分售价、上游成本与计费单位，实时查看毛利率预警。">
                <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看定价配置。" />
            </AdminPage>
        );
    }

    const scenarios = result.data?.scenarios ?? [];
    const creditYuanRate = result.data?.creditYuanRate ?? 10;
    const grouped = scenarios.filter((scenario) => scenario.category === category);
    const warningCount = scenarios.filter((scenario) => {
        if (scenario.credits <= 0 && scenario.costFen <= 0) return false;
        const margin = computeGrossMarginPct(scenario.credits, scenario.costFen, creditYuanRate);
        return evaluateMarginTone(margin) !== "healthy";
    }).length;

    return (
        <AdminPage
            title="定价管理"
            description="按场景配置积分售价、上游成本与计费单位，实时查看毛利率预警。"
        >
            <AdminNotice notice={notice} onClose={() => setNotice(null)} />

            <AdminSection
                title="多维场景定价"
                description={`当前积分汇率：1 元 = ${creditYuanRate} 积分；共 ${scenarios.length} 个场景。`}
                actions={
                    <Button
                        icon={<RotateCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                        disabled={result.loading}
                        onClick={result.reload}
                    >
                        刷新定价
                    </Button>
                }
            >
                {warningCount > 0 ? (
                    <div className="mb-3">
                        <Callout tone="warning" title={`有 ${warningCount} 个场景毛利率低于 20% 或为负毛利`}>
                            请核对上游成本与积分售价，避免高消耗场景亏损。
                        </Callout>
                    </div>
                ) : null}
                {result.error && scenarios.length > 0 ? (
                    <div className="mb-3">
                        <Callout tone="error">{result.error}</Callout>
                    </div>
                ) : null}
                <div className="mb-3">
                    <SegmentedControl<AdminScenarioCategory>
                        value={category}
                        onChange={setCategory}
                        ariaLabel="场景分类"
                        options={ADMIN_SCENARIO_CATEGORIES.map((item) => {
                            const count = scenarios.filter((scenario) => scenario.category === item).length;
                            return {
                                value: item,
                                label: `${ADMIN_SCENARIO_CATEGORY_LABELS[item]}${result.data ? ` (${count})` : ""}`,
                            };
                        })}
                    />
                </div>
                <AdminScenarioTable
                    scenarios={grouped}
                    creditYuanRate={creditYuanRate}
                    loading={result.initialLoading}
                    error={grouped.length === 0 ? result.error : ""}
                    onEdit={setEditScenario}
                />
                <p className="mt-2 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    当前分类：{ADMIN_SCENARIO_CATEGORY_LABELS[category]} · 毛利率 =（积分售价按汇率折算营收 − 预估上游成本）/ 营收；
                    低于 20% 自动预警，负毛利标红。当前汇率下 1 元 = {creditYuanRate} 积分。
                </p>
            </AdminSection>

            <EditScenarioDialog
                scenario={editScenario}
                creditYuanRate={creditYuanRate}
                onClose={() => setEditScenario(null)}
                onSaved={(nextNotice) => {
                    setNotice(nextNotice);
                    result.reload();
                }}
            />
        </AdminPage>
    );
}
