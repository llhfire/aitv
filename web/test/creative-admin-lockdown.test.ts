import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server.node";

import { BeefTVConnectionProvider } from "@/components/layout/beeftv-connection-provider";
import { buildWorkspaceNavGroups } from "@/components/layout/workspace-sidebar-nav-config";
import { SettingsWorkspaceContent } from "@/components/account-settings/account-settings-modal";
import { ChannelSettingsPane } from "@/pages/settings/channel-settings-pane";
import { ModelDefaultGrid } from "@/pages/settings/model-default-grid";
import { resolveModalSection } from "@/pages/settings/index";
import {
    addAdminOrgMember,
    adjustAdminOrgCredits,
    adjustAdminUserCredits,
    adminAnalyticsExportUrl,
    adminTaskAction,
    bindAdminStage,
    createAdminInvites,
    createAdminUser,
    deleteAdminCatalogModel,
    deleteAdminChannel,
    getAdminAnalytics,
    getAdminModelCenter,
    getAdminRegSettings,
    getAdminUserDetail,
    getPublicAuthConfig,
    kickAdminUserSessions,
    listAdminAudits,
    listAdminInvites,
    listAdminOrgMembers,
    listAdminOrgs,
    listAdminPricing,
    listAdminTasks,
    listAdminUsers,
    probeAdminChannel,
    registerAccount,
    resetAdminUserPassword,
    saveAdminCatalogModel,
    saveAdminChannel,
    saveAdminExternalProvider,
    saveAdminScenarioPrice,
    setAdminInviteDisabled,
    setAdminUserDisabled,
    updateAdminOrg,
    updateAdminOrgMember,
    updateAdminRegSettings,
    verifyAdminStage,
} from "@/services/api/creative-admin";
import { ApiError, apiClient, configureApiRuntime } from "@/services/api/request";
import { resetWorkspaceMode, setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";
import { createModelChannel, defaultConfig, normalizeConfigSnapshot, useConfigStore } from "@/stores/use-config-store";

const originalAdapter = apiClient.defaults.adapter;

type RecordedRequest = {
    url?: string;
    method?: string;
    params?: Record<string, unknown>;
    data?: unknown;
    signal?: AbortSignal;
};

let recorded: RecordedRequest[] = [];

function installOkAdapter(data: unknown = { ok: true }) {
    recorded = [];
    apiClient.defaults.adapter = async (config) => {
        recorded.push({
            url: config.url,
            method: String(config.method || "get").toLowerCase(),
            params: config.params as Record<string, unknown> | undefined,
            data: typeof config.data === "string" ? JSON.parse(config.data) : config.data,
            signal: config.signal as AbortSignal | undefined,
        });
        return { data: { code: 0, data, msg: "ok" }, status: 200, statusText: "OK", headers: {}, config };
    };
}

function installErrorAdapter(envelope: { code: number; data: null; msg: string; reason: string }) {
    recorded = [];
    apiClient.defaults.adapter = async (config) => {
        recorded.push({ url: config.url, method: String(config.method || "get").toLowerCase() });
        return { data: envelope, status: 200, statusText: "OK", headers: {}, config };
    };
}

function enterCreativePreview() {
    setWorkspaceCapabilitySnapshot({
        contractVersion: 1,
        profile: "web",
        creativePreview: true,
        capabilities: { localAssets: false, providerCalls: false },
    });
}

function previewConfig() {
    const channel = createModelChannel({
        id: "creative-managed",
        name: "平台托管模型",
        scope: "system",
        pinned: true,
        baseUrl: "",
        hasApiKey: true,
        models: ["workbuddy/deepseek-v4.1-flash", "gptfree-pool/gpt-image-2.6"],
        modelProfiles: [
            { model: "workbuddy/deepseek-v4.1-flash", capability: "text", protocol: "chat-completion", displayName: "后台文本模型" },
            { model: "gptfree-pool/gpt-image-2.6", capability: "image", protocol: "openai-image", displayName: "后台生图模型" },
        ],
    });
    return normalizeConfigSnapshot({
        config: {
            ...defaultConfig,
            channels: [channel],
            textModel: "creative-managed::workbuddy/deepseek-v4.1-flash",
            imageModel: "creative-managed::gptfree-pool/gpt-image-2.6",
        },
    }).config;
}

beforeEach(() => {
    resetWorkspaceMode();
    configureApiRuntime("/api");
    recorded = [];
    useConfigStore.getState().replaceConfig(defaultConfig);
});

afterEach(() => {
    resetWorkspaceMode();
    apiClient.defaults.adapter = originalAdapter;
    configureApiRuntime("/api");
    recorded = [];
    useConfigStore.getState().replaceConfig(defaultConfig);
});

describe("运营后台与注册 API 契约", () => {
    type ApiCase = {
        name: string;
        call: (signal: AbortSignal) => Promise<unknown>;
        method: string;
        url: string;
        params?: Record<string, unknown>;
        data?: unknown;
    };

    const cases: ApiCase[] = [
        {
            name: "getPublicAuthConfig",
            call: (signal) => getPublicAuthConfig(signal),
            method: "get",
            url: "/auth/config",
        },
        {
            name: "registerAccount",
            call: (signal) =>
                registerAccount(
                    {
                        accountType: "enterprise",
                        username: "acme",
                        password: "pw",
                        inviteCode: "INV-1",
                        companyName: "Acme",
                        displayName: "采购",
                    },
                    signal,
                ),
            method: "post",
            url: "/auth/register",
            data: {
                accountType: "enterprise",
                username: "acme",
                password: "pw",
                inviteCode: "INV-1",
                companyName: "Acme",
                displayName: "采购",
            },
        },
        {
            name: "listAdminUsers",
            call: (signal) =>
                listAdminUsers({ query: "alice", accountType: "enterprise", status: "active", orgId: "org-1", page: 2, pageSize: 20 }, signal),
            method: "get",
            url: "/admin/users",
            params: { query: "alice", accountType: "enterprise", status: "active", orgId: "org-1", page: 2, pageSize: 20 },
        },
        {
            name: "createAdminUser",
            call: (signal) =>
                createAdminUser(
                    {
                        username: "bob",
                        password: "pw",
                        role: "admin",
                        accountType: "personal",
                        displayName: "Bob",
                        orgId: "org-1",
                        initialCredits: 100,
                    },
                    signal,
                ),
            method: "post",
            url: "/admin/users",
            data: {
                username: "bob",
                password: "pw",
                role: "admin",
                accountType: "personal",
                displayName: "Bob",
                orgId: "org-1",
                initialCredits: 100,
            },
        },
        {
            name: "getAdminUserDetail",
            call: (signal) => getAdminUserDetail("user/1", signal),
            method: "get",
            url: "/admin/users/user%2F1",
        },
        {
            name: "setAdminUserDisabled",
            call: (signal) => setAdminUserDisabled("u-1", { disabled: true, reason: "违规" }, signal),
            method: "post",
            url: "/admin/users/u-1/status",
            data: { disabled: true, reason: "违规" },
        },
        {
            name: "resetAdminUserPassword",
            call: (signal) => resetAdminUserPassword("u-1", { password: "new-password" }, signal),
            method: "post",
            url: "/admin/users/u-1/reset-password",
            data: { password: "new-password" },
        },
        {
            name: "kickAdminUserSessions",
            call: (signal) => kickAdminUserSessions("u-1", signal),
            method: "post",
            url: "/admin/users/u-1/kick",
            data: {},
        },
        {
            name: "adjustAdminUserCredits",
            call: (signal) => adjustAdminUserCredits("u-1", { delta: 500, reason: "活动补偿", operationId: "op-1" }, signal),
            method: "post",
            url: "/admin/users/u-1/credits",
            data: { delta: 500, reason: "活动补偿", operationId: "op-1" },
        },
        {
            name: "listAdminOrgs",
            call: (signal) => listAdminOrgs({ query: "acme", status: "active", page: 1, pageSize: 10 }, signal),
            method: "get",
            url: "/admin/orgs",
            params: { query: "acme", status: "active", page: 1, pageSize: 10 },
        },
        {
            name: "updateAdminOrg",
            call: (signal) =>
                updateAdminOrg(
                    "org-1",
                    { name: "Acme", status: "suspended", seatLimit: 30, discountBps: 9000, concurrencyLimit: 8, contactName: "王经理" },
                    signal,
                ),
            method: "put",
            url: "/admin/orgs/org-1",
            data: { name: "Acme", status: "suspended", seatLimit: 30, discountBps: 9000, concurrencyLimit: 8, contactName: "王经理" },
        },
        {
            name: "adjustAdminOrgCredits",
            call: (signal) => adjustAdminOrgCredits("org-1", { delta: -200, reason: "冲正", operationId: "op-2" }, signal),
            method: "post",
            url: "/admin/orgs/org-1/credits",
            data: { delta: -200, reason: "冲正", operationId: "op-2" },
        },
        {
            name: "listAdminOrgMembers",
            call: (signal) => listAdminOrgMembers("org-1", signal),
            method: "get",
            url: "/admin/orgs/org-1/members",
        },
        {
            name: "addAdminOrgMember",
            call: (signal) => addAdminOrgMember("org-1", { userId: "u-1", orgRole: "org_member", monthlyQuota: 1000 }, signal),
            method: "post",
            url: "/admin/orgs/org-1/members",
            data: { userId: "u-1", orgRole: "org_member", monthlyQuota: 1000 },
        },
        {
            name: "updateAdminOrgMember",
            call: (signal) => updateAdminOrgMember("org-1", "u-1", { orgRole: "org_manager", monthlyQuota: 2000, status: "disabled" }, signal),
            method: "put",
            url: "/admin/orgs/org-1/members/u-1",
            data: { orgRole: "org_manager", monthlyQuota: 2000, status: "disabled" },
        },
        {
            name: "listAdminInvites",
            call: (signal) => listAdminInvites({ page: 1, pageSize: 20 }, signal),
            method: "get",
            url: "/admin/invites",
            params: { page: 1, pageSize: 20 },
        },
        {
            name: "createAdminInvites",
            call: (signal) =>
                createAdminInvites(
                    { kind: "enterprise", orgId: "org-1", maxUses: 5, count: 3, bonusCredits: 200, expiresInDays: 7, note: "渠道" },
                    signal,
                ),
            method: "post",
            url: "/admin/invites",
            data: { kind: "enterprise", orgId: "org-1", maxUses: 5, count: 3, bonusCredits: 200, expiresInDays: 7, note: "渠道" },
        },
        {
            name: "setAdminInviteDisabled",
            call: (signal) => setAdminInviteDisabled("CODE-1", { disabled: true }, signal),
            method: "post",
            url: "/admin/invites/CODE-1/status",
            data: { disabled: true },
        },
        {
            name: "getAdminRegSettings",
            call: (signal) => getAdminRegSettings(signal),
            method: "get",
            url: "/admin/settings/registration",
        },
        {
            name: "updateAdminRegSettings",
            call: (signal) =>
                updateAdminRegSettings(
                    { mode: "invite_only", defaultBonusCredits: 100, defaultOrgSeatLimit: 20, creditYuanRate: 0.1 },
                    signal,
                ),
            method: "put",
            url: "/admin/settings/registration",
            data: { mode: "invite_only", defaultBonusCredits: 100, defaultOrgSeatLimit: 20, creditYuanRate: 0.1 },
        },
        {
            name: "listAdminPricing",
            call: (signal) => listAdminPricing(signal),
            method: "get",
            url: "/admin/pricing",
        },
        {
            name: "saveAdminScenarioPrice",
            call: (signal) =>
                saveAdminScenarioPrice(
                    { scenarioKey: "commerce.render", credits: 30, costFen: 120, billingUnit: "per_call", enabled: true },
                    signal,
                ),
            method: "put",
            url: "/admin/pricing/scenario",
            data: { scenarioKey: "commerce.render", credits: 30, costFen: 120, billingUnit: "per_call", enabled: true },
        },
        {
            name: "listAdminTasks",
            call: (signal) => listAdminTasks({ status: "running", source: "commerce", query: "render", page: 1, pageSize: 10 }, signal),
            method: "get",
            url: "/admin/tasks",
            params: { status: "running", source: "commerce", query: "render", page: 1, pageSize: 10 },
        },
        {
            name: "adminTaskAction",
            call: (signal) => adminTaskAction("commerce", "task-1", "recover", "人工恢复", signal),
            method: "post",
            url: "/admin/tasks/commerce/task-1/recover",
            data: { reason: "人工恢复" },
        },
        {
            name: "adminTaskActionWithoutReason",
            call: (signal) => adminTaskAction("canvas", "task-2", "retry", undefined, signal),
            method: "post",
            url: "/admin/tasks/canvas/task-2/retry",
            data: {},
        },
        {
            name: "getAdminAnalytics",
            call: (signal) => getAdminAnalytics("7d", signal),
            method: "get",
            url: "/admin/analytics",
            params: { range: "7d" },
        },
        {
            name: "listAdminAudits",
            call: (signal) => listAdminAudits({ action: "credits.adjust", query: "op-1", page: 1, pageSize: 15 }, signal),
            method: "get",
            url: "/admin/audits",
            params: { action: "credits.adjust", query: "op-1", page: 1, pageSize: 15 },
        },
        {
            name: "getAdminModelCenter",
            call: (signal) => getAdminModelCenter(signal),
            method: "get",
            url: "/admin/models-center",
        },
        {
            name: "saveAdminChannel",
            call: (signal) =>
                saveAdminChannel(
                    { id: "ch-1", name: "官方算力", protocol: "openai", baseUrl: "https://upstream.example/v1", apiKey: "sk-test", maxConcurrency: 4, timeoutSec: 60, enabled: true },
                    signal,
                ),
            method: "post",
            url: "/admin/models-center/channels",
            data: { id: "ch-1", name: "官方算力", protocol: "openai", baseUrl: "https://upstream.example/v1", apiKey: "sk-test", maxConcurrency: 4, timeoutSec: 60, enabled: true },
        },
        {
            name: "deleteAdminChannel",
            call: (signal) => deleteAdminChannel("ch-1", signal),
            method: "delete",
            url: "/admin/models-center/channels/ch-1",
        },
        {
            name: "probeAdminChannel",
            call: (signal) => probeAdminChannel("ch-1", signal),
            method: "post",
            url: "/admin/models-center/channels/ch-1/probe",
            data: {},
        },
        {
            name: "saveAdminCatalogModel",
            call: (signal) =>
                saveAdminCatalogModel(
                    {
                        id: "cat-1",
                        channelId: "ch-1",
                        modelId: "gpt-image-2.6",
                        displayName: "生图 2.6",
                        capability: "image",
                        enabled: true,
                        sortOrder: 1,
                        costFen: 40,
                        priceMultiplierBps: 12000,
                        creditsHint: 12,
                        tags: ["主推"],
                        verified: true,
                    },
                    signal,
                ),
            method: "post",
            url: "/admin/models-center/catalog",
            data: {
                id: "cat-1",
                channelId: "ch-1",
                modelId: "gpt-image-2.6",
                displayName: "生图 2.6",
                capability: "image",
                enabled: true,
                sortOrder: 1,
                costFen: 40,
                priceMultiplierBps: 12000,
                creditsHint: 12,
                tags: ["主推"],
                verified: true,
            },
        },
        {
            name: "deleteAdminCatalogModel",
            call: (signal) => deleteAdminCatalogModel("cat-1", signal),
            method: "delete",
            url: "/admin/models-center/catalog/cat-1",
        },
        {
            name: "bindAdminStage",
            call: (signal) =>
                bindAdminStage({ stage: "image", catalogModelId: "cat-1", model: "gpt-image-2.6", endpoint: "https://upstream.example", key: "sk-test" }, signal),
            method: "post",
            url: "/admin/models-center/stages/bind",
            data: { stage: "image", catalogModelId: "cat-1", model: "gpt-image-2.6", endpoint: "https://upstream.example", key: "sk-test" },
        },
        {
            name: "verifyAdminStage",
            call: (signal) => verifyAdminStage("video", signal),
            method: "post",
            url: "/admin/models-center/stages/verify",
            data: { stage: "video" },
        },
        {
            name: "saveAdminExternalProvider",
            call: (signal) => saveAdminExternalProvider({ provider: "search", endpoint: "https://search.example", key: "sk-search" }, signal),
            method: "post",
            url: "/admin/models-center/external",
            data: { provider: "search", endpoint: "https://search.example", key: "sk-search" },
        },
    ];

    test("所有管理端与注册接口使用正确的路径、方法、查询参数与请求体并透传 AbortSignal", async () => {
        for (const item of cases) {
            const controller = new AbortController();
            installOkAdapter({ case: item.name });
            const result = await item.call(controller.signal);

            expect(recorded).toHaveLength(1);
            expect({ name: item.name, method: recorded[0]?.method, url: recorded[0]?.url }).toEqual({
                name: item.name,
                method: item.method,
                url: item.url,
            });
            if (item.params) expect(recorded[0]?.params).toEqual(item.params);
            else expect(recorded[0]?.params).toBeUndefined();
            if (item.data !== undefined) expect(recorded[0]?.data).toEqual(item.data);
            expect(recorded[0]?.signal).toBe(controller.signal);
            expect(result).toEqual({ case: item.name });
        }
    });

    test("导出地址指向后台分析导出接口", () => {
        expect(adminAnalyticsExportUrl("today")).toBe("/api/admin/analytics/export?range=today");
        expect(adminAnalyticsExportUrl("30d")).toBe("/api/admin/analytics/export?range=30d");
    });

    test("业务非零 code 透传为带 reason 的 ApiError", async () => {
        installErrorAdapter({ code: 40301, data: null, msg: "无操作权限", reason: "admin_forbidden" });
        const error = await getAdminUserDetail("u-1").catch((caught) => caught);

        expect(error).toBeInstanceOf(ApiError);
        expect(error).toMatchObject({
            code: 40301,
            reason: "admin_forbidden",
            message: "无操作权限",
        });
    });
});

describe("托管预览模式前台模型只选不配", () => {
    test("默认模型区域展示托管说明且不出现渠道与密钥配置入口", () => {
        enterCreativePreview();
        const config = previewConfig();
        const markup = renderToStaticMarkup(
            createElement(ModelDefaultGrid, { config, onChange: () => {}, onOpenChannels: () => {} }),
        );

        expect(markup).toContain("模型由平台运营统一配置，此处仅可选择各场景默认使用的已上架模型");
        expect(markup).toContain("默认生图模型");
        expect(markup).toContain("后台生图模型");
        expect(markup).not.toContain("添加模型渠道");
        expect(markup).not.toContain("添加渠道");
        expect(markup).not.toContain("API Key");
        expect(markup).not.toContain("Base URL");
        expect(markup).not.toContain("删除渠道");
    });

    test("独立单机模式仍保留添加模型渠道引导", () => {
        const markup = renderToStaticMarkup(
            createElement(ModelDefaultGrid, { config: defaultConfig, onChange: () => {}, onOpenChannels: () => {} }),
        );
        expect(markup).toContain("添加模型渠道");
    });

    test("渠道设置面板在预览模式下只展示只读说明，不渲染任何编辑控件", () => {
        enterCreativePreview();
        const markup = renderToStaticMarkup(createElement(ChannelSettingsPane, { embedded: true }));

        expect(markup).toContain("模型由平台运营统一配置，此处仅可选择各场景默认使用的已上架模型");
        expect(markup).not.toContain("<form");
        expect(markup).not.toContain("<input");
        expect(markup).not.toContain("<button");
        expect(markup).not.toContain("添加模型服务");
        expect(markup).not.toContain("添加渠道");
        expect(markup).not.toContain("API Key");
        expect(markup).not.toContain("Base URL");
        expect(markup).not.toContain("删除渠道");
        expect(markup).not.toContain("自定义模型");
        expect(markup).not.toContain("拉取模型");
    });

    test("设置中心默认落到默认模型选择并隐藏渠道与 MCP 配置页", () => {
        enterCreativePreview();
        expect(resolveModalSection(null)).toBe("models");
        expect(resolveModalSection("channels")).toBe("models");
        expect(resolveModalSection("mcp")).toBe("models");
    });

    test("托管预览模式侧栏仅对管理员展示指向 /admin 的运营后台入口", () => {
        enterCreativePreview();
        const adminRoutes = buildWorkspaceNavGroups({ pluginCenterEnabled: false }, true).groups
            .flatMap((group) => group.items);
        const adminItem = adminRoutes.find((item) => item.to === "/admin");
        expect(adminItem).toMatchObject({ id: "admin", title: "运营后台", to: "/admin" });
        expect(adminRoutes.some((item) => item.to === "/operations")).toBe(false);

        const userRoutes = buildWorkspaceNavGroups({ pluginCenterEnabled: false }, false).groups
            .flatMap((group) => group.items);
        expect(userRoutes.some((item) => item.to === "/admin" || item.title.includes("运营"))).toBe(false);
    });

    test("非预览模式不新增运营后台入口", () => {
        const routes = buildWorkspaceNavGroups({ pluginCenterEnabled: false }, true).groups
            .flatMap((group) => group.items);
        expect(routes.some((item) => item.to === "/admin" || item.to === "/operations")).toBe(false);
    });

    test("设置工作区在预览模式下渲染默认模型选择与托管说明，不渲染渠道编辑", () => {
        enterCreativePreview();
        useConfigStore.getState().replaceConfig(previewConfig());
        const markup = renderToStaticMarkup(
            createElement(
                BeefTVConnectionProvider,
                null,
                createElement(SettingsWorkspaceContent, {
                    active: "models",
                    onSelect: () => {},
                    activeModalOpen: false,
                    showShortcut: false,
                }),
            ),
        );
        expect(markup).toContain("默认模型");
        expect(markup).toContain("模型由平台运营统一配置，此处仅可选择各场景默认使用的已上架模型");
        expect(markup).toContain('aria-label="默认生图模型"');
        expect(markup).not.toContain("模型与渠道");
        expect(markup).not.toContain("外部工具 (MCP)");
        expect(markup).not.toContain("添加模型服务");
        expect(markup).not.toContain("添加模型渠道");
        expect(markup).not.toContain("Base URL");
    });
});
