import { compactApiParams, http } from "@/services/api/request";

/**
 * 运营后台与公开注册的唯一 JSON 契约源。
 * 所有前端页面与 Wave 2 后端 `/api/admin/*`、`/api/auth/*` 共享此处类型与路径。
 */

const ADMIN_BASE = "/admin";
const AUTH_BASE = "/auth";

function adminPath(...segments: string[]) {
    return `${ADMIN_BASE}/${segments.map((segment) => encodeURIComponent(segment)).join("/")}`;
}

function compactQuery(params: Record<string, string | number | undefined>) {
    return compactApiParams(params);
}

export type RegistrationMode = "invite_only" | "open" | "admin_only";
export type AdminAccountType = "personal" | "enterprise";
export type AdminAccountRole = "admin" | "user" | "promoter";
export type AdminOrgRole = "org_owner" | "org_manager" | "org_member";
export type AdminTaskSource = "canvas" | "oneclick" | "commerce";
export type AdminTaskStatus = "queued" | "running" | "succeeded" | "failed" | "cancelled" | "needs_attention";
export type AdminTaskAction = "recover" | "cancel" | "retry";
export type AdminAnalyticsRange = "today" | "7d" | "30d";
export type AdminScenarioCategory = "canvas" | "oneclick" | "toolbox" | "commerce";
export type AdminBillingUnit = "per_call" | "per_sec" | "per_min";

/** ---------- 认证与注册 ---------- */

export type PublicAuthConfig = {
    registrationMode: RegistrationMode;
    defaultBonusCredits: number;
    enterpriseApplicationEnabled?: boolean;
    loginMethods?: {
        password?: boolean;
        phoneSms?: boolean;
        wechat?: boolean;
    };
};

export type RegisterPayload = {
    accountType: AdminAccountType;
    username: string;
    password: string;
    inviteCode?: string;
    companyName?: string;
    displayName?: string;
};

export type RegisterResult = {
    userId: string;
    username: string;
    accountType: AdminAccountType;
    orgId?: string;
};

export function getPublicAuthConfig(signal?: AbortSignal) {
    return http.get<PublicAuthConfig>(`${AUTH_BASE}/config`, { signal });
}

export function registerAccount(payload: RegisterPayload, signal?: AbortSignal) {
    return http.post<RegisterResult>(`${AUTH_BASE}/register`, payload, { signal });
}

export type EnterpriseApplicationPayload = {
    companyName: string;
    contactName: string;
    contactPhone: string;
    contactEmail?: string;
    note?: string;
};

export type EnterpriseApplicationResult = {
    id: string;
    companyName: string;
    status: "pending";
    createdAt: string;
};

export type AdminEnterpriseApplication = {
    id: string;
    companyName: string;
    contactName: string;
    contactPhone: string;
    contactEmail: string;
    note: string;
    status: "pending" | "approved" | "rejected";
    reviewNote: string;
    reviewedBy: string;
    reviewedAt?: string;
    createdAt: string;
    updatedAt: string;
};

export type AdminEnterpriseApplicationListParams = {
    status?: string;
    query?: string;
    page?: number;
    pageSize?: number;
};

export type AdminEnterpriseApplicationReviewResult = {
    application: AdminEnterpriseApplication;
    organization?: AdminOrganization;
    inviteCode?: {
        code: string;
        kind: string;
        orgId: string;
        maxUses: number;
        usedCount: number;
        note: string;
        createdAt: string;
    };
};

export function submitEnterpriseApplication(payload: EnterpriseApplicationPayload, signal?: AbortSignal) {
    return http.post<EnterpriseApplicationResult>(`${AUTH_BASE}/enterprise-applications`, payload, { signal });
}

export function listAdminEnterpriseApplications(params: AdminEnterpriseApplicationListParams = {}, signal?: AbortSignal) {
    return http.get<{ applications: AdminEnterpriseApplication[]; total: number; page: number }>(adminPath("enterprise-applications"), {
        params: compactQuery({
            status: params.status,
            query: params.query,
            page: params.page,
            pageSize: params.pageSize,
        }),
        signal,
    });
}

