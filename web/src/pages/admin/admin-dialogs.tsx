import { Input } from "antd";
import { useEffect, useState, type ReactNode } from "react";

import type { AdminCreditAdjustPayload } from "@/services/api/creative-admin";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";

import { AdminField, AdminModal, RequiredMark, freshRequestSignal } from "./admin-shared";
import { adminErrorMessage, generateOperationId } from "./admin-utils";

type AdjustDirection = "add" | "deduct";

export function AdminConfirmDialog({
    open,
    title,
    description,
    confirmText = "确定",
    danger = false,
    busy = false,
    onClose,
    onConfirm,
    children,
}: {
    open: boolean;
    title: string;
    description?: ReactNode;
    confirmText?: string;
    danger?: boolean;
    busy?: boolean;
    onClose: () => void;
    onConfirm: () => void | Promise<void>;
    children?: ReactNode;
}) {
    const [error, setError] = useState("");
    useEffect(() => {
        if (open) setError("");
    }, [open]);

    async function handleConfirm() {
        if (busy) return;
        setError("");
        try {
            await onConfirm();
        } catch (caught) {
            setError(adminErrorMessage(caught, "操作未能完成，请稍后重试。"));
        }
    }

    return (
        <AdminModal
            open={open}
            title={title}
            onClose={onClose}
            onConfirm={() => void handleConfirm()}
            confirmText={confirmText}
            danger={danger}
            busy={busy}
            width={460}
        >
            {description ? <div className="text-[var(--fs-body)] leading-[22px] text-foreground">{description}</div> : null}
            {children}
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function CreditAdjustDialog({
    open,
    title,
    targetLabel,
    onClose,
    onSubmit,
    onSuccess,
}: {
    open: boolean;
    title?: string;
    targetLabel: string;
    onClose: () => void;
    onSubmit: (payload: AdminCreditAdjustPayload, signal: AbortSignal) => Promise<unknown>;
    onSuccess?: () => void;
}) {
    const [direction, setDirection] = useState<AdjustDirection>("add");
    const [amount, setAmount] = useState("");
    const [reason, setReason] = useState("");
    const [operationId, setOperationId] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [fieldError, setFieldError] = useState("");

    useEffect(() => {
        if (!open) return;
        setDirection("add");
        setAmount("");
        setReason("");
        setOperationId(generateOperationId("credits"));
        setBusy(false);
        setError("");
        setFieldError("");
    }, [open, targetLabel]);

    async function handleSubmit() {
        if (busy) return;
        setError("");
        setFieldError("");
        const trimmedReason = reason.trim();
        const numericAmount = Number(amount);
        if (!/^\d+$/.test(amount.trim()) || !Number.isFinite(numericAmount) || numericAmount <= 0) {
            setFieldError("请输入大于 0 的整数积分数量。");
            return;
        }
        if (!trimmedReason) {
            setError("请填写调账原因。");
            return;
        }
        if (trimmedReason.length > 200) {
            setError("调账原因不能超过 200 个字符。");
            return;
        }
        const payload: AdminCreditAdjustPayload = {
            delta: direction === "add" ? numericAmount : -numericAmount,
            reason: trimmedReason,
            operationId,
        };
        setBusy(true);
        try {
            await onSubmit(payload, freshRequestSignal());
            onSuccess?.();
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "积分调账未能完成，请核对后重试。"));
        } finally {
            setBusy(false);
        }
    }

    const submitLabel = direction === "add" ? "确认充值增加" : "确认冲正扣减";

    return (
        <AdminModal
            open={open}
            title={title ?? "积分调账"}
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText={submitLabel}
            danger={direction === "deduct"}
            busy={busy}
            width={480}
        >
            <Callout tone="info" title={`调账对象：${targetLabel}`}>
                积分调账立即生效并写入积分账本与审计日志；请求带幂等操作号，失败重试不会重复扣加。
            </Callout>
            <AdminField label="调账方向">
                <SegmentedControl<AdjustDirection>
                    value={direction}
                    onChange={setDirection}
                    ariaLabel="积分调账方向"
                    options={[
                        { value: "add", label: "充值增加 (+)" },
                        { value: "deduct", label: "冲正扣减 (-)" },
                    ]}
                />
            </AdminField>
            <AdminField label="积分数量" htmlFor="admin-credit-amount" error={fieldError}>
                <Input
                    id="admin-credit-amount"
                    type="number"
                    min={1}
                    step={1}
                    inputMode="numeric"
                    value={amount}
                    onChange={(event) => setAmount(event.target.value)}
                    placeholder="请输入正整数积分"
                    aria-label="积分数量"
                    status={fieldError ? "error" : undefined}
                />
            </AdminField>
            <AdminField label="调账原因" htmlFor="admin-credit-reason">
                <Input.TextArea
                    id="admin-credit-reason"
                    rows={3}
                    maxLength={200}
                    showCount
                    value={reason}
                    onChange={(event) => setReason(event.target.value)}
                    placeholder="必填，例如：活动补偿 / 误扣冲正"
                    aria-label="调账原因"
                />
            </AdminField>
            <div className="rounded-lg border border-border bg-surface-secondary px-3 py-2 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                幂等操作号：<span className="font-mono text-foreground [overflow-wrap:anywhere]">{operationId}</span>
            </div>
            {error ? <Callout tone="error">{error}</Callout> : null}
            <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                标记<RequiredMark />为必填项；扣减时余额不足将由服务端拒绝。
            </p>
        </AdminModal>
    );
}
