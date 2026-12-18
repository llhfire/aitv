import { Button, Input, Select } from "antd";
import { Check, Copy, Plus, RotateCw, Search } from "lucide-react";
import { useEffect, useState } from "react";

import { Switch } from "@/components/ui/base/switch";
import { Callout } from "@/components/ui/product/callout";
import type {
    AdminInviteCode,
    AdminOrganization,
} from "@/services/api/creative-admin";
import {
    listAdminInvites,
    listAdminOrgs,
    setAdminInviteDisabled,
} from "@/services/api/creative-admin";

import {
    AdminForbidden,
    AdminPagination,
    AdminSection,
    AdminStatusBadge,
    AdminTable,
    copyTextToClipboard,
    freshRequestSignal,
    useAdminQuery,
    type AdminColumn,
    type AdminNoticePayload,
} from "./admin-shared";
import { InviteCreateDialog } from "./admin-invites-dialog";
import {
    OrgCreditsDialog,
    OrgEditDialog,
    OrgMembersDrawer,
} from "./admin-orgs-dialogs";
import {
    adminErrorMessage,
    formatCredits,
    formatDateTime,
    formatDiscountBps,
    formatInviteKind,
    inviteCodeStatus,
} from "./admin-utils";

export function AdminOrgsTable({
    orgs,
    loading = false,
    error = "",
    onEdit,
    onCredits,
    onMembers,
}: {
    orgs: AdminOrganization[];
    loading?: boolean;
    error?: string;
    onEdit?: (org: AdminOrganization) => void;
    onCredits?: (org: AdminOrganization) => void;
    onMembers?: (org: AdminOrganization) => void;
}) {
    const columns: Array<AdminColumn<AdminOrganization>> = [
        {
            key: "name",
            header: "企业名称",
            cell: (org) => (
                <div className="min-w-[160px]">
                    <p className="font-medium leading-[22px] text-foreground">{org.name}</p>
                    <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                        联系人：{org.contactName || "—"}
                    </p>
                </div>
            ),
        },
        {
            key: "status",
            header: "状态",
            cell: (org) => (
                <AdminStatusBadge tone={org.status === "active" ? "success" : "error"}>
                    {org.status === "active" ? "正常" : "已冻结"}
                </AdminStatusBadge>
            ),
        },
        {
            key: "seats",
            header: "成员 / 席位",
            align: "right",
            cell: (org) => (
                <span className="whitespace-nowrap tabular-nums">
                    {org.memberCount} / {org.seatLimit}
                </span>
            ),
        },
        {
            key: "credits",
            header: "共享积分池",
            align: "right",
            cell: (org) => <span className="font-medium tabular-nums">{formatCredits(org.credits)}</span>,
        },
        {
            key: "discount",
            header: "企业折扣",
            cell: (org) => <span className="whitespace-nowrap">{formatDiscountBps(org.discountBps)}</span>,
        },
        {
            key: "concurrency",
            header: "并发上限",
            align: "right",
            cell: (org) => <span className="tabular-nums">{org.concurrencyLimit}</span>,
        },
        {
            key: "owner",
            header: "主账号",
            cell: (org) => <span className="text-muted-foreground">{org.ownerUsername || "—"}</span>,
        },
        {
            key: "createdAt",
            header: "创建时间",
            cell: (org) => <span className="whitespace-nowrap tabular-nums text-muted-foreground">{formatDateTime(org.createdAt)}</span>,
        },
        {
            key: "actions",
            header: "操作",
            align: "right",
            cell: (org) => (
                <div className="flex flex-wrap justify-end gap-1.5">
                    <Button size="small" onClick={() => onEdit?.(org)}>
                        编辑配置
                    </Button>
                    <Button size="small" onClick={() => onCredits?.(org)}>
                        积分
                    </Button>
                    <Button size="small" onClick={() => onMembers?.(org)}>
                        成员管理
                    </Button>
                </div>
            ),
        },
    ];
    return (
        <AdminTable
            caption="企业组织列表"
            columns={columns}
            rows={orgs}
            rowKey={(org) => org.id}
            loading={loading}
            error={error}
            emptyTitle="暂无企业组织"
            emptyDescription="可在新建用户时勾选新建企业主账号，或调整筛选条件。"
        />
    );
}