export function reviewAdminEnterpriseApplication(
    applicationId: string,
    payload: { decision: "approve" | "reject"; note?: string },
    signal?: AbortSignal,
) {
    return http.post<AdminEnterpriseApplicationReviewResult>(
        adminPath("enterprise-applications", applicationId, "review"),
        payload,
        { signal },
    );
}

/** ---------- 用户与企业组织管理 ---------- */

export type AdminAccountItem = {
    id: string;
    username: string;
    displayName: string;
    role: AdminAccountRole;
    accountType: AdminAccountType;
    registerSource: string;
    disabled: boolean;
    disabledReason: string;
    disabledAt?: string;
    mustChangePassword: boolean;
    credits: number;
    orgId?: string;
    orgName?: string;
    orgRole?: AdminOrgRole;
    lastLoginAt?: string;
    lastLoginIp?: string;
    createdAt: string;
};

export type AdminUserOrgMembership = {
    orgId: string;
    orgName: string;
    orgRole: AdminOrgRole;
    monthlyQuota: number;
    monthlyUsed: number;
    status: "active" | "disabled";
    joinedAt: string;
};

export type AdminLedgerItem = {
    id: string;
    userId: string;
    delta: number;
    balanceAfter: number;
    reason: string;
    operatorId?: string;
    operatorName?: string;
    operationId?: string;
    createdAt: string;
};

export type AdminAccountDetail = {
    account: AdminAccountItem;
    organizations: AdminUserOrgMembership[];
    activeSessionCount: number;
    recentLedger: AdminLedgerItem[];
};

export type AdminOrganization = {
    id: string;
    name: string;
    status: "active" | "suspended";
    seatLimit: number;
    memberCount: number;
    credits: number;
    discountBps: number;
    concurrencyLimit: number;
    contactName: string;
    ownerUserId: string;
    ownerUsername: string;
    createdAt: string;
    updatedAt: string;
};

export type AdminOrgMember = {
    orgId: string;
    userId: string;
    username: string;
    displayName: string;
    orgRole: AdminOrgRole;
    monthlyQuota: number;
    monthlyUsed: number;
    status: "active" | "disabled";
    disabled: boolean;
    joinedAt: string;
};

export type AdminInviteCode = {
    code: string;
    kind: "any" | "personal" | "enterprise" | "org_member";
    orgId: string;
    orgName?: string;
    maxUses: number;
    usedCount: number;
    bonusCredits: number;
    expiresAt?: string;
    disabled: boolean;
    note: string;
    createdBy: string;
    createdAt: string;
};

export type AdminRegistrationSettings = {
    mode: RegistrationMode;
    defaultBonusCredits: number;
    defaultOrgSeatLimit: number;
    creditYuanRate: number;
};

export type AdminUserListParams = {
    query?: string;
    accountType?: string;
    status?: string;
    role?: string;
    orgId?: string;
    page?: number;
    pageSize?: number;
};

export type AdminUserListResult = {
    users: AdminAccountItem[];
    total: number;
    page: number;
};

export type AdminCreateUserPayload = {
    username: string;
    password: string;
    role?: AdminAccountRole;
    accountType: AdminAccountType;
    displayName?: string;
    companyName?: string;
    orgId?: string;
    initialCredits?: number;
};

export type AdminCreditAdjustPayload = {
    delta: number;
    reason: string;
    operationId: string;
};

export type AdminOrgListParams = {
    query?: string;
    status?: string;
    page?: number;
    pageSize?: number;
};

export type AdminOrgListResult = {
    orgs: AdminOrganization[];
    total: number;
    page: number;
};

export type AdminOrgUpdatePayload = Partial<{
    name: string;
    status: "active" | "suspended";
    seatLimit: number;
    discountBps: number;
    concurrencyLimit: number;
    contactName: string;
}>;

export type AdminOrgMemberAddPayload = {
    userId: string;
    orgRole: string;
    monthlyQuota?: number;
};

