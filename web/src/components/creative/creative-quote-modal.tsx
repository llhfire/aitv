import { Button } from "antd";
import { useCallback, useEffect, useRef, useState } from "react";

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
import { canStartReplica } from "./replica-authorization";
import { ReplicaPlan } from "./replica-plan";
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

    const running = useRef(false);
    const scope = useRef(0);
    useEffect(() => () => { scope.current++; }, [owner]);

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

    const submit = useCallback(async (offer: OneClickQuoteBundle, limit?: number) => {
        const key = pendingQuoteStorageKey(owner);
        const id = offer.quote.id;
        const stamp = scope.current;
        const pending = sessionStorage.getItem(key);
        if (pending && pending !== id) {
            onNotice("已有待核实的提交，请先查看任务记录。");
            return;
        }
        sessionStorage.setItem(key, id);
        let job: OneClickJob;
        try {
            ({ job } = await confirmOneClickQuote(id, limit));
        } catch {
            if (scope.current === stamp) {
                setQuote(offer);
                setQuoteNotice("提交结果尚未确认，请核实同一报价。不会自动重试。");
            }
            return;
        }
        if (sessionStorage.getItem(key) === id) sessionStorage.removeItem(key);
        if (scope.current !== stamp) return;
        setQuote(null);
        setQuoteNotice("");
        onNotice("任务已提交，正在后台处理中。");
        await onConfirmed(job);
    }, [owner, onConfirmed, onNotice]);

    const requestQuote = useCallback(
        async (kind: OneClickKind, input: unknown, limit?: number) => {
            if (running.current || quote) return;
            if (!owner) {
                onNotice("请先登录创意工作台。");
                return;
            }
            const stamp = scope.current;
            running.current = true;
            setBusy(true);
            try {
                const pending = sessionStorage.getItem(pendingQuoteStorageKey(owner));
                if (pending && /^[\w-]+$/.test(pending)) {
                    const existing = await getOneClickQuote(pending);
                    if (stamp !== scope.current) return;
                    setQuote(existing);
                    setQuoteNotice("上次提交结果尚未确认，请核实同一报价。不会自动重试。");
                    return;
                }
                setQuoteNotice("");
                const next = await createOneClickQuote(kind, input);
                if (stamp !== scope.current) return;
                if (limit !== undefined && kind === "ad-reference") {
                    if (canStartReplica(next, limit)) {
                        await submit(next, limit);
                        return;
                    }
                    setQuoteNotice(next.quote.total > limit
                        ? `报价超过本次上限 ${limit} 积分，未提交。确认将按完整报价制作。`
                        : "未能核对本次限额或计划，未自动提交。请检查报价。");
                }
                setQuote(next);
            } catch (error) {
                if (stamp === scope.current) onNotice(errorMessageOf(error));
            } finally {
                running.current = false;
                setBusy(false);
            }
        },
        [owner, onNotice, quote, submit],
    );

    const confirm = useCallback(async () => {
        if (!quote || running.current || !owner) return;
        running.current = true;
        setBusy(true);
        try {
            await submit(quote);
        } catch (error) {
            setQuoteNotice(errorMessageOf(error));
        } finally {
            running.current = false;
            setBusy(false);
        }
    }, [owner, quote, submit]);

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
            scrollBody
            onCancel={onCancel}
            maskClosable={!busy}
            closable={!busy}
            footer={
                <div className="flex flex-wrap justify-end gap-2">
                    <Button onClick={onCancel} disabled={busy}>
                        取消
                    </Button>
                    <Button type="primary" loading={busy} onClick={onConfirm}>
                        确认并开始制作{quote ? ` · ${quote.quote.total} 积分` : ""}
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

                    {quote.replicaShots?.length ? (
                        <ReplicaPlan shots={quote.replicaShots} />
                    ) : quote.editSegments?.length ? (
                        <div className="space-y-2">
                            <h3 className="text-[var(--fs-body)] font-medium">将送去编辑的原片片段</h3>
                            <ul className="flex flex-wrap gap-2 text-[var(--fs-caption)] tabular-nums">
                                {quote.editSegments.map(({ startSec, endSec }) => (
                                    <li key={startSec} className="rounded-md border border-border px-2 py-1">
                                        {startSec}–{endSec} 秒
                                    </li>
                                ))}
                            </ul>
                            <p className="text-[var(--fs-caption)] text-muted-foreground">
                                短镜头可能扩展到相邻画面。其余时段沿用原片画面。
                            </p>
                        </div>
                    ) : null}

                    <div>
                        <p className="mb-2 text-[var(--fs-caption)] font-medium text-muted-foreground">执行步骤明细</p>
                        <ul className="divide-y divide-border rounded-lg border border-border bg-surface">
                            {quote.lines.map((line, index) => (
                                <li key={`${line.name || line.stage}-${index}`} className="flex items-center justify-between gap-3 px-3 py-2 text-[var(--fs-body)]">
                                    <span className="min-w-0 text-foreground [overflow-wrap:anywhere]">
                                        {line.name ? formatStepName(line.name, quote.replicaShots) : ONECLICK_STAGE_LABELS[line.stage] || line.stage}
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
