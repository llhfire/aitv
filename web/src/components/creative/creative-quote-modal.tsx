import { Button } from "antd";
import { useCallback, useEffect, useState } from "react";

import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import {
    confirmOneClickQuote,
    createOneClickQuote,
    errorMessageOf,
    getOneClickQuote,
    type OneClickJob,
    type OneClickKind,
    type OneClickQuoteBundle,
} from "@/services/api/creative-oneclick";
import { formatStepName, formatStudioTime, ONECLICK_STAGE_LABELS } from "./creative-studio-constants";

export function pendingQuoteStorageKey(owner: string): string {
    return owner ? `creative-pending-quote:${owner}` : "";
}

export function useCreativeQuoteFlow(options: {
    owner: string;
    onConfirmed: (job: OneClickJob) => Promise<void> | void;
    onNotice: (text: string) => void;
}) {
    const { owner, onConfirmed, onNotice } = options;
    const [quote, setQuote] = useState<OneClickQuoteBundle | null>(null);
    const [quoteNotice, setQuoteNotice] = useState("");
    const [busy, setBusy] = useState(false);

    useEffect(() => {
        if (!owner) return;
        const storageKey = pendingQuoteStorageKey(owner);
        const saved = sessionStorage.getItem(storageKey);
        if (!saved || !/^[\w-]+$/.test(saved)) return;
        const controller = new AbortController();
        getOneClickQuote(saved, controller.signal)
            .then((existing) => {
                if (controller.signal.aborted) return;
                setQuote(existing);
                setQuoteNotice("上次提交结果尚未确认，请重试同一报价，避免重复扣费。");
            })
            .catch(() => {
                if (!controller.signal.aborted) {
                    onNotice("上次提交结果尚未核实，请先在任务记录中查看最新状态。");
                }
            });
        return () => controller.abort();
    }, [owner, onNotice]);

    const requestQuote = useCallback(
        async (kind: OneClickKind, input: unknown) => {
            if (busy) return;
            if (!owner) {
                onNotice("请先登录创意工作台。");
                return;
            }
            setBusy(true);
            try {
                const storageKey = pendingQuoteStorageKey(owner);
                const pending = storageKey ? sessionStorage.getItem(storageKey) : null;
                if (pending && /^[\w-]+$/.test(pending)) {
                    const existing = await getOneClickQuote(pending);
                    setQuote(existing);
                    setQuoteNotice("上次提交结果尚未确认，请重试同一报价，避免重复扣费。");
                    return;
                }
                setQuoteNotice("");
                const nextQuote = await createOneClickQuote(kind, input);
                setQuote(nextQuote);
            } catch (error) {
                onNotice(errorMessageOf(error));
            } finally {
                setBusy(false);
            }
        },
        [busy, owner, onNotice],
    );

    const confirm = useCallback(async () => {
        if (!quote || busy || !owner) return;
        const storageKey = pendingQuoteStorageKey(owner);
        setBusy(true);
        sessionStorage.setItem(storageKey, quote.quote.id);
        try {
            const response = await confirmOneClickQuote(quote.quote.id);
            sessionStorage.removeItem(storageKey);
            setQuote(null);
            setQuoteNotice("");
            onNotice("任务已提交，正在后台处理中。");
            await onConfirmed(response.job);
        } catch {
            setQuoteNotice("提交结果尚未确认，请重试同一报价，避免重复创建任务。");
        } finally {
            setBusy(false);
        }
    }, [busy, onConfirmed, onNotice, owner, quote]);

    const close = useCallback(() => {
        if (busy) return;
        setQuote(null);
        setQuoteNotice("");
    }, [busy]);

    return {
        quote,
        quoteNotice,
        busy,
        requestQuote,
        confirm,
        close,
    };
}

export function CreativeQuoteModal({
    quote,
    notice,
    busy,
    onCancel,
    onConfirm,
}: {
    quote: OneClickQuoteBundle | null;
    notice?: string;
    busy: boolean;
    onCancel: () => void;
    onConfirm: () => void;
}) {
    return (
        <AppModal
            open={Boolean(quote)}
            title="确认制作报价"
            onCancel={onCancel}
            maskClosable={!busy}
            closable={!busy}
            footer={
                <div className="flex justify-end gap-2">
                    <Button onClick={onCancel} disabled={busy}>
                        取消
                    </Button>
                    <Button type="primary" loading={busy} onClick={onConfirm}>
                        确认并开始制作
                    </Button>
                </div>
            }
        >
            {quote ? (
                <div className="space-y-4">
                    <div className="rounded-lg border border-border bg-surface-secondary p-3.5">
                        <div className="flex items-baseline justify-between gap-2">
                            <span className="text-[var(--fs-caption)] text-muted-foreground">预计最高预留积分</span>
                            <span className="text-[var(--fs-heading)] font-semibold tabular-nums text-foreground">
                                {quote.quote.total} 积分
                            </span>
                        </div>
                        <p className="mt-1 text-[var(--fs-caption)] text-muted-foreground">
                            确认后按最高预留额度冻结，未实际消耗的步骤积分会在终态结算后自动退回。
                        </p>
                        <p className="mt-1 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                            报价有效期至：{formatStudioTime(quote.quote.expiresAt)}
                        </p>
                    </div>

                    {notice ? <Callout tone="warning">{notice}</Callout> : null}

                    <div>
                        <p className="mb-2 text-[var(--fs-caption)] font-medium text-muted-foreground">执行步骤明细</p>
                        <ul className="divide-y divide-border rounded-lg border border-border bg-surface">
                            {quote.lines.map((line, index) => (
                                <li key={`${line.name || line.stage}-${index}`} className="flex items-center justify-between gap-3 px-3 py-2 text-[var(--fs-body)]">
                                    <span className="min-w-0 truncate text-foreground">
                                        {line.name ? formatStepName(line.name) : ONECLICK_STAGE_LABELS[line.stage] || line.stage}
                                    </span>
                                    <span className="shrink-0 tabular-nums text-muted-foreground">{line.price} 积分</span>
                                </li>
                            ))}
                        </ul>
                    </div>
                </div>
            ) : null}
        </AppModal>
    );
}
