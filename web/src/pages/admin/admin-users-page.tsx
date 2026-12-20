import { Button, Dropdown, Input, Select, type MenuProps } from "antd";
import { MoreHorizontal, Plus, RotateCw, Search } from "lucide-react";
import { useEffect, useState } from "react";

import { Callout } from "@/components/ui/product/callout";
import type { AdminAccountItem, AdminAccountType } from "@/services/api/creative-admin";
import { listAdminUsers } from "@/services/api/creative-admin";

import {
    AdminForbidden,
    AdminNotice,
    AdminPage,
    AdminPagination,
    AdminSection,
    AdminStatusBadge,
    AdminTable,
    useAdminQuery,
    type AdminColumn,
    type AdminNoticePayload,
} from "./admin-shared";
import {
    ADMIN_ACCOUNT_TYPE_LABELS,
    ADMIN_ORG_ROLE_LABELS,
    ADMIN_ROLE_LABELS,
    formatCredits,
    formatDateTime,
    formatRegisterSource,
} from "./admin-utils";
import {
    CreateUserDialog,
    KickSessionsDialog,
    ResetPasswordDialog,
    UserCreditsDialog,
    UserDetailDrawer,
    UserStatusDialog,
} from "./admin-users-dialogs";
import { UserRoleDialog } from "./admin-user-role-dialog";

type UserAction = "detail" | "role" | "credits" | "reset" | "kick" | "toggle";

export function AdminUsersTable({
    users,
    loading = false,
    error = "",
    emptyTitle = "暂无用户",
    emptyDescription = "没有符合条件的账号，请调整筛选条件。",
    onAction,
}: {
    users: AdminAccountItem[];
    loading?: boolean;
    error?: string;
    emptyTitle?: string;
    emptyDescription?: string;
    onAction?: (action: UserAction, user: AdminAccountItem) => void;
}) {
    const columns: Array<AdminColumn<AdminAccountItem>> = [
        {
            key: "account",
            header: "用户名 / 昵称",
            cell: (user) => (
                <div className="min-w-[140px]">
                    <p className="font-medium leading-[22px] text-foreground">{user.username}</p>
                    <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {user.displayName || "未设置昵称"}
                    </p>
                </div>
            ),
        },
        {
            key: "type",
            header: "账号类型",
            cell: (user) => (
                <div className="flex min-w-[140px] flex-col gap-1">
                    <AdminStatusBadge tone={user.accountType === "enterprise" ? "info" : "neutral"}>
                        {ADMIN_ACCOUNT_TYPE_LABELS[user.accountType] ?? user.accountType}
                    </AdminStatusBadge>
                    {user.orgName ? (
                        <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                            {user.orgName}
                            {user.orgRole ? ` · ${ADMIN_ORG_ROLE_LABELS[user.orgRole] ?? user.orgRole}` : ""}
                        </span>
                    ) : null}
                </div>
            ),
        },
        {
            key: "role",
            header: "平台角色",
            cell: (user) => (
                <AdminStatusBadge tone={user.role === "admin" ? "info" : user.role === "promoter" ? "success" : "neutral"}>
                    {ADMIN_ROLE_LABELS[user.role] ?? user.role}
                </AdminStatusBadge>
            ),
        },
        {
            key: "status",
            header: "状态",
            cell: (user) => (
                <div className="flex min-w-[120px] flex-col gap-1">
                    <AdminStatusBadge tone={user.disabled ? "error" : "success"}>
                        {user.disabled ? "已禁用" : "正常"}
                    </AdminStatusBadge>
                    {user.disabled && user.disabledReason ? (
                        <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                            禁用原因：{user.disabledReason}
                        </span>
                    ) : null}
                </div>
            ),
        },
        {
            key: "credits",
            header: "积分余额",
            align: "right",
            cell: (user) => <span className="font-medium tabular-nums">{formatCredits(user.credits)}</span>,
        },
        {
            key: "source",
            header: "注册来源",
            cell: (user) => <span className="text-muted-foreground">{formatRegisterSource(user.registerSource)}</span>,
        },
        {
            key: "lastLogin",
            header: "最近登录",
            cell: (user) => (
                <span className="whitespace-nowrap tabular-nums text-muted-foreground">{formatDateTime(user.lastLoginAt)}</span>
            ),
        },
        {
            key: "actions",
            header: "操作",
            align: "right",
            cell: (user) => {
                const items: MenuProps["items"] = [
                    { key: "detail", label: "查看详情" },
                    ...(user.role !== "admin" ? [{ key: "role", label: "调整平台角色" }] : []),
                    { key: "credits", label: "积分调账" },
                    { key: "reset", label: "重置密码" },
                    { key: "kick", label: "强制踢下线" },
                    { type: "divider" },
                    { key: "toggle", label: user.disabled ? "启用账号" : "禁用账号", danger: !user.disabled },
                ];
                return (
                    <Dropdown
                        trigger={["click"]}
                        menu={{ items, onClick: ({ key }) => onAction?.(key as UserAction, user) }}
                    >
                        <Button size="small" icon={<MoreHorizontal className="size-4" />} aria-label={`操作 ${user.username}`}>
                            操作
                        </Button>
                    </Dropdown>
                );
            },
        },
    ];

    return (
        <AdminTable
            caption="用户管理列表"
            columns={columns}
            rows={users}
            rowKey={(user) => user.id}
            loading={loading}
            error={error}
            emptyTitle={emptyTitle}
            emptyDescription={emptyDescription}
        />
    );
}