export type AdminOrgMemberUpdatePayload = {
    orgRole?: string;
    monthlyQuota?: number;
    status?: string;
};

export type AdminInviteListParams = {
    page?: number;
    pageSize?: number;
};

export type AdminInviteCreatePayload = {
    kind: string;
    orgId?: string;
    maxUses?: number;
    count?: number;
    bonusCredits?: number;
    expiresInDays?: number;
    note?: string;
};

export function listAdminUsers(params: AdminUserListParams = {}, signal?: AbortSignal) {
    return http.get<AdminUserListResult>(adminPath("users"), {
        params: compactQuery({
            query: params.query,
            accountType: params.accountType,
            status: params.status,
            role: params.role,
            orgId: params.orgId,
            page: params.page,
            pageSize: params.pageSize,
        }),
        signal,
    });
}

export function createAdminUser(payload: AdminCreateUserPayload, signal?: AbortSignal) {
    return http.post<AdminAccountItem>(adminPath("users"), payload, { signal });
}

export function getAdminUserDetail(userId: string, signal?: AbortSignal) {
    return http.get<AdminAccountDetail>(adminPath("users", userId), { signal });
}

export function setAdminUserDisabled(userId: string, payload: { disabled: boolean; reason?: string }, signal?: AbortSignal) {
    return http.post<AdminAccountItem>(adminPath("users", userId, "status"), payload, { signal });
}

export function resetAdminUserPassword(userId: string, payload: { password: string }, signal?: AbortSignal) {
    return http.post<{ reset: boolean }>(adminPath("users", userId, "reset-password"), payload, { signal });
}

export function kickAdminUserSessions(userId: string, signal?: AbortSignal) {
    return http.post<{ kicked: number }>(adminPath("users", userId, "kick"), {}, { signal });
}

export function adjustAdminUserCredits(userId: string, payload: AdminCreditAdjustPayload, signal?: AbortSignal) {
    return http.post<AdminAccountItem>(adminPath("users", userId, "credits"), payload, { signal });
}

export function setAdminUserRole(userId: string, payload: { role: AdminAccountRole }, signal?: AbortSignal) {
    return http.post<{ account: AdminAccountItem; user: AdminAccountItem }>(adminPath("users", userId, "role"), payload, { signal });
}

/** ---------- 推广归属分配 ---------- */

export type AdminPromotionAssignment = {
    id: string;
    promoterUserId: string;
    promoterName?: string;
    productId: string;
    productTitle: string;
    shortTitle: string;
    category: string;
    shopName: string;
    coverUrl: string;
    salePrice: number;
    note: string;
    assignedBy: string;
    createdAt: string;
    updatedAt: string;
};

export type AdminPromotionAssignmentListParams = {
    promoterUserId?: string;
    query?: string;
    page?: number;
    pageSize?: number;
};

export type AdminPromotionAssignmentPayload = {
    promoterUserId: string;
    productId: string;
    productTitle: string;
    shortTitle?: string;
    category?: string;
    shopName?: string;
    coverUrl?: string;
    salePrice?: number;
    note?: string;
};

export function listAdminPromotionAssignments(params: AdminPromotionAssignmentListParams = {}, signal?: AbortSignal) {
    return http.get<{ assignments: AdminPromotionAssignment[]; total: number; page: number }>(
        adminPath("promotions", "assignments"),
        {
            params: compactQuery({
                promoterUserId: params.promoterUserId,
                query: params.query,
                page: params.page,
                pageSize: params.pageSize,
            }),
            signal,
        },
    );
}

export function createAdminPromotionAssignment(payload: AdminPromotionAssignmentPayload, signal?: AbortSignal) {
    return http.post<{ assignment: AdminPromotionAssignment }>(adminPath("promotions", "assignments"), payload, { signal });
}

export function deleteAdminPromotionAssignment(assignmentId: string, signal?: AbortSignal) {
    return http.delete<{ deleted: boolean }>(adminPath("promotions", "assignments", assignmentId), { signal });
}

