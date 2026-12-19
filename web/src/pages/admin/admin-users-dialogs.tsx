import { Input, Select } from "antd";
import { Loader2 } from "lucide-react";
import { useEffect, useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import type {
    AdminAccountDetail,
    AdminAccountItem,
    AdminAccountRole,
    AdminOrganization,
} from "@/services/api/creative-admin";
import {
    adjustAdminUserCredits,
    createAdminUser,
    getAdminUserDetail,
    kickAdminUserSessions,
    listAdminOrgs,
    resetAdminUserPassword,
    setAdminUserDisabled,
} from "@/services/api/creative-admin";

import { CreditAdjustDialog } from "./admin-dialogs";
import {
    AdminField,
    AdminModal,
    AdminNotice,
    AdminPasswordField,
    RequiredMark,
    freshRequestSignal,
    type AdminNoticePayload,
} from "./admin-shared";
import {
    ADMIN_ACCOUNT_TYPE_LABELS,
    ADMIN_ORG_ROLE_LABELS,
    ADMIN_ROLE_LABELS,
    adminErrorMessage,
    formatCredits,
    formatDateTime,
    formatNumber,
    formatRegisterSource,
    formatSignedCredits,
    isAbortError,
} from "./admin-utils";

type CreateMode = "personal" | "enterprise_new" | "enterprise_join";

export function CreateUserDialog({
    open,
    onClose,
    onCreated,
}: {
    open: boolean;
    onClose: () => void;
    onCreated: (notice: AdminNoticePayload) => void;
}) {
    const [mode, setMode] = useState<CreateMode>("personal");
    const [username, setUsername] = useState("");
    const [password, setPassword] = useState("");
    const [displayName, setDisplayName] = useState("");
    const [companyName, setCompanyName] = useState("");
    const [orgId, setOrgId] = useState("");
    const [orgs, setOrgs] = useState<AdminOrganization[]>([]);
    const [orgsLoading, setOrgsLoading] = useState(false);
    const [orgsError, setOrgsError] = useState("");
    const [initialCredits, setInitialCredits] = useState("0");
    const [role, setRole] = useState<AdminAccountRole>("user");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!open) return;
        setMode("personal");
        setUsername("");
        setPassword("");
        setDisplayName("");
        setCompanyName("");
        setOrgId("");
        setInitialCredits("0");
        setRole("user");
        setBusy(false);
        setError("");
        setOrgsError("");
    }, [open]);

    useEffect(() => {
        if (!open || mode !== "enterprise_join") return;
        const controller = new AbortController();
        setOrgsLoading(true);
        setOrgsError("");
        listAdminOrgs({ status: "active", page: 1, pageSize: 100 }, controller.signal)
            .then((result) => {
                if (controller.signal.aborted) return;
                setOrgs(Array.isArray(result.orgs) ? result.orgs : []);
                setOrgsLoading(false);
            })
            .catch((caught: unknown) => {
                if (controller.signal.aborted || isAbortError(caught)) return;
                setOrgsError(adminErrorMessage(caught, "企业列表加载失败，请稍后重试。"));
                setOrgsLoading(false);
            });
        return () => controller.abort();
    }, [open, mode]);

    async function handleSubmit() {
        if (busy) return;
        setError("");
        const normalizedUsername = username.trim();
        const trimmedDisplayName = displayName.trim();
        const trimmedCompanyName = companyName.trim();
        if (normalizedUsername.length < 3 || normalizedUsername.length > 64 || /\s/.test(normalizedUsername)) {
            setError("用户名需为 3–64 位且不能包含空白字符。");
            return;
        }
        if ([...password].length < 6) {
            setError("密码至少需要 6 位字符。");
            return;
        }
        if (trimmedDisplayName.length > 80) {
            setError("昵称不能超过 80 个字符。");
            return;
        }
        if (mode === "enterprise_new" && !trimmedCompanyName) {
            setError("新建企业主账号必须填写公司名称。");
            return;
        }
        if (mode === "enterprise_join" && !orgId) {
            setError("加入已有企业子账号必须选择企业组织。");
            return;
        }
        const creditsValue = initialCredits.trim() === "" ? 0 : Number(initialCredits);
        if (!/^\d+$/.test(initialCredits.trim() || "0") || !Number.isInteger(creditsValue) || creditsValue < 0) {
            setError("初始赠送积分需为不小于 0 的整数。");
            return;
        }
        setBusy(true);
        try {
            const created = await createAdminUser(
                {
                    username: normalizedUsername,
                    password,
                    role,
                    accountType: mode === "personal" ? "personal" : "enterprise",
                    ...(trimmedDisplayName ? { displayName: trimmedDisplayName } : {}),
                    ...(mode === "enterprise_new" ? { companyName: trimmedCompanyName } : {}),
                    ...(mode === "enterprise_join" ? { orgId } : {}),
                    ...(creditsValue > 0 ? { initialCredits: creditsValue } : {}),
                },
                freshRequestSignal(),
            );
            onCreated({ tone: "success", text: `用户 ${created.username || normalizedUsername} 已创建。` });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "新建用户失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={open}
            title="新建用户"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="确认创建"
            busy={busy}
            width={560}
        >
            <AdminField label="账号类型">
                <SegmentedControl<CreateMode>
                    value={mode}
                    onChange={setMode}
                    ariaLabel="账号类型"
                    options={[
                        { value: "personal", label: "个人账号" },
                        { value: "enterprise_new", label: "新建企业主账号" },
                        { value: "enterprise_join", label: "加入已有企业子账号" },
                    ]}
                />
            </AdminField>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label={<>用户名<RequiredMark /></>} htmlFor="admin-create-username">
                    <Input
                        id="admin-create-username"
                        value={username}
                        onChange={(event) => setUsername(event.target.value)}
                        autoComplete="off"
                        placeholder="3–64 位用户名"
                        aria-label="用户名"
                    />
                </AdminField>
                <AdminField label="昵称（可选）" htmlFor="admin-create-display-name">
                    <Input
                        id="admin-create-display-name"
                        value={displayName}
                        onChange={(event) => setDisplayName(event.target.value)}
                        autoComplete="off"
                        placeholder="展示用昵称"
                        aria-label="昵称"
                    />
                </AdminField>
            </div>
            <AdminPasswordField value={password} onChange={setPassword} label="初始密码" ariaLabel="初始密码" />
            {mode === "enterprise_new" ? (
                <AdminField label={<>公司名称<RequiredMark /></>} htmlFor="admin-create-company">
                    <Input
                        id="admin-create-company"
                        value={companyName}
                        onChange={(event) => setCompanyName(event.target.value)}
                        placeholder="将创建企业组织并绑定为企业主账号"
                        aria-label="公司名称"
                    />
                </AdminField>
            ) : null}
            {mode === "enterprise_join" ? (
                <AdminField
                    label={<>所属企业<RequiredMark /></>}
                    htmlFor="admin-create-org"
                    error={orgsError || undefined}
                    hint={!orgsLoading && !orgsError && orgs.length === 0 ? "暂无可选企业，请先在「企业与邀请码」中创建企业。" : undefined}
                >
                    <Select
                        id="admin-create-org"
                        className="w-full"
                        value={orgId || undefined}
                        loading={orgsLoading}
                        placeholder="选择已有企业"
                        aria-label="所属企业"
                        options={orgs.map((org) => ({ value: org.id, label: `${org.name}（${org.memberCount}/${org.seatLimit} 席位）` }))}
                        onChange={(value) => setOrgId(String(value || ""))}
                    />
                </AdminField>
            ) : null}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label="初始赠送积分" htmlFor="admin-create-credits" hint="0 表示不赠送初始积分。">
                    <Input
                        id="admin-create-credits"
                        type="number"
                        min={0}
                        step={1}
                        inputMode="numeric"
                        value={initialCredits}
                        onChange={(event) => setInitialCredits(event.target.value)}
                        aria-label="初始赠送积分"
                    />
                </AdminField>
                <AdminField label="平台角色">
                    <SegmentedControl<AdminAccountRole>
                        value={role}
                        onChange={setRole}
                        ariaLabel="平台角色"
                        options={[
                            { value: "user", label: ADMIN_ROLE_LABELS.user },
                            { value: "promoter", label: ADMIN_ROLE_LABELS.promoter },
                            { value: "admin", label: ADMIN_ROLE_LABELS.admin },
                        ]}
                    />
                </AdminField>
            </div>
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function UserStatusDialog({
    target,
    onClose,
    onSaved,
}: {
    target: AdminAccountItem | null;
    onClose: () => void;
    onSaved: (notice: AdminNoticePayload) => void;
}) {
    const [reason, setReason] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const nextDisabled = target ? !target.disabled : false;

    useEffect(() => {
        if (!target) return;
        setReason("");
        setBusy(false);
        setError("");
    }, [target]);

    async function handleSubmit() {
        if (!target || busy) return;
        setError("");
        const trimmedReason = reason.trim();
        if (nextDisabled && !trimmedReason) {
            setError("禁用账号必须填写原因。");
            return;
        }
        setBusy(true);
        try {
            await setAdminUserDisabled(
                target.id,
                { disabled: nextDisabled, ...(trimmedReason ? { reason: trimmedReason } : {}) },
                freshRequestSignal(),
            );
            onSaved({
                tone: "success",
                text: `${target.username} 已${nextDisabled ? "禁用" : "启用"}。`,
            });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "账号状态更新失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={Boolean(target)}
            title={nextDisabled ? "禁用用户" : "启用用户"}
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText={nextDisabled ? "确认禁用" : "确认启用"}
            danger={nextDisabled}
            busy={busy}
            width={460}
        >
            {target ? (
                <p className="text-[var(--fs-body)] leading-[22px] text-foreground">
                    目标用户：<span className="font-medium">{target.username}</span>（{target.displayName || "未设置昵称"}）
                </p>
            ) : null}
            {nextDisabled ? (
                <Callout tone="warning" title="立即生效提示">
                    禁用后将立即强制该用户所有会话下线，且该用户无法继续登录使用平台。
                </Callout>
            ) : null}
            {nextDisabled ? (
                <AdminField label={<>禁用原因<RequiredMark /></>} htmlFor="admin-disable-reason">
                    <Input.TextArea
                        id="admin-disable-reason"
                        rows={3}
                        maxLength={200}
                        showCount
                        value={reason}
                        onChange={(event) => setReason(event.target.value)}
                        placeholder="必填，将记录在审计日志与用户状态中"
                        aria-label="禁用原因"
                    />
                </AdminField>
            ) : null}
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function ResetPasswordDialog({
    target,
    onClose,
    onSaved,
}: {
    target: AdminAccountItem | null;
    onClose: () => void;
    onSaved: (notice: AdminNoticePayload) => void;
}) {
    const [password, setPassword] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!target) return;
        setPassword("");
        setBusy(false);
        setError("");
    }, [target]);

    async function handleSubmit() {
        if (!target || busy) return;
        setError("");
        if ([...password].length < 6) {
            setError("新密码至少需要 6 位字符。");
            return;
        }
        setBusy(true);
        try {
            await resetAdminUserPassword(target.id, { password }, freshRequestSignal());
            onSaved({ tone: "success", text: `已重置 ${target.username} 的密码。` });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "密码重置失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={Boolean(target)}
            title="重置用户密码"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="确认重置密码"
            busy={busy}
            width={480}
        >
            {target ? (
                <p className="text-[var(--fs-body)] leading-[22px] text-foreground">
                    目标用户：<span className="font-medium">{target.username}</span>
                </p>
            ) : null}
            <Callout tone="warning" title="安全提示">
                重置后该用户将立即被踢下线，必须使用新密码重新登录。
            </Callout>
            <AdminPasswordField value={password} onChange={setPassword} label="新密码" ariaLabel="新密码" />
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function UserCreditsDialog({
    target,
    onClose,
    onSaved,
}: {
    target: AdminAccountItem | null;
    onClose: () => void;
    onSaved: (notice: AdminNoticePayload) => void;
}) {
    return (
        <CreditAdjustDialog
            open={Boolean(target)}
            title="用户积分调账"
            targetLabel={target ? `${target.username}（当前 ${formatCredits(target.credits)} 积分）` : ""}
            onClose={onClose}
            onSubmit={(payload, signal) => {
                if (!target) return Promise.reject(new Error("未选择用户"));
                return adjustAdminUserCredits(target.id, payload, signal);
            }}
            onSuccess={() => {
                if (target) {
                    onSaved({ tone: "success", text: `已提交 ${target.username} 的积分调账。` });
                }
            }}
        />
    );
}

export function KickSessionsDialog({
    target,
    onClose,
    onSaved,
}: {
    target: AdminAccountItem | null;
    onClose: () => void;
    onSaved: (notice: AdminNoticePayload) => void;
}) {
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!target) return;
        setBusy(false);
        setError("");
    }, [target]);

    async function handleSubmit() {
        if (!target || busy) return;
        setError("");
        setBusy(true);
        try {
            const result = await kickAdminUserSessions(target.id, freshRequestSignal());
            onSaved({ tone: "success", text: `已强制下线 ${target.username} 的 ${result.kicked} 个活跃会话。` });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "强制下线失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={Boolean(target)}
            title="强制踢下线"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="确认强制下线"
            danger
            busy={busy}
            width={440}
        >
            {target ? (
                <p className="text-[var(--fs-body)] leading-[22px] text-foreground">
                    确认强制下线 <span className="font-medium">{target.username}</span> 的所有活跃会话？该用户需要重新登录。
                </p>
            ) : null}
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function UserDetailDrawer({ userId, onClose }: { userId: string | null; onClose: () => void }) {
    const [detail, setDetail] = useState<AdminAccountDetail | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!userId) {
            setDetail(null);
            setLoading(false);
            setError("");
            return;
        }
        const controller = new AbortController();
        setDetail(null);
        setLoading(true);
        setError("");
        getAdminUserDetail(userId, controller.signal)
            .then((data) => {
                if (controller.signal.aborted) return;
                setDetail(data);
                setLoading(false);
            })
            .catch((caught: unknown) => {
                if (controller.signal.aborted || isAbortError(caught)) return;
                setError(adminErrorMessage(caught, "用户详情加载失败，请稍后重试。"));
                setLoading(false);
            });
        return () => controller.abort();
    }, [userId]);

    const account = detail?.account;
    return (
        <AppDrawer
            open={Boolean(userId)}
            onClose={onClose}
            size="min(520px, 100vw)"
            title="用户详情"
            aria-label="用户详情"
            destroyOnHidden
        >
            <div className="flex flex-col gap-4">
                {loading ? (
                    <p className="flex items-center gap-2 py-8 text-[var(--fs-caption)] text-muted-foreground">
                        <Loader2 className="size-4 animate-spin" aria-hidden />
                        正在加载用户详情…
                    </p>
                ) : error ? (
                    <Callout tone="error">{error}</Callout>
                ) : detail && account ? (
                    <>
                        <section aria-label="账号信息" className="rounded-xl border border-border bg-surface p-4">
                            <h3 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">账号信息</h3>
                            <dl className="mt-3 grid grid-cols-1 gap-x-4 gap-y-2 text-[var(--fs-caption)] leading-[18px] sm:grid-cols-2">
                                <MetaItem label="用户 ID" value={account.id} mono />
                                <MetaItem label="用户名" value={account.username} />
                                <MetaItem label="昵称" value={account.displayName || "—"} />
                                <MetaItem label="账号类型" value={ADMIN_ACCOUNT_TYPE_LABELS[account.accountType] ?? account.accountType} />
                                <MetaItem
                                    label="所属企业"
                                    value={
                                        account.orgName
                                            ? `${account.orgName}${account.orgRole ? ` · ${ADMIN_ORG_ROLE_LABELS[account.orgRole] ?? account.orgRole}` : ""}`
                                            : "—"
                                    }
                                />
                                <MetaItem label="平台角色" value={ADMIN_ROLE_LABELS[account.role] ?? account.role} />
                                <MetaItem label="状态" value={account.disabled ? `已禁用${account.disabledReason ? `（${account.disabledReason}）` : ""}` : "正常"} />
                                <MetaItem label="积分余额" value={formatCredits(account.credits)} />
                                <MetaItem label="注册来源" value={formatRegisterSource(account.registerSource)} />
                                <MetaItem label="必须改密" value={account.mustChangePassword ? "是" : "否"} />
                                <MetaItem label="创建时间" value={formatDateTime(account.createdAt)} />
                                <MetaItem label="最近登录" value={`${formatDateTime(account.lastLoginAt)}${account.lastLoginIp ? ` · ${account.lastLoginIp}` : ""}`} />
                                {account.disabledAt ? <MetaItem label="禁用时间" value={formatDateTime(account.disabledAt)} /> : null}
                                <MetaItem label="活跃会话数" value={String(detail.activeSessionCount)} />
                            </dl>
                        </section>

                        <section aria-label="所属企业" className="rounded-xl border border-border bg-surface p-4">
                            <h3 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">所属企业</h3>
                            {detail.organizations.length === 0 ? (
                                <p className="mt-2 text-[var(--fs-caption)] text-muted-foreground">未加入任何企业组织。</p>
                            ) : (
                                <ul className="mt-3 flex flex-col gap-2">
                                    {detail.organizations.map((org) => (
                                        <li key={org.orgId} className="rounded-lg border border-border bg-surface-secondary p-3 text-[var(--fs-caption)] leading-[18px]">
                                            <div className="flex flex-wrap items-center justify-between gap-2">
                                                <span className="font-medium text-foreground">{org.orgName}</span>
                                                <span className="tabular-nums text-muted-foreground">
                                                    月度配额 {formatNumber(org.monthlyUsed)} / {formatNumber(org.monthlyQuota)}
                                                </span>
                                            </div>
                                            <p className="mt-1 text-muted-foreground">
                                                {ADMIN_ORG_ROLE_LABELS[org.orgRole] ?? org.orgRole} · {org.status === "active" ? "正常" : "已停用"} · 加入于{" "}
                                                {formatDateTime(org.joinedAt)}
                                            </p>
                                        </li>
                                    ))}
                                </ul>
                            )}
                        </section>

                        <section aria-label="最近积分流水" className="rounded-xl border border-border bg-surface p-4">
                            <div className="flex items-center justify-between gap-2">
                                <h3 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">最近积分流水</h3>
                                <span className="text-[var(--fs-caption)] text-muted-foreground">最近 {detail.recentLedger.length} 条</span>
                            </div>
                            {detail.recentLedger.length === 0 ? (
                                <EmptyState size="compact" title="暂无积分流水" description="该用户还没有积分变动记录。" />
                            ) : (
                                <ul className="mt-3 flex flex-col divide-y divide-border">
                                    {detail.recentLedger.slice(0, 20).map((item) => (
                                        <li key={item.id} className="flex flex-col gap-1 py-2.5 text-[var(--fs-caption)] leading-[18px]">
                                            <div className="flex flex-wrap items-center justify-between gap-2">
                                                <span
                                                    className="font-medium tabular-nums"
                                                    style={{ color: item.delta < 0 ? "var(--status-error)" : "var(--foreground)" }}
                                                >
                                                    {formatSignedCredits(item.delta)}
                                                </span>
                                                <span className="tabular-nums text-muted-foreground">
                                                    变动后余额 {formatCredits(item.balanceAfter)}
                                                </span>
                                            </div>
                                            <p className="text-foreground [overflow-wrap:anywhere]">{item.reason || "—"}</p>
                                            <p className="text-muted-foreground [overflow-wrap:anywhere]">
                                                {formatDateTime(item.createdAt)}
                                                {item.operatorName ? ` · 操作人 ${item.operatorName}` : ""}
                                                {item.operationId ? ` · ${item.operationId}` : ""}
                                            </p>
                                        </li>
                                    ))}
                                </ul>
                            )}
                        </section>
                    </>
                ) : (
                    <AdminNotice notice={null} />
                )}
            </div>
        </AppDrawer>
    );
}

function MetaItem({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
    return (
        <div className="flex min-w-0 flex-col gap-0.5">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className={mono ? "font-mono text-foreground [overflow-wrap:anywhere]" : "text-foreground [overflow-wrap:anywhere]"}>{value}</dd>
        </div>
    );
}
