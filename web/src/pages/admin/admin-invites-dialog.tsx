import { Button, Input, Select } from "antd";
import { Copy } from "lucide-react";
import { useEffect, useState } from "react";

import { Callout } from "@/components/ui/product/callout";
import type {
    AdminInviteCode,
    AdminInviteCreatePayload,
    AdminOrganization,
} from "@/services/api/creative-admin";
import { createAdminInvites, listAdminOrgs } from "@/services/api/creative-admin";

import {
    AdminField,
    AdminModal,
    RequiredMark,
    copyTextToClipboard,
    freshRequestSignal,
} from "./admin-shared";
import {
    ADMIN_INVITE_KIND_LABELS,
    adminErrorMessage,
    isAbortError,
} from "./admin-utils";

export function InviteCreateDialog({
    open,
    onClose,
    onCreated,
}: {
    open: boolean;
    onClose: () => void;
    onCreated: (invites: AdminInviteCode[]) => void;
}) {
    const [kind, setKind] = useState<AdminInviteCode["kind"]>("any");
    const [orgId, setOrgId] = useState("");
    const [orgs, setOrgs] = useState<AdminOrganization[]>([]);
    const [orgsLoading, setOrgsLoading] = useState(false);
    const [orgsError, setOrgsError] = useState("");
    const [count, setCount] = useState("1");
    const [maxUses, setMaxUses] = useState("1");
    const [bonusCredits, setBonusCredits] = useState("0");
    const [expiresInDays, setExpiresInDays] = useState("7");
    const [note, setNote] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [generated, setGenerated] = useState<AdminInviteCode[]>([]);
    const [copied, setCopied] = useState(false);

    useEffect(() => {
        if (!open) return;
        setKind("any");
        setOrgId("");
        setCount("1");
        setMaxUses("1");
        setBonusCredits("0");
        setExpiresInDays("7");
        setNote("");
        setBusy(false);
        setError("");
        setGenerated([]);
        setCopied(false);
        setOrgsError("");
    }, [open]);

    useEffect(() => {
        if (!open || kind !== "org_member") return;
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
    }, [open, kind]);

    async function handleSubmit() {
        if (busy) return;
        setError("");
        const countNumber = Number(count);
        if (!/^\d+$/.test(count.trim()) || !Number.isInteger(countNumber) || countNumber < 1 || countNumber > 20) {
            setError("生成数量需为 1–20 的整数。");
            return;
        }
        const maxUsesNumber = Number(maxUses);
        if (!/^\d+$/.test(maxUses.trim()) || !Number.isInteger(maxUsesNumber) || maxUsesNumber < 1) {
            setError("每码可用次数需为不小于 1 的整数。");
            return;
        }
        const bonusNumber = Number(bonusCredits);
        if (!/^\d+$/.test(bonusCredits.trim() || "0") || !Number.isInteger(bonusNumber) || bonusNumber < 0) {
            setError("赠送积分需为不小于 0 的整数。");
            return;
        }
        const daysText = expiresInDays.trim();
        const daysNumber = daysText === "" ? 0 : Number(daysText);
        if (daysText !== "" && (!/^\d+$/.test(daysText) || !Number.isInteger(daysNumber) || daysNumber < 0 || daysNumber > 3650)) {
            setError("有效期天数需为 0–3650 的整数（0 表示永久有效）。");
            return;
        }
        if (kind === "org_member" && !orgId) {
            setError("指定企业成员邀请码必须选择企业。");
            return;
        }
        const trimmedNote = note.trim();
        if (trimmedNote.length > 200) {
            setError("备注不能超过 200 个字符。");
            return;
        }
        const payload: AdminInviteCreatePayload = {
            kind,
            maxUses: maxUsesNumber,
            count: countNumber,
            bonusCredits: bonusNumber,
            ...(kind === "org_member" ? { orgId } : {}),
            ...(daysNumber > 0 ? { expiresInDays: daysNumber } : {}),
            ...(trimmedNote ? { note: trimmedNote } : {}),
        };
        setBusy(true);
        try {
            const result = await createAdminInvites(payload, freshRequestSignal());
            const invites = Array.isArray(result.invites) ? result.invites : [];
            setGenerated(invites);
            setCopied(false);
            onCreated(invites);
        } catch (caught) {
            setError(adminErrorMessage(caught, "邀请码生成失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    async function handleCopyAll() {
        const ok = await copyTextToClipboard(generated.map((item) => item.code).join("\n"));
        setCopied(ok);
    }

    return (
        <AdminModal
            open={open}
            title="批量生成邀请码"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="生成邀请码"
            busy={busy}
            width={520}
            footer={
                generated.length > 0 ? (
                    <div className="flex flex-wrap justify-end gap-2 px-1 py-2">
                        <Button icon={<Copy className="size-4" />} onClick={() => void handleCopyAll()}>
                            {copied ? "已复制全部邀请码" : "一键复制全部邀请码"}
                        </Button>
                        <Button type="primary" onClick={onClose}>
                            完成
                        </Button>
                    </div>
                ) : undefined
            }
        >
            <AdminField label={<><span>邀请码类型</span><RequiredMark /></>}>
                <Select
                    value={kind}
                    aria-label="邀请码类型"
                    options={[
                        { value: "any", label: ADMIN_INVITE_KIND_LABELS.any },
                        { value: "personal", label: ADMIN_INVITE_KIND_LABELS.personal },
                        { value: "enterprise", label: ADMIN_INVITE_KIND_LABELS.enterprise },
                        { value: "org_member", label: ADMIN_INVITE_KIND_LABELS.org_member },
                    ]}
                    onChange={(value) => setKind(value as AdminInviteCode["kind"])}
                />
            </AdminField>
            {kind === "org_member" ? (
                <AdminField label={<><span>指定企业</span><RequiredMark /></>} error={orgsError || undefined}>
                    <Select
                        value={orgId || undefined}
                        loading={orgsLoading}
                        placeholder="选择企业"
                        aria-label="指定企业"
                        options={orgs.map((org) => ({ value: org.id, label: org.name }))}
                        onChange={(value) => setOrgId(String(value || ""))}
                    />
                </AdminField>
            ) : null}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label={<><span>生成数量</span><RequiredMark /></>} htmlFor="admin-invite-count" hint="1–20 个。">
                    <Input
                        id="admin-invite-count"
                        type="number"
                        min={1}
                        max={20}
                        step={1}
                        value={count}
                        onChange={(event) => setCount(event.target.value)}
                        aria-label="生成数量"
                    />
                </AdminField>
                <AdminField label={<><span>每码可用次数</span><RequiredMark /></>} htmlFor="admin-invite-max-uses">
                    <Input
                        id="admin-invite-max-uses"
                        type="number"
                        min={1}
                        step={1}
                        value={maxUses}
                        onChange={(event) => setMaxUses(event.target.value)}
                        aria-label="每码可用次数"
                    />
                </AdminField>
                <AdminField label="赠送积分" htmlFor="admin-invite-bonus">
                    <Input
                        id="admin-invite-bonus"
                        type="number"
                        min={0}
                        step={1}
                        value={bonusCredits}
                        onChange={(event) => setBonusCredits(event.target.value)}
                        aria-label="赠送积分"
                    />
                </AdminField>
                <AdminField label="有效期天数" htmlFor="admin-invite-expiry" hint="0 表示永久有效。">
                    <Input
                        id="admin-invite-expiry"
                        type="number"
                        min={0}
                        max={3650}
                        step={1}
                        value={expiresInDays}
                        onChange={(event) => setExpiresInDays(event.target.value)}
                        aria-label="有效期天数"
                    />
                </AdminField>
            </div>
            <AdminField label="备注" htmlFor="admin-invite-note">
                <Input
                    id="admin-invite-note"
                    value={note}
                    maxLength={200}
                    onChange={(event) => setNote(event.target.value)}
                    placeholder="可选，例如：渠道合作伙伴批次"
                    aria-label="备注"
                />
            </AdminField>
            {error ? <Callout tone="error">{error}</Callout> : null}
            {generated.length > 0 ? (
                <section aria-label="已生成邀请码" className="rounded-lg border border-border bg-surface-secondary p-3">
                    <p className="text-[var(--fs-caption)] font-medium leading-[18px] text-foreground">
                        已生成 {generated.length} 个邀请码（请立即复制保存）：
                    </p>
                    <pre className="mt-2 max-h-48 overflow-auto rounded-md border border-border bg-surface p-2 font-mono text-[var(--fs-caption)] leading-[18px] text-foreground [overflow-wrap:anywhere]">
                        {generated.map((item) => item.code).join("\n")}
                    </pre>
                    <div className="mt-2">
                        <Button size="small" icon={<Copy className="size-3.5" />} onClick={() => void handleCopyAll()}>
                            {copied ? "已复制全部邀请码" : "一键复制全部邀请码"}
                        </Button>
                    </div>
                </section>
            ) : null}
        </AdminModal>
    );
}