export function listAdminOrgs(params: AdminOrgListParams = {}, signal?: AbortSignal) {
    return http.get<AdminOrgListResult>(adminPath("orgs"), {
        params: compactQuery({
            query: params.query,
            status: params.status,
            page: params.page,
            pageSize: params.pageSize,
        }),
        signal,
    });
}

export function updateAdminOrg(orgId: string, payload: AdminOrgUpdatePayload, signal?: AbortSignal) {
    return http.put<AdminOrganization>(adminPath("orgs", orgId), payload, { signal });
}

export function adjustAdminOrgCredits(orgId: string, payload: AdminCreditAdjustPayload, signal?: AbortSignal) {
    return http.post<AdminOrganization>(adminPath("orgs", orgId, "credits"), payload, { signal });
}

export function listAdminOrgMembers(orgId: string, signal?: AbortSignal) {
    return http.get<{ members: AdminOrgMember[] }>(adminPath("orgs", orgId, "members"), { signal });
}

export function addAdminOrgMember(orgId: string, payload: AdminOrgMemberAddPayload, signal?: AbortSignal) {
    return http.post<AdminOrgMember>(adminPath("orgs", orgId, "members"), payload, { signal });
}

export function updateAdminOrgMember(orgId: string, userId: string, payload: AdminOrgMemberUpdatePayload, signal?: AbortSignal) {
    return http.put<AdminOrgMember>(adminPath("orgs", orgId, "members", userId), payload, { signal });
}

export function listAdminInvites(params: AdminInviteListParams = {}, signal?: AbortSignal) {
    return http.get<{ invites: AdminInviteCode[]; total: number; page: number }>(adminPath("invites"), {
        params: compactQuery({ page: params.page, pageSize: params.pageSize }),
        signal,
    });
}

export function createAdminInvites(payload: AdminInviteCreatePayload, signal?: AbortSignal) {
    return http.post<{ invites: AdminInviteCode[] }>(adminPath("invites"), payload, { signal });
}

export function setAdminInviteDisabled(code: string, payload: { disabled: boolean }, signal?: AbortSignal) {
    return http.post<AdminInviteCode>(adminPath("invites", code, "status"), payload, { signal });
}

export function getAdminRegSettings(signal?: AbortSignal) {
    return http.get<AdminRegistrationSettings>(adminPath("settings", "registration"), { signal });
}

export function updateAdminRegSettings(payload: AdminRegistrationSettings, signal?: AbortSignal) {
    return http.put<AdminRegistrationSettings>(adminPath("settings", "registration"), payload, { signal });
}

/** ---------- 定价管理 ---------- */

export type AdminScenarioPrice = {
    fixedBillingUnit?: boolean;
    scenarioKey: string;
    category: AdminScenarioCategory;
    label: string;
    stageRef: string;
    credits: number;
    costFen: number;
    billingUnit: AdminBillingUnit;
    enabled: boolean;
    version: number;
    grossMarginPct: number;
    updatedAt: string;
};

export type AdminPricingResult = {
    scenarios: AdminScenarioPrice[];
    creditYuanRate: number;
};

export type AdminScenarioPricePayload = {
    scenarioKey: string;
    credits: number;
    costFen: number;
    billingUnit: string;
    enabled: boolean;
};

export function listAdminPricing(signal?: AbortSignal) {
    return http.get<AdminPricingResult>(adminPath("pricing"), { signal });
}

export function saveAdminScenarioPrice(payload: AdminScenarioPricePayload, signal?: AbortSignal) {
    return http.put<AdminScenarioPrice>(adminPath("pricing", "scenario"), payload, { signal });
}

/** ---------- 统一任务监控 ---------- */

export type AdminTaskItem = {
    id: string;
    source: AdminTaskSource;
    kind: string;
    stage: string;
    status: AdminTaskStatus;
    progress: number;
    userId: string;
    username: string;
    orgName?: string;
    model: string;
    externalId?: string;
    error?: string;
    durationSec: number;
    timedOut: boolean;
    canRecover: boolean;
    canCancel: boolean;
    canRetry: boolean;
    /** 仅一键创作任务在仍持有预留报价时非零，展示预留/已消耗/待核对积分。 */
    reservedCredits: number;
    committedCredits: number;
    refundableCredits: number;
    inflightCredits: number;
    createdAt: string;
    updatedAt: string;
};