export function OrgsListTab({ onNotice }: { onNotice: (notice: AdminNoticePayload) => void }) {
    const [queryDraft, setQueryDraft] = useState("");
    const [query, setQuery] = useState("");
    const [status, setStatus] = useState<"" | "active" | "suspended">("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [editOrg, setEditOrg] = useState<AdminOrganization | null>(null);
    const [creditsOrg, setCreditsOrg] = useState<AdminOrganization | null>(null);
    const [membersOrg, setMembersOrg] = useState<AdminOrganization | null>(null);

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setQuery(queryDraft.trim());
            setPage(1);
        }, 300);
        return () => window.clearTimeout(timer);
    }, [queryDraft]);

    const result = useAdminQuery(
        (signal) =>
            listAdminOrgs(
                {
                    query: query || undefined,
                    status: status || undefined,
                    page,
                    pageSize,
                },
                signal,
            ),
        [query, status, page, pageSize],
        "企业列表加载失败，请稍后重试。",
    );

    if (result.forbidden) {
        return <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看企业列表。" />;
    }

    const orgs = result.data?.orgs ?? [];
    const total = result.data?.total ?? 0;

    function handleSaved(notice: AdminNoticePayload) {
        onNotice(notice);
        result.reload();
    }

    return (
        <AdminSection title="公司企业列表" description={`共 ${total} 家企业，支持按名称/联系人/ID 搜索。`}>
            <div className="flex flex-wrap items-center gap-2">
                <Input
                    value={queryDraft}
                    onChange={(event) => setQueryDraft(event.target.value)}
                    allowClear
                    prefix={<Search className="size-4 text-muted-foreground" aria-hidden />}
                    placeholder="搜索企业名称 / 联系人 / ID"
                    aria-label="搜索企业"
                    className="w-full sm:w-[280px]"
                />
                <Select
                    value={status || "all"}
                    aria-label="企业状态筛选"
                    className="w-[140px]"
                    options={[
                        { value: "all", label: "全部状态" },
                        { value: "active", label: "正常" },
                        { value: "suspended", label: "已冻结" },
                    ]}
                    onChange={(value) => {
                        setStatus(value === "all" ? "" : (value as "active" | "suspended"));
                        setPage(1);
                    }}
                />
                <Button
                    icon={<RotateCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                    disabled={result.loading}
                    onClick={result.reload}
                >
                    刷新
                </Button>
            </div>
            {result.error && orgs.length > 0 ? (
                <div className="mt-3">
                    <Callout tone="error">{result.error}</Callout>
                </div>
            ) : null}
            <div className="mt-3">
                <AdminOrgsTable
                    orgs={orgs}
                    loading={result.initialLoading}
                    error={orgs.length === 0 ? result.error : ""}
                    onEdit={setEditOrg}
                    onCredits={setCreditsOrg}
                    onMembers={setMembersOrg}
                />
            </div>
            <AdminPagination
                page={page}
                pageSize={pageSize}
                total={total}
                label="企业列表分页"
                onChange={(nextPage, nextPageSize) => {
                    setPage(nextPageSize === pageSize ? nextPage : 1);
                    setPageSize(nextPageSize);
                }}
            />
            <OrgEditDialog org={editOrg} onClose={() => setEditOrg(null)} onSaved={handleSaved} />
            <OrgCreditsDialog org={creditsOrg} onClose={() => setCreditsOrg(null)} onSaved={handleSaved} />
            <OrgMembersDrawer
                org={membersOrg}
                onClose={() => setMembersOrg(null)}
                onOrgChanged={result.reload}
                onNotice={onNotice}
            />
        </AdminSection>
    );
}

