import { afterEach, describe, expect, test } from "bun:test";
import { createElement, type ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server.node";
import { MemoryRouter, Route, Routes, matchRoutes } from "react-router";

import { adminPreloadSegments, preloadWorkspaceRoute } from "@/lib/workspace-route-modules";
import AdminLayout, { AdminConsoleShell } from "@/pages/admin/admin-layout";
import { AnalyticsKpiCards } from "@/pages/admin/admin-analytics-page";
import {
    DailyTrendChart,
    FailureReasonsChart,
    ScenarioBreakdownChart,
    TopConsumersTable,
} from "@/pages/admin/admin-analytics-charts";
import { AuditsTable, formatAuditAction } from "@/pages/admin/admin-audits-page";
import { mergeExternalConfigs, externalSourceLabel, ExternalTab } from "@/pages/admin/admin-models-external-tab";
import { MODEL_CENTER_DECLARATION } from "@/pages/admin/admin-models-page";
import { mergeStageRows, StagesTable } from "@/pages/admin/admin-models-stages-tab";
import { AdminScenarioTable } from "@/pages/admin/admin-pricing-page";
import { ADMIN_CHILD_PATHS, adminConsoleRoutes } from "@/pages/admin/admin-routes";
import { AdminTasksTable, TaskSummaryCards } from "@/pages/admin/admin-tasks-page";
import {
    computeGrossMarginPct,
    evaluateMarginTone,
    formatAccountType,
    formatDiscountBps,
    formatDurationSec,
    formatInviteKind,
    formatMultiplierBps,
    formatNumber,
    formatRegisterSource,
    formatSignedCredits,
    formatStageLabel,
    formatTaskSource,
    formatTaskStatus,
    formatYuanFromFen,
    inviteCodeStatus,
    isActiveTask,
    taskCancelRefundCredits,
    taskOverdueTone,
    taskStatusTone,
} from "@/pages/admin/admin-utils";
import type {
    AdminAnalyticsData,
    AdminAnalyticsKpi,
    AdminAuditItem,
    AdminExternalConfig,
    AdminInviteCode,
    AdminScenarioPrice,
    AdminTaskItem,
    AdminTasksSummary,
} from "@/services/api/creative-admin";
import { useUserStore } from "@/stores/use-user-store";

const previousUser = useUserStore.getState().user;

afterEach(() => {
    useUserStore.setState({ user: previousUser });
});

function task(overrides: Partial<AdminTaskItem> = {}): AdminTaskItem {
    return {
        id: "task-001",
        source: "commerce",
        kind: "video",
        stage: "video_generate",
        status: "running",
        progress: 45,
        userId: "u-1",
        username: "alice",
        orgName: "Acme 传媒",
        model: "doubao-seedance-2-5-flash",
        externalId: "ext-99",
        error: "上游持续超时",
        durationSec: 345,
        timedOut: true,
        canRecover: true,
        canCancel: true,
        canRetry: true,
        reservedCredits: 0,
        committedCredits: 0,
        refundableCredits: 0,
        inflightCredits: 0,
        createdAt: "2026-12-17T08:00:00Z",
        updatedAt: "2026-12-17T08:05:00Z",
        ...overrides,
    };
}

function scenario(overrides: Partial<AdminScenarioPrice> = {}): AdminScenarioPrice {
    return {
        scenarioKey: "canvas.image_generate.standard",
        category: "canvas",
        label: "文生图标准",
        stageRef: "image_generate",
        credits: 10,
        costFen: 60,
        billingUnit: "per_call",
        enabled: true,
        version: 3,
        grossMarginPct: 40,
        updatedAt: "2026-12-17T08:00:00Z",
        ...overrides,
    };
}

function kpi(overrides: Partial<AdminAnalyticsKpi> = {}): AdminAnalyticsKpi {
    return {
        totalUsers: 1234,
        newUsers: 56,
        activeUsers: 240,
        totalOrgs: 20,
        activeOrgs: 9,
        totalTasks: 900,
        succeededTasks: 870,
        failedTasks: 30,
        successRatePct: 96.5,
        avgDurationSec: 125,
        creditsRecharged: 5000,
        creditsConsumed: 3200,
        estimatedRevenueFen: 32000,
        estimatedCostFen: 28000,
        grossMarginPct: 12.5,
        ...overrides,
    };
}

describe("运营控制台路由与预加载", () => {
    test("注册 /admin 根路由与 8 个子路由，并兼容 /operations", () => {
        expect(ADMIN_CHILD_PATHS).toHaveLength(8);
        for (const child of ADMIN_CHILD_PATHS) {
            const matches = matchRoutes(adminConsoleRoutes, `/admin/${child}`);
            expect(matches).not.toBeNull();
            expect(matches?.length).toBe(2);
            expect(matches?.[0].route.path).toBe("/admin");
            expect(matches?.[1].route.path).toBe(child);
            expect(matches?.[1].route.element).toBeTruthy();
        }
        const rootMatches = matchRoutes(adminConsoleRoutes, "/admin");
        const indexRoute = rootMatches?.[1].route;
        expect(indexRoute?.index).toBe(true);
        const indexElement = indexRoute?.element as ReactElement<{ to: string; replace?: boolean }>;
        expect(indexElement.props.to).toBe("/admin/analytics");
        expect(indexElement.props.replace).toBe(true);

        const legacy = matchRoutes(adminConsoleRoutes, "/operations");
        const legacyElement = legacy?.[0].route.element as ReactElement<{ to: string; replace?: boolean }>;
        expect(legacy?.[0].route.path).toBe("/operations");
        expect(legacyElement.props.to).toBe("/admin");
        expect(legacyElement.props.replace).toBe(true);
    });

    test("预加载映射覆盖壳层与全部子页，且不抛错", () => {
        expect(adminPreloadSegments("/admin")).toEqual(["layout", "analytics"]);
        expect(adminPreloadSegments("/admin/models?tab=catalog")).toEqual(["layout", "models"]);
        expect(adminPreloadSegments("/operations")).toEqual(["layout", "analytics"]);
        expect(adminPreloadSegments("/canvas")).toEqual([]);
        for (const child of ADMIN_CHILD_PATHS) {
            expect(adminPreloadSegments(`/admin/${child}`)).toEqual(["layout", child]);
            expect(() => preloadWorkspaceRoute(`/admin/${child}`)).not.toThrow();
        }
        expect(() => preloadWorkspaceRoute("/operations")).not.toThrow();
    });
});

describe("AdminLayout 访问控制与壳层", () => {
    test("非管理员展示禁止访问提示与返回工作台入口", () => {
        useUserStore.setState({ user: null });
        const html = renderToStaticMarkup(
            createElement(MemoryRouter, { initialEntries: ["/admin/analytics"] }, createElement(AdminLayout)),
        );
        expect(html).toContain("仅平台运营管理员可访问");
        expect(html).toContain("返回工作台");
        expect(html).not.toContain("运营管理后台");
    });

    test("管理员展示 228px 侧栏、8 项导航与返回创作工作台", () => {
        useUserStore.setState({
            user: {
                id: "admin-1",
                username: "root",
                displayName: "运营管理员",
                role: "admin",
                status: "active",
            },
        });
        const html = renderToStaticMarkup(
            createElement(
                MemoryRouter,
                { initialEntries: ["/admin/users"] },
                createElement(
                    Routes,
                    null,
                    createElement(Route, { path: "/admin/*", element: createElement(AdminConsoleShell, { isAdmin: true }) }),
                ),
            ),
        );
        expect(useUserStore.getState().user?.role).toBe("admin");
        expect(html).toContain("data-admin-console");
        expect(html).toContain("w-[228px]");
        for (const label of ["数据分析", "用户管理", "企业与邀请码", "定价管理", "推广归属分配", "任务监控", "模型配置", "审计日志"]) {
            expect(html).toContain(label);
        }
        expect(html).toContain("返回创作工作台");
        for (const child of ADMIN_CHILD_PATHS) {
            expect(html).toContain(`href="/admin/${child}"`);
        }
    });
});

describe("运营数据格式化、毛利与任务状态规则", () => {
    test("格式化工具输出与后端口径一致", () => {
        expect(formatNumber(1234567)).toBe("1,234,567");
        expect(formatSignedCredits(1200)).toBe("+1,200");
        expect(formatSignedCredits(-500)).toBe("-500");
        expect(formatDurationSec(125)).toBe("2 分 5 秒");
        expect(formatYuanFromFen(12345)).toBe("¥123.45");
        expect(formatDiscountBps(8500)).toBe("8.5 折");
        expect(formatDiscountBps(10000)).toBe("原价（无折扣）");
        expect(formatMultiplierBps(12500)).toBe("1.25×");
        expect(formatAccountType("enterprise")).toBe("企业账号");
        expect(formatTaskSource("commerce")).toBe("达人带货");
        expect(formatTaskStatus("queued")).toBe("排队中");
        expect(formatTaskStatus("needs_attention")).toBe("待核对");
        expect(taskStatusTone("needs_attention")).toBe("warning");
        expect(formatStageLabel("voice_transcribe")).toBe("语音转写");
        expect(formatRegisterSource("admin_created")).toBe("后台开户");
        expect(formatInviteKind("org_member")).toBe("指定企业成员");
        expect(formatAuditAction("adjust_credits")).toBe("用户积分调账");
        expect(formatAuditAction("custom_action")).toBe("custom_action");
    });

    test("毛利率计算与预警分级", () => {
        expect(computeGrossMarginPct(100, 600, 10)).toBe(40);
        expect(computeGrossMarginPct(10, 150, 10)).toBe(-50);
        expect(computeGrossMarginPct(0, 0, 10)).toBe(0);
        expect(evaluateMarginTone(40)).toBe("healthy");
        expect(evaluateMarginTone(19.9)).toBe("low");
        expect(evaluateMarginTone(-0.1)).toBe("negative");
        expect(evaluateMarginTone(40, true)).toBe("neutral");
    });

    test("任务超时与邀请码状态分级", () => {
        expect(taskOverdueTone(task({ status: "running", durationSec: 301, timedOut: false }))).toBe("warning");
        expect(taskOverdueTone(task({ status: "queued", durationSec: 301, timedOut: false }))).toBe("warning");
        expect(taskOverdueTone(task({ status: "running", durationSec: 900, timedOut: true }))).toBe("danger");
        expect(taskOverdueTone(task({ status: "succeeded", durationSec: 900, timedOut: false }))).toBe("none");
        expect(isActiveTask("queued")).toBe(true);
        expect(isActiveTask("failed")).toBe(false);
        expect(isActiveTask("needs_attention")).toBe(false);
        expect(
            taskCancelRefundCredits(
                task({ status: "needs_attention", refundableCredits: 8, inflightCredits: 12 }),
            ),
        ).toBe(20);
        expect(
            taskCancelRefundCredits(task({ status: "running", refundableCredits: 8, inflightCredits: 12 })),
        ).toBe(8);

        const baseInvite: AdminInviteCode = {
            code: "INV-1",
            kind: "any",
            orgId: "",
            maxUses: 3,
            usedCount: 0,
            bonusCredits: 100,
            disabled: false,
            note: "",
            createdBy: "admin",
            createdAt: "2026-12-01T00:00:00Z",
        };
        expect(inviteCodeStatus(baseInvite, Date.parse("2026-12-10T00:00:00Z")).label).toBe("可用");
        expect(inviteCodeStatus({ ...baseInvite, disabled: true }).label).toBe("已停用");
        expect(
            inviteCodeStatus({ ...baseInvite, expiresAt: "2026-12-01T00:00:00Z" }, Date.parse("2026-12-10T00:00:00Z")).label,
        ).toBe("已过期");
        expect(inviteCodeStatus({ ...baseInvite, usedCount: 3 }).label).toBe("已用尽");
    });
});

describe("核心页面组件渲染", () => {
    test("任务监控汇总卡与任务表展示状态、超时与运维操作", () => {
        const summary: AdminTasksSummary = {
            queued: 12,
            running: 1234,
            timedOut: 3,
            failedToday: 7,
            totalActive: 1246,
            needsAttention: 2,
            attentionReservedCredits: 35,
            attentionInflightCredits: 12,
        };
        const cards = renderToStaticMarkup(createElement(TaskSummaryCards, { summary }));
        expect(cards).toContain("1,234");
        expect(cards).toContain("1,246");
        expect(cards).toContain("排队中（Queued）");
        expect(cards).toContain("超时预警");
        expect(cards).toContain("运行超过 5 分钟需关注");
        expect(cards).toContain("今日失败");
        expect(cards).toContain("待核对（Needs Attention）");
        expect(cards).toContain("预留 35 积分");
        expect(cards).toContain("待核对步骤占用 12 积分");

        const table = renderToStaticMarkup(
            createElement(AdminTasksTable, {
                tasks: [task(), task({ id: "task-002", status: "failed", timedOut: false, canRecover: false, canCancel: false, canRetry: true, error: "余额不足" })],
            }),
        );
        expect(table).toContain("alice");
        expect(table).toContain("Acme 传媒");
        expect(table).toContain("达人带货");
        expect(table).toContain("进行中");
        expect(table).toContain("已超时");
        expect(table).toContain("上游持续超时");
        expect(table).toContain("续取任务");
        expect(table).toContain("取消并退积分");
        expect(table).toContain("重试任务");
        expect(table).toContain("余额不足");

        const attentionTable = renderToStaticMarkup(
            createElement(AdminTasksTable, {
                tasks: [
                    task({
                        id: "task-attention",
                        source: "oneclick",
                        kind: "ad-reference",
                        status: "needs_attention",
                        timedOut: false,
                        canRecover: true,
                        canCancel: true,
                        canRetry: false,
                        reservedCredits: 30,
                        committedCredits: 10,
                        refundableCredits: 8,
                        inflightCredits: 12,
                        error: "结果待核对，请勿重复提交",
                    }),
                ],
            }),
        );
        expect(attentionTable).toContain("待核对");
        expect(attentionTable).toContain("尝试取回");
        expect(attentionTable).toContain("核对后退款");
        expect(attentionTable).not.toContain("重试任务");
        expect(attentionTable).toContain("预留 30 · 已消耗 10 · 待核对 12");
        expect(attentionTable).toContain("结果待核对，请勿重复提交");

        const failed = renderToStaticMarkup(
            createElement(AdminTasksTable, { tasks: [], loading: false, error: "任务列表加载失败" }),
        );
        expect(failed).toContain("任务列表加载失败");
        expect(failed).not.toContain("暂无任务");
    });

    test("定价表按毛利率标注低毛利与负毛利", () => {
        const html = renderToStaticMarkup(
            createElement(AdminScenarioTable, {
                creditYuanRate: 10,
                scenarios: [
                    scenario(),
                    scenario({ scenarioKey: "low", label: "低毛利场景", credits: 10, costFen: 90 }),
                    scenario({ scenarioKey: "negative", label: "负毛利场景", credits: 10, costFen: 150, enabled: false }),
                    scenario({ scenarioKey: "free", label: "免费场景", credits: 0, costFen: 0, billingUnit: "per_sec" }),
                ],
            }),
        );
        expect(html).toContain('data-margin-tone="low"');
        expect(html).toContain("低毛利");
        expect(html).toContain("负毛利");
        expect(html).toContain("已停用");
        expect(html).toContain("文生图");
        expect(html).toContain("按次");
        expect(html).toContain("按秒");
    });

    test("数据分析 KPI、趋势图与 Top10 失败原因", () => {
        const cards = renderToStaticMarkup(createElement(AnalyticsKpiCards, { kpi: kpi() }));
        expect(cards).toContain("1,234");
        expect(cards).toContain("区间新增 56 人");
        expect(cards).toContain("96.5%");
        expect(cards).toContain("2 分 5 秒");
        expect(cards).toContain("¥320.00");
        expect(cards).toContain("¥280.00");
        expect(cards).toContain("12.5%");
        expect(cards).toContain('data-margin-tone="low"');

        const trend = renderToStaticMarkup(
            createElement(DailyTrendChart, {
                trend: [
                    { date: "2026-12-01", newUsers: 3, tasksTotal: 20, tasksSucceeded: 18, tasksFailed: 2, creditsConsumed: 120 },
                    { date: "2026-12-02", newUsers: 5, tasksTotal: 40, tasksSucceeded: 38, tasksFailed: 2, creditsConsumed: 260 },
                ],
            }),
        );
        expect(trend).toContain("每日吞吐与积分消耗趋势");
        expect(trend).toContain("2026-12-01：任务 20，成功 18，失败 2，消耗 120 积分");
        expect(trend).toContain("12-02");
        expect(renderToStaticMarkup(createElement(DailyTrendChart, { trend: [] }))).toContain("暂无趋势数据");

        const breakdown = renderToStaticMarkup(
            createElement(ScenarioBreakdownChart, {
                items: [
                    { category: "canvas", label: "画布单步生成", tasks: 3, credits: 100 },
                    { category: "commerce", label: "达人带货项目", tasks: 1, credits: 100 },
                ],
            }),
        );
        expect(breakdown).toContain("画布单步生成");
        expect(breakdown).toContain("50.0%");

        const manyReasons = Array.from({ length: 12 }, (_, index) => ({
            reason: `失败原因 ${index + 1}`,
            count: 20 - index,
        }));
        const reasons = renderToStaticMarkup(createElement(FailureReasonsChart, { reasons: manyReasons }));
        expect(reasons).toContain("失败原因 1");
        expect(reasons).toContain("失败原因 10");
        expect(reasons).not.toContain("失败原因 11");

        const consumers: AdminAnalyticsData["topConsumers"] = [
            { accountId: "u-1", username: "alice", accountType: "enterprise", orgName: "Acme", creditsConsumed: 1200, taskCount: 8 },
        ];
        const consumersHtml = renderToStaticMarkup(createElement(TopConsumersTable, { consumers }));
        expect(consumersHtml).toContain("alice");
        expect(consumersHtml).toContain("企业账号");
        expect(consumersHtml).toContain("Acme");
    });

    test("模型配置中心：阶段合并含 voice_transcribe、外部接口含 TikHub 与 JustOneAPI", () => {
        const merged = mergeStageRows([]);
        expect(merged).toHaveLength(15);
        expect(merged.some((stage) => stage.stage === "voice_transcribe" && stage.label === "语音转写")).toBe(true);
        const stagesHtml = renderToStaticMarkup(createElement(StagesTable, { stages: merged }));
        expect(stagesHtml).toContain("voice_transcribe");
        expect(stagesHtml).toContain("语音转写");
        expect(stagesHtml).toContain("未绑定");
        expect(MODEL_CENTER_DECLARATION).toContain("前台用户端仅可从已上架模型中选择，无法查看或配置渠道与密钥");

        const externalMerged = mergeExternalConfigs([]);
        expect(externalMerged.map((item) => item.provider)).toEqual(["tikhub", "justone"]);
        expect(externalSourceLabel("db")).toBe("后台加密保存");
        expect(externalSourceLabel("env")).toBe("环境变量兜底");
        const envConfig: AdminExternalConfig = {
            provider: "tikhub",
            label: "TikHub（抖音视频/挂车解析）",
            defaultEndpoint: "https://api.tikhub.io",
            endpoint: "https://api.tikhub.io",
            hasKey: true,
            source: "env",
        };
        const externalHtml = renderToStaticMarkup(
            createElement(ExternalTab, {
                configs: [envConfig],
                reload: () => undefined,
                setNotice: () => undefined,
            }),
        );
        expect(externalHtml).toContain("TikHub（抖音视频/挂车解析）");
        expect(externalHtml).toContain("JustOneAPI（抖音商品 SKU 详情）");
        expect(externalHtml).toContain("已配置（环境变量兜底）");
        expect(externalHtml).toContain("未配置 Token");
    });

    test("审计表渲染操作人、动作、目标与详情", () => {
        const audits: AdminAuditItem[] = [
            {
                id: "audit-1",
                action: "org_member_update",
                actorId: "admin-1",
                actorUsername: "root",
                targetType: "org",
                targetId: "org-9",
                detail: "调整成员配额 100 → 200",
                reason: "套餐升级",
                createdAt: "2026-12-17T08:00:00Z",
            },
        ];
        const html = renderToStaticMarkup(createElement(AuditsTable, { audits }));
        expect(html).toContain("root");
        expect(html).toContain("调整企业成员");
        expect(html).toContain("org_member_update");
        expect(html).toContain("org-9");
        expect(html).toContain("调整成员配额 100 → 200");
        expect(html).toContain("原因：套餐升级");
    });
});