export type AdminTasksSummary = {
    queued: number;
    running: number;
    timedOut: number;
    failedToday: number;
    totalActive: number;
    needsAttention: number;
    attentionReservedCredits: number;
    attentionInflightCredits: number;
};

export type AdminTaskListParams = {
    status?: string;
    source?: string;
    query?: string;
    page?: number;
    pageSize?: number;
};

export type AdminTaskListResult = {
    summary: AdminTasksSummary;
    tasks: AdminTaskItem[];
    total: number;
    page: number;
};

export function listAdminTasks(params: AdminTaskListParams = {}, signal?: AbortSignal) {
    return http.get<AdminTaskListResult>(adminPath("tasks"), {
        params: compactQuery({
            status: params.status,
            source: params.source,
            query: params.query,
            page: params.page,
            pageSize: params.pageSize,
        }),
        signal,
    });
}

export function adminTaskAction(source: AdminTaskSource, taskId: string, action: AdminTaskAction, reason?: string, signal?: AbortSignal) {
    const payload = reason ? { reason } : {};
    return http.post<AdminTaskItem>(adminPath("tasks", source, taskId, action), payload, { signal });
}

/** ---------- 数据分析与审计 ---------- */

export type AdminAnalyticsKpi = {
    totalUsers: number;
    newUsers: number;
    activeUsers: number;
    totalOrgs: number;
    activeOrgs: number;
    totalTasks: number;
    succeededTasks: number;
    failedTasks: number;
    successRatePct: number;
    avgDurationSec: number;
    creditsRecharged: number;
    creditsConsumed: number;
    estimatedRevenueFen: number;
    estimatedCostFen: number;
    grossMarginPct: number;
};

export type AdminAnalyticsDailyTrend = {
    date: string;
    newUsers: number;
    tasksTotal: number;
    tasksSucceeded: number;
    tasksFailed: number;
    creditsConsumed: number;
};

export type AdminAnalyticsFailureReason = {
    reason: string;
    count: number;
};

export type AdminAnalyticsScenarioBreakdown = {
    category: string;
    label: string;
    tasks: number;
    credits: number;
};

export type AdminAnalyticsModelBreakdown = {
    model: string;
    tasks: number;
    succeeded: number;
    failed: number;
};

export type AdminAnalyticsTopConsumer = {
    accountId: string;
    username: string;
    accountType: string;
    orgName?: string;
    creditsConsumed: number;
    taskCount: number;
};

export type AdminAnalyticsData = {
    range: AdminAnalyticsRange;
    kpi: AdminAnalyticsKpi;
    dailyTrend: AdminAnalyticsDailyTrend[];
    failureReasons: AdminAnalyticsFailureReason[];
    scenarioBreakdown: AdminAnalyticsScenarioBreakdown[];
    modelBreakdown: AdminAnalyticsModelBreakdown[];
    topConsumers: AdminAnalyticsTopConsumer[];
};

export type AdminAuditItem = {
    id: string;
    action: string;
    actorId: string;
    actorUsername: string;
    targetType: string;
    targetId: string;
    detail?: string;
    reason?: string;
    createdAt: string;
};

export type AdminAuditListParams = {
    action?: string;
    query?: string;
    page?: number;
    pageSize?: number;
};

export type AdminAuditListResult = {
    audits: AdminAuditItem[];
    total: number;
    page: number;
};

export function getAdminAnalytics(range: AdminAnalyticsRange, signal?: AbortSignal) {
    return http.get<AdminAnalyticsData>(adminPath("analytics"), {
        params: { range },
        signal,
    });
}

export function adminAnalyticsExportUrl(range: AdminAnalyticsRange) {
    return `/api${adminPath("analytics", "export")}?range=${encodeURIComponent(range)}`;
}