export function AdminInvitesTable({
    invites,
    loading = false,
    error = "",
    busyCode,
    copiedCode,
    onToggle,
    onCopy,
}: {
    invites: AdminInviteCode[];
    loading?: boolean;
    error?: string;
    busyCode?: string | null;
    copiedCode?: string | null;
    onToggle?: (invite: AdminInviteCode, checked: boolean) => void;
    onCopy?: (invite: AdminInviteCode) => void;
}) {
    const columns: Array<AdminColumn<AdminInviteCode>> = [
        {
            key: "code",
            header: "邀请码",
            cell: (invite) => (
                <div className="flex items-center gap-1.5">
                    <span className="font-mono text-[var(--fs-caption)] font-medium text-foreground">{invite.code}</span>
                    <Button
                        size="small"
                        type="text"
                        aria-label={`复制邀请码 ${invite.code}`}
                        icon={copiedCode === invite.code ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                        onClick={() => onCopy?.(invite)}
                    />
                </div>
            ),
        },
        {
            key: "kind",
            header: "类型",
            cell: (invite) => (
                <span>
                    {formatInviteKind(invite.kind)}
                    {invite.orgName ? ` · ${invite.orgName}` : ""}
                </span>
            ),
        },
        {
            key: "usage",
            header: "已用 / 上限",
            align: "right",
            cell: (invite) => (
                <span className="tabular-nums">
                    {invite.usedCount} / {invite.maxUses}
                </span>
            ),
        },
        {
            key: "bonus",
            header: "赠送积分",
            align: "right",
            cell: (invite) => <span className="tabular-nums">{formatCredits(invite.bonusCredits)}</span>,
        },
        {
            key: "note",
            header: "备注",
            cell: (invite) => <span className="text-muted-foreground [overflow-wrap:anywhere]">{invite.note || "—"}</span>,
        },
        {
            key: "expiresAt",
            header: "到期时间",
            cell: (invite) => (
                <span className="whitespace-nowrap tabular-nums text-muted-foreground">
                    {invite.expiresAt ? formatDateTime(invite.expiresAt) : "永久有效"}
                </span>
            ),
        },
        {
            key: "status",
            header: "状态",
            cell: (invite) => {
                const statusInfo = inviteCodeStatus(invite);
                return <AdminStatusBadge tone={statusInfo.tone}>{statusInfo.label}</AdminStatusBadge>;
            },
        },
        {
            key: "switch",
            header: "启用 / 停用",
            align: "right",
            cell: (invite) => (
                <Switch
                    checked={!invite.disabled}
                    loading={busyCode === invite.code}
                    disabled={Boolean(busyCode && busyCode !== invite.code)}
                    aria-label={`${invite.disabled ? "启用" : "停用"}邀请码 ${invite.code}`}
                    onChange={(checked) => onToggle?.(invite, checked)}
                />
            ),
        },
    ];
    return (
        <AdminTable
            caption="邀请码列表"
            columns={columns}
            rows={invites}
            rowKey={(invite) => invite.code}
            loading={loading}
            error={error}
            emptyTitle="暂无邀请码"
            emptyDescription="点击「批量生成邀请码」创建可分发注册凭证。"
        />
    );
}

export function InvitesListTab({ onNotice }: { onNotice: (notice: AdminNoticePayload) => void }) {
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [createOpen, setCreateOpen] = useState(false);
    const [busyCode, setBusyCode] = useState<string | null>(null);
    const [copiedCode, setCopiedCode] = useState<string | null>(null);

    const result = useAdminQuery(
        (signal) => listAdminInvites({ page, pageSize }, signal),
        [page, pageSize],
        "邀请码列表加载失败，请稍后重试。",
    );

    if (result.forbidden) {
        return <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看邀请码。" />;
    }

    const invites = result.data?.invites ?? [];
    const total = result.data?.total ?? 0;

    async function handleToggle(invite: AdminInviteCode, checked: boolean) {
        if (busyCode) return;
        setBusyCode(invite.code);
        try {
            await setAdminInviteDisabled(invite.code, { disabled: !checked }, freshRequestSignal());
            onNotice({ tone: "success", text: `邀请码 ${invite.code} 已${checked ? "启用" : "停用"}。` });
            result.reload();
        } catch (caught) {
            onNotice({ tone: "error", text: adminErrorMessage(caught, "邀请码状态更新失败，请稍后重试。") });
        } finally {
            setBusyCode(null);
        }
    }

    async function handleCopy(invite: AdminInviteCode) {
        const ok = await copyTextToClipboard(invite.code);
        if (ok) {
            setCopiedCode(invite.code);
            onNotice({ tone: "success", text: `已复制邀请码 ${invite.code}。` });
        } else {
            onNotice({ tone: "error", text: "复制失败，请手动选择邀请码复制。" });
        }
    }

    return (
        <AdminSection
            title="邀请码管理"
            description={`共 ${total} 个邀请码；可批量生成通用、个人、企业入驻与指定企业成员邀请码。`}
            actions={
                <Button type="primary" icon={<Plus className="size-4" />} onClick={() => setCreateOpen(true)}>
                    批量生成邀请码
                </Button>
            }
        >
            {result.error && invites.length > 0 ? (
                <div className="mb-3">
                    <Callout tone="error">{result.error}</Callout>
                </div>
            ) : null}
            <AdminInvitesTable
                invites={invites}
                loading={result.initialLoading}
                error={invites.length === 0 ? result.error : ""}
                busyCode={busyCode}
                copiedCode={copiedCode}
                onToggle={(invite, checked) => void handleToggle(invite, checked)}
                onCopy={(invite) => void handleCopy(invite)}
            />
            <AdminPagination
                page={page}
                pageSize={pageSize}
                total={total}
                label="邀请码列表分页"
                onChange={(nextPage, nextPageSize) => {
                    setPage(nextPageSize === pageSize ? nextPage : 1);
                    setPageSize(nextPageSize);
                }}
            />
            <InviteCreateDialog
                open={createOpen}
                onClose={() => setCreateOpen(false)}
                onCreated={(created) => {
                    onNotice({ tone: "success", text: `已生成 ${created.length} 个邀请码。` });
                    result.reload();
                }}
            />
        </AdminSection>
    );
}
