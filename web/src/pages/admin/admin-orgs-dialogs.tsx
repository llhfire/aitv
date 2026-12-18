import { Button, Input, Select } from "antd";
import { Loader2, Plus } from "lucide-react";
import { useEffect, useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import type {
    AdminOrgMember,
    AdminOrganization,
} from "@/services/api/creative-admin";
import {
    addAdminOrgMember,
    adjustAdminOrgCredits,
    listAdminOrgMembers,
    updateAdminOrg,
    updateAdminOrgMember,
} from "@/services/api/creative-admin";
import { cn } from "@/lib/utils";

import { CreditAdjustDialog } from "./admin-dialogs";
import {
    AdminField,
    AdminModal,
    AdminStatusBadge,
    RequiredMark,
    freshRequestSignal,
    type AdminNoticePayload,
} from "./admin-shared";
import {
    ADMIN_ORG_ROLE_LABELS,
    adminErrorMessage,
    formatCredits,
    formatNumber,
    isAbortError,
} from "./admin-utils";

const ORG_ROLE_OPTIONS = [
    { value: "org_owner", label: "企业主账号" },
    { value: "org_manager", label: "企业管理员" },
    { value: "org_member", label: "企业成员" },
];

export function OrgEditDialog({
    org,
    onClose,
    onSaved,
}: {
    org: AdminOrganization | null;
    onClose: () => void;
    onSaved: (notice: AdminNoticePayload) => void;
}) {
    const [name, setName] = useState("");
    const [contactName, setContactName] = useState("");
    const [status, setStatus] = useState<"active" | "suspended">("active");
    const [seatLimit, setSeatLimit] = useState("");
    const [discountZhe, setDiscountZhe] = useState("");
    const [concurrencyLimit, setConcurrencyLimit] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!org) return;
        setName(org.name);
        setContactName(org.contactName || "");
        setStatus(org.status);
        setSeatLimit(String(org.seatLimit));
        setDiscountZhe(String(org.discountBps / 1000));
        setConcurrencyLimit(String(org.concurrencyLimit));
        setBusy(false);
        setError("");
    }, [org]);

    async function handleSubmit() {
        if (!org || busy) return;
        setError("");
        const trimmedName = name.trim();
        const trimmedContact = contactName.trim();
        if (!trimmedName) {
            setError("请填写企业名称。");
            return;
        }
        if (trimmedContact.length > 80) {
            setError("联系人不能超过 80 个字符。");
            return;
        }
        const seatNumber = Number(seatLimit);
        if (!/^\d+$/.test(seatLimit.trim()) || !Number.isInteger(seatNumber) || seatNumber < 1 || seatNumber > 10000) {
            setError("席位上限需为 1–10000 的整数。");
            return;
        }
        const discountNumber = Number(discountZhe);
        if (!Number.isFinite(discountNumber) || discountNumber < 1 || discountNumber > 10) {
            setError("企业折扣需在 1–10 折之间（例如 8.5 折）。");
            return;
        }
        const discountBps = Math.round(discountNumber * 1000);
        if (discountBps < 1000 || discountBps > 10000) {
            setError("企业折扣需在 1–10 折之间。");
            return;
        }
        const concurrencyNumber = Number(concurrencyLimit);
        if (
            !/^\d+$/.test(concurrencyLimit.trim()) ||
            !Number.isInteger(concurrencyNumber) ||
            concurrencyNumber < 1 ||
            concurrencyNumber > 100
        ) {
            setError("并发上限需为 1–100 的整数。");
            return;
        }
        setBusy(true);
        try {
            await updateAdminOrg(
                org.id,
                {
                    name: trimmedName,
                    contactName: trimmedContact,
                    status,
                    seatLimit: seatNumber,
                    discountBps,
                    concurrencyLimit: concurrencyNumber,
                },
                freshRequestSignal(),
            );
            onSaved({ tone: "success", text: `企业「${trimmedName}」配置已更新。` });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "企业配置更新失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    const becomingSuspended = Boolean(org) && org?.status !== "suspended" && status === "suspended";

    return (
        <AdminModal
            open={Boolean(org)}
            title="编辑企业配置"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="保存企业配置"
            busy={busy}
            width={540}
        >
            {org ? (
                <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    企业 ID：<span className="font-mono text-foreground [overflow-wrap:anywhere]">{org.id}</span>
                </p>
            ) : null}
            {becomingSuspended ? (
                <Callout tone="warning" title="冻结企业提示">
                    冻结后将立即下线该企业全部成员会话，成员无法继续使用企业权益。
                </Callout>
            ) : null}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label={<>企业名称<RequiredMark /></>} htmlFor="admin-org-name">
                    <Input
                        id="admin-org-name"
                        value={name}
                        onChange={(event) => setName(event.target.value)}
                        aria-label="企业名称"
                    />
                </AdminField>
                <AdminField label="联系人" htmlFor="admin-org-contact">
                    <Input
                        id="admin-org-contact"
                        value={contactName}
                        onChange={(event) => setContactName(event.target.value)}
                        aria-label="联系人"
                    />
                </AdminField>
                <AdminField label="企业状态">
                    <SegmentedControl<"active" | "suspended">
                        value={status}
                        onChange={setStatus}
                        ariaLabel="企业状态"
                        options={[
                            { value: "active", label: "正常" },
                            { value: "suspended", label: "已冻结" },
                        ]}
                    />
                </AdminField>
                <AdminField label="席位上限" htmlFor="admin-org-seat">
                    <Input
                        id="admin-org-seat"
                        type="number"
                        min={1}
                        max={10000}
                        step={1}
                        value={seatLimit}
                        onChange={(event) => setSeatLimit(event.target.value)}
                        aria-label="席位上限"
                    />
                </AdminField>
                <AdminField label="企业折扣（折）" htmlFor="admin-org-discount" hint="1–10 折；10 折表示无折扣。">
                    <Input
                        id="admin-org-discount"
                        type="number"
                        min={1}
                        max={10}
                        step={0.1}
                        value={discountZhe}
                        onChange={(event) => setDiscountZhe(event.target.value)}
                        aria-label="企业折扣"
                    />
                </AdminField>
                <AdminField label="并发上限" htmlFor="admin-org-concurrency" hint="1–100。">
                    <Input
                        id="admin-org-concurrency"
                        type="number"
                        min={1}
                        max={100}
                        step={1}
                        value={concurrencyLimit}
                        onChange={(event) => setConcurrencyLimit(event.target.value)}
                        aria-label="并发上限"
                    />
                </AdminField>
            </div>
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function OrgCreditsDialog({
    org,
    onClose,
    onSaved,
}: {
    org: AdminOrganization | null;
    onClose: () => void;
    onSaved: (notice: AdminNoticePayload) => void;
}) {
    return (
        <CreditAdjustDialog
            open={Boolean(org)}
            title="企业共享积分池调账"
            targetLabel={org ? `${org.name}（当前 ${formatCredits(org.credits)} 积分）` : ""}
            onClose={onClose}
            onSubmit={(payload, signal) => {
                if (!org) return Promise.reject(new Error("未选择企业"));
                return adjustAdminOrgCredits(org.id, payload, signal);
            }}
            onSuccess={() => {
                if (org) onSaved({ tone: "success", text: `已提交企业「${org.name}」的积分调账。` });
            }}
        />
    );
}

function OrgMemberEditDialog({
    orgId,
    member,
    onClose,
    onSaved,
}: {
    orgId: string;
    member: AdminOrgMember | null;
    onClose: () => void;
    onSaved: (notice: AdminNoticePayload) => void;
}) {
    const [role, setRole] = useState("org_member");
    const [quota, setQuota] = useState("0");
    const [status, setStatus] = useState<"active" | "disabled">("active");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!member) return;
        setRole(member.orgRole);
        setQuota(String(member.monthlyQuota));
        setStatus(member.status);
        setBusy(false);
        setError("");
    }, [member]);

    async function handleSubmit() {
        if (!member || busy) return;
        setError("");
        const quotaNumber = Number(quota);
        if (!/^\d+$/.test(quota.trim()) || !Number.isInteger(quotaNumber) || quotaNumber < 0) {
            setError("月度配额需为不小于 0 的整数。");
            return;
        }
        setBusy(true);
        try {
            await updateAdminOrgMember(
                orgId,
                member.userId,
                { orgRole: role, monthlyQuota: quotaNumber, status },
                freshRequestSignal(),
            );
            onSaved({ tone: "success", text: `成员 ${member.username || member.userId} 的角色/配额已更新。` });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "成员信息更新失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={Boolean(member)}
            title="调整企业成员"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="保存成员配置"
            busy={busy}
            width={460}
        >
            {member ? (
                <p className="text-[var(--fs-body)] leading-[22px] text-foreground">
                    成员：<span className="font-medium">{member.username || member.userId}</span>
                </p>
            ) : null}
            <AdminField label="成员角色">
                <Select
                    value={role}
                    aria-label="成员角色"
                    options={ORG_ROLE_OPTIONS}
                    onChange={(value) => setRole(String(value))}
                />
            </AdminField>
            <AdminField label="月度配额" htmlFor="admin-member-quota" hint="0 表示不限制或未设置。">
                <Input
                    id="admin-member-quota"
                    type="number"
                    min={0}
                    step={1}
                    value={quota}
                    onChange={(event) => setQuota(event.target.value)}
                    aria-label="月度配额"
                />
            </AdminField>
            <AdminField label="成员状态">
                <SegmentedControl<"active" | "disabled">
                    value={status}
                    onChange={setStatus}
                    ariaLabel="成员状态"
                    options={[
                        { value: "active", label: "正常" },
                        { value: "disabled", label: "已停用" },
                    ]}
                />
            </AdminField>
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function OrgMembersDrawer({
    org,
    onClose,
    onOrgChanged,
    onNotice,
}: {
    org: AdminOrganization | null;
    onClose: () => void;
    onOrgChanged: () => void;
    onNotice: (notice: AdminNoticePayload) => void;
}) {
    const [members, setMembers] = useState<AdminOrgMember[]>([]);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");
    const [refreshToken, setRefreshToken] = useState(0);
    const [addUserId, setAddUserId] = useState("");
    const [addRole, setAddRole] = useState("org_member");
    const [addQuota, setAddQuota] = useState("");
    const [adding, setAdding] = useState(false);
    const [addError, setAddError] = useState("");
    const [editMember, setEditMember] = useState<AdminOrgMember | null>(null);

    useEffect(() => {
        if (!org) {
            setMembers([]);
            setLoading(false);
            setError("");
            setAddUserId("");
            setAddRole("org_member");
            setAddQuota("");
            setAddError("");
            return;
        }
        const controller = new AbortController();
        setLoading(true);
        setError("");
        listAdminOrgMembers(org.id, controller.signal)
            .then((result) => {
                if (controller.signal.aborted) return;
                setMembers(Array.isArray(result.members) ? result.members : []);
                setLoading(false);
            })
            .catch((caught: unknown) => {
                if (controller.signal.aborted || isAbortError(caught)) return;
                setError(adminErrorMessage(caught, "企业成员加载失败，请稍后重试。"));
                setLoading(false);
            });
        return () => controller.abort();
    }, [org, refreshToken]);

    async function handleAddMember() {
        if (!org || adding) return;
        setAddError("");
        const userId = addUserId.trim();
        if (!userId) {
            setAddError("请填写用户 ID。");
            return;
        }
        const quotaText = addQuota.trim();
        const quotaValue = quotaText === "" ? undefined : Number(quotaText);
        if (quotaText !== "" && (!/^\d+$/.test(quotaText) || !Number.isInteger(quotaValue) || (quotaValue ?? 0) < 0)) {
            setAddError("月度配额需为不小于 0 的整数。");
            return;
        }
        setAdding(true);
        try {
            await addAdminOrgMember(
                org.id,
                { userId, orgRole: addRole, ...(quotaValue !== undefined ? { monthlyQuota: quotaValue } : {}) },
                freshRequestSignal(),
            );
            setAddUserId("");
            setAddQuota("");
            setAddRole("org_member");
            onNotice({ tone: "success", text: `已将用户 ${userId} 加入企业「${org.name}」。` });
            onOrgChanged();
            setRefreshToken((value) => value + 1);
        } catch (caught) {
            setAddError(adminErrorMessage(caught, "新增成员失败，请核对用户 ID 与企业席位。"));
        } finally {
            setAdding(false);
        }
    }

    return (
        <>
            <AppDrawer
                open={Boolean(org)}
                onClose={onClose}
                size="min(620px, 100vw)"
                title={org ? `成员管理 · ${org.name}` : "成员管理"}
                aria-label="企业成员管理"
                destroyOnHidden
            >
                {org ? (
                    <div className="flex flex-col gap-4">
                        <section aria-label="新增企业成员" className="rounded-xl border border-border bg-surface p-4">
                            <h3 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">新增成员</h3>
                            <p className="mt-1 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                                当前成员 {org.memberCount} / 席位上限 {org.seatLimit}；需提供已存在的用户 ID。
                            </p>
                            <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-3">
                                <AdminField label="用户 ID" htmlFor="admin-add-member-id">
                                    <Input
                                        id="admin-add-member-id"
                                        value={addUserId}
                                        onChange={(event) => setAddUserId(event.target.value)}
                                        aria-label="用户 ID"
                                        placeholder="账号 ID"
                                    />
                                </AdminField>
                                <AdminField label="成员角色">
                                    <Select
                                        value={addRole}
                                        aria-label="新增成员角色"
                                        options={ORG_ROLE_OPTIONS}
                                        onChange={(value) => setAddRole(String(value))}
                                    />
                                </AdminField>
                                <AdminField label="月度配额" htmlFor="admin-add-member-quota" hint="可留空。">
                                    <Input
                                        id="admin-add-member-quota"
                                        type="number"
                                        min={0}
                                        step={1}
                                        value={addQuota}
                                        onChange={(event) => setAddQuota(event.target.value)}
                                        aria-label="新增成员月度配额"
                                    />
                                </AdminField>
                            </div>
                            {addError ? (
                                <div className="mt-3">
                                    <Callout tone="error">{addError}</Callout>
                                </div>
                            ) : null}
                            <div className="mt-3">
                                <Button
                                    type="primary"
                                    icon={<Plus className="size-4" />}
                                    loading={adding}
                                    disabled={adding}
                                    onClick={() => void handleAddMember()}
                                >
                                    添加成员
                                </Button>
                            </div>
                        </section>

                        <section aria-label="企业成员列表" className="rounded-xl border border-border bg-surface p-4">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <h3 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">成员列表</h3>
                                <Button
                                    size="small"
                                    icon={<Loader2 className={cn("size-3.5", loading && "animate-spin")} />}
                                    disabled={loading}
                                    onClick={() => setRefreshToken((value) => value + 1)}
                                >
                                    刷新成员
                                </Button>
                            </div>
                            {loading && members.length === 0 ? (
                                <p className="py-8 text-center text-[var(--fs-caption)] text-muted-foreground">正在加载成员…</p>
                            ) : error ? (
                                <div className="mt-3">
                                    <Callout tone="error">{error}</Callout>
                                </div>
                            ) : members.length === 0 ? (
                                <EmptyState
                                    size="compact"
                                    title="暂无企业成员"
                                    description="可通过上方表单将已有用户加入该企业。"
                                />
                            ) : (
                                <ul className="mt-3 flex flex-col divide-y divide-border rounded-lg border border-border">
                                    {members.map((member) => (
                                        <li
                                            key={member.userId}
                                            className="flex flex-col gap-2 p-3 sm:flex-row sm:items-center sm:justify-between"
                                        >
                                            <div className="min-w-0">
                                                <p className="text-[var(--fs-body)] font-medium leading-[22px] text-foreground">
                                                    {member.displayName || member.username || member.userId}
                                                    <span className="ml-2 font-normal text-muted-foreground">
                                                        @{member.username || "—"}
                                                    </span>
                                                </p>
                                                <p className="mt-0.5 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                                                    用户 ID：<span className="font-mono [overflow-wrap:anywhere]">{member.userId}</span>
                                                </p>
                                            </div>
                                            <div className="flex flex-wrap items-center gap-2">
                                                <AdminStatusBadge tone={member.orgRole === "org_owner" ? "info" : "neutral"}>
                                                    {ADMIN_ORG_ROLE_LABELS[member.orgRole] ?? member.orgRole}
                                                </AdminStatusBadge>
                                                <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                                    配额 {formatNumber(member.monthlyUsed)} / {formatNumber(member.monthlyQuota)}
                                                </span>
                                                <AdminStatusBadge tone={member.status === "active" ? "success" : "error"}>
                                                    {member.status === "active" ? "正常" : "已停用"}
                                                </AdminStatusBadge>
                                                <Button size="small" onClick={() => setEditMember(member)}>
                                                    调整
                                                </Button>
                                            </div>
                                        </li>
                                    ))}
                                </ul>
                            )}
                        </section>
                    </div>
                ) : null}
            </AppDrawer>
            {org ? (
                <OrgMemberEditDialog
                    orgId={org.id}
                    member={editMember}
                    onClose={() => setEditMember(null)}
                    onSaved={(notice) => {
                        onNotice(notice);
                        onOrgChanged();
                        setRefreshToken((value) => value + 1);
                    }}
                />
            ) : null}
        </>
    );
}