export function listAdminAudits(params: AdminAuditListParams = {}, signal?: AbortSignal) {
    return http.get<AdminAuditListResult>(adminPath("audits"), {
        params: compactQuery({
            action: params.action,
            query: params.query,
            page: params.page,
            pageSize: params.pageSize,
        }),
        signal,
    });
}

/** ---------- 全局模型配置中心（后台专属） ---------- */

export type AdminModelChannel = {
    id: string;
    name: string;
    protocol: string;
    baseUrl: string;
    keyPreview: string;
    hasKey: boolean;
    maxConcurrency: number;
    timeoutSec: number;
    enabled: boolean;
    updatedAt: string;
};

export type AdminCatalogModel = {
    id: string;
    channelId: string;
    channelName?: string;
    modelId: string;
    displayName: string;
    capability: string;
    enabled: boolean;
    sortOrder: number;
    costFen: number;
    priceMultiplierBps: number;
    creditsHint: number;
    tags: string[];
    verified: boolean;
    updatedAt: string;
};

export type AdminStageBinding = {
    stage: string;
    label: string;
    kind: string;
    model: string;
    endpoint: string;
    verified: boolean;
    hasKey: boolean;
    version: number;
};

export type AdminExternalConfig = {
    provider: string;
    label: string;
    defaultEndpoint: string;
    endpoint: string;
    hasKey: boolean;
    source: string;
};

export type AdminModelCenterData = {
    channels: AdminModelChannel[];
    catalog: AdminCatalogModel[];
    stages: AdminStageBinding[];
    external: AdminExternalConfig[];
};

export type AdminChannelSavePayload = {
    id?: string;
    name: string;
    protocol: string;
    baseUrl: string;
    apiKey?: string;
    maxConcurrency?: number;
    timeoutSec?: number;
    enabled?: boolean;
};

export type AdminCatalogModelSavePayload = {
    id?: string;
    channelId: string;
    modelId: string;
    displayName?: string;
    capability: string;
    enabled?: boolean;
    sortOrder?: number;
    costFen?: number;
    priceMultiplierBps?: number;
    creditsHint?: number;
    tags?: string[];
    verified?: boolean;
};

export type AdminStageBindPayload = {
    stage: string;
    catalogModelId?: string;
    model?: string;
    endpoint?: string;
    key?: string;
};

export type AdminExternalProviderPayload = {
    provider: string;
    endpoint?: string;
    key: string;
};

export function getAdminModelCenter(signal?: AbortSignal) {
    return http.get<AdminModelCenterData>(adminPath("models-center"), { signal });
}

export function saveAdminChannel(payload: AdminChannelSavePayload, signal?: AbortSignal) {
    return http.post<AdminModelChannel>(adminPath("models-center", "channels"), payload, { signal });
}

export function deleteAdminChannel(id: string, signal?: AbortSignal) {
    return http.delete<{ deleted: boolean }>(adminPath("models-center", "channels", id), { signal });
}

export function probeAdminChannel(id: string, signal?: AbortSignal) {
    return http.post<{ models: string[] }>(adminPath("models-center", "channels", id, "probe"), {}, { signal });
}

export function saveAdminCatalogModel(payload: AdminCatalogModelSavePayload, signal?: AbortSignal) {
    return http.post<AdminCatalogModel>(adminPath("models-center", "catalog"), payload, { signal });
}

export function deleteAdminCatalogModel(id: string, signal?: AbortSignal) {
    return http.delete<{ deleted: boolean }>(adminPath("models-center", "catalog", id), { signal });
}

export function bindAdminStage(payload: AdminStageBindPayload, signal?: AbortSignal) {
    return http.post<AdminStageBinding>(adminPath("models-center", "stages", "bind"), payload, { signal });
}

export function verifyAdminStage(stage: string, signal?: AbortSignal) {
    return http.post<AdminStageBinding>(adminPath("models-center", "stages", "verify"), { stage }, { signal });
}

export function saveAdminExternalProvider(payload: AdminExternalProviderPayload, signal?: AbortSignal) {
    return http.post<AdminExternalConfig>(adminPath("models-center", "external"), payload, { signal });
}