export default function AdminUsersPage() {
    const [queryDraft, setQueryDraft] = useState("");
    const [query, setQuery] = useState("");
    const [accountType, setAccountType] = useState<"" | AdminAccountType>("");
    const [status, setStatus] = useState<"" | "active" | "disabled">("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [notice, setNotice] = useState<AdminNoticePayload | null>(null);

    const [createOpen, setCreateOpen] = useState(false);
    const [statusTarget, setStatusTarget] = useState<AdminAccountItem | null>(null);
    const [resetTarget, setResetTarget] = useState<AdminAccountItem | null>(null);
    const [creditsTarget, setCreditsTarget] = useState<AdminAccountItem | null>(null);
    const [kickTarget, setKickTarget] = useState<AdminAccountItem | null>(null);
    const [detailUserId, setDetailUserId] = useState<string | null>(null);
    const [roleTarget, setRoleTarget] = useState<AdminAccountItem | null>(null);

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setQuery(queryDraft.trim());
            setPage(1);
        }, 300);
        return () => window.clearTimeout(timer);
    }, [queryDraft]);

    const result = useAdminQuery(
        (signal) =>
            listAdminUsers(
                {
                    query: query || undefined,
                    accountType: accountType || undefined,
                    status: status || undefined,
                    page,
                    pageSize,
                },
                signal,
            ),
        [query, accountType, status, page, pageSize],
        "用户列表加载失败，请稍后重试。",
    );

    const users = result.data?.users ?? [];
    const total = result.data?.total ?? 0;

    function handleSaved(nextNotice: AdminNoticePayload) {
        setNotice(nextNotice);
        result.reload();
    }

    function handleAction(action: UserAction, user: AdminAccountItem) {
        if (action === "detail") setDetailUserId(user.id);
        else if (action === "role") setRoleTarget(user);
        else if (action === "credits") setCreditsTarget(user);
        else if (action === "reset") setResetTarget(user);
        else if (action === "kick") setKickTarget(user);
        else if (action === "toggle") setStatusTarget(user);
    }

    if (result.forbidden) {
        return (
            <AdminPage title="用户管理" description="管理个人账号、企业账号、平台角色、积分与登录状态。">
                <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看用户数据。" />
            </AdminPage>
        );
    }

    return (
        <AdminPage
            title="用户管理"
            description="管理个人账号、企业账号、平台角色、积分与登录状态。"
            actions={
                <Button type="primary" icon={<Plus className="size-4" />} onClick={() => setCreateOpen(true)}>
                    新建用户
                </Button>
            }
        >
            <AdminNotice notice={notice} onClose={() => setNotice(null)} />

            <AdminSection title="用户列表" description={`共 ${total} 个账号，支持按账号类型与状态筛选。`}>
                <div className="flex flex-wrap items-center gap-2">
                    <Input
                        value={queryDraft}
                        onChange={(event) => setQueryDraft(event.target.value)}
                        allowClear
                        prefix={<Search className="size-4 text-muted-foreground" aria-hidden />}
                        placeholder="搜索用户名 / 昵称 / ID"
                        aria-label="搜索用户"
                        className="w-full sm:w-[260px]"
                    />
                    <Select
                        value={accountType || "all"}
                        aria-label="账号类型筛选"
                        className="w-[150px]"
                        options={[
                            { value: "all", label: "全部账号类型" },
                            { value: "personal", label: "个人账号" },
                            { value: "enterprise", label: "公司企业账号" },
                        ]}
                        onChange={(value) => {
                            setAccountType(value === "all" ? "" : (value as AdminAccountType));
                            setPage(1);
                        }}
                    />
                    <Select
                        value={status || "all"}
                        aria-label="账号状态筛选"
                        className="w-[140px]"
                        options={[
                            { value: "all", label: "全部状态" },
                            { value: "active", label: "正常" },
                            { value: "disabled", label: "已禁用" },
                        ]}
                        onChange={(value) => {
                            setStatus(value === "all" ? "" : (value as "active" | "disabled"));
                            setPage(1);
                        }}
                    />
                    <Button
                        icon={<RotateCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                        onClick={result.reload}
                        disabled={result.loading}
                    >
                        刷新
                    </Button>
                </div>

                {result.error && !result.forbidden ? (
                    <div className="mt-3">
                        <CalloutError text={result.error} onRetry={result.reload} />
                    </div>
                ) : null}

                <div className="mt-3">
                    <AdminUsersTable
                        users={users}
                        loading={result.initialLoading}
                        error={result.error && users.length === 0 ? result.error : ""}
                        onAction={handleAction}
                    />
                </div>
                <AdminPagination
                    page={page}
                    pageSize={pageSize}
                    total={total}
                    label="用户列表分页"
                    onChange={(nextPage, nextPageSize) => {
                        setPage(nextPageSize === pageSize ? nextPage : 1);
                        setPageSize(nextPageSize);
                    }}
                />
            </AdminSection>

            <CreateUserDialog
                open={createOpen}
                onClose={() => setCreateOpen(false)}
                onCreated={(nextNotice) => {
                    setNotice(nextNotice);
                    result.reload();
                }}
            />
            <UserStatusDialog target={statusTarget} onClose={() => setStatusTarget(null)} onSaved={handleSaved} />
            <ResetPasswordDialog target={resetTarget} onClose={() => setResetTarget(null)} onSaved={handleSaved} />
            <UserCreditsDialog target={creditsTarget} onClose={() => setCreditsTarget(null)} onSaved={handleSaved} />
            <KickSessionsDialog target={kickTarget} onClose={() => setKickTarget(null)} onSaved={handleSaved} />
            <UserRoleDialog target={roleTarget} onClose={() => setRoleTarget(null)} onSaved={handleSaved} />
            <UserDetailDrawer userId={detailUserId} onClose={() => setDetailUserId(null)} />
        </AdminPage>
    );
}

function CalloutError({ text, onRetry }: { text: string; onRetry: () => void }) {
    return (
        <Callout tone="error" action={<Button size="small" onClick={onRetry}>重试</Button>}>
            {text}
        </Callout>
    );
}
