import { Coins, Loader2 } from "lucide-react";
import { useCallback, useEffect, useState } from "react";

import { PageHeader, PaginationBar, WorkspacePage } from "@/components/layout/workspace-page";
import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import { getMyCreditLedger, type CreditLedgerEntry } from "@/services/api/creative-credits";
import { errorMessageOf } from "@/services/api/creative-oneclick";
import { formatDateTime } from "./commerce-workbench-shared";

const REASON_LABELS: Record<string, string> = {
    generation: "生成消耗",
    generation_refund: "生成退款",
    generation_budget: "生成任务预扣",
    generation_budget_refund: "生成任务退款",
    generation_budget_retry: "补跑步骤扣费",
    register_bonus: "注册赠送积分",
    admin_create_credits: "开通赠送积分",
    topup: "充值入账",
    recharge: "充值入账",
};

export function creditReasonLabel(reason: string): string {
    const key = (reason ?? "").trim();
    if (!key) return "积分调整";
    return REASON_LABELS[key] ?? key;
}

function formatDelta(delta: number): string {
    if (delta > 0) return `+${delta.toLocaleString("zh-CN")}`;
    return delta.toLocaleString("zh-CN");
}

function LedgerEntryRow({ entry }: { entry: CreditLedgerEntry }) {
    const positive = entry.delta > 0;
    return (
        <div className="flex items-start justify-between gap-3 rounded-lg border border-border bg-surface-secondary p-3 md:hidden">
            <div className="min-w-0">
                <p className="text-[var(--fs-body)] font-medium text-foreground">{creditReasonLabel(entry.reason)}</p>
                <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">{formatDateTime(entry.createdAt)}</p>
                <p className="mt-1 text-[var(--fs-caption)] tabular-nums text-muted-foreground">变动后余额 {entry.balanceAfter.toLocaleString("zh-CN")}</p>
            </div>
            <span className={cn("shrink-0 text-[var(--fs-body)] font-semibold tabular-nums", positive ? "text-status-success" : "text-status-error")}>
                {formatDelta(entry.delta)}
            </span>
        </div>
    );
}

export default function CreditsPage() {
    const [entries, setEntries] = useState<CreditLedgerEntry[]>([]);
    const [balance, setBalance] = useState(0);
    const [total, setTotal] = useState(0);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");

    const load = useCallback(async (nextPage: number, nextSize: number, signal?: AbortSignal) => {
        setLoading(true);
        setError("");
        try {
            const data = await getMyCreditLedger(nextPage, nextSize, signal);
            if (signal?.aborted) return;
            setEntries(Array.isArray(data.entries) ? data.entries : []);
            setBalance(data.balance ?? 0);
            setTotal(data.total ?? 0);
        } catch (err) {
            if (signal?.aborted) return;
            setError(errorMessageOf(err, "积分流水加载失败，请稍后重试。"));
        } finally {
            if (!signal?.aborted) setLoading(false);
        }
    }, []);

    useEffect(() => {
        const controller = new AbortController();
        void load(page, pageSize, controller.signal);
        return () => controller.abort();
    }, [load, page, pageSize]);

    return (
        <WorkspacePage>
            <PageHeader
                title="积分与流水"
                description="查看当前账号可用积分余额，以及每次生成消耗、退款与充值明细。"
            />
            <section className="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="rounded-xl border border-border bg-surface p-4 sm:p-5">
                    <div className="flex items-center gap-2 text-[var(--fs-caption)] text-muted-foreground">
                        <Coins className="size-4" aria-hidden />
                        当前积分余额
                    </div>
                    <p className="mt-2 text-[28px]/[36px] font-semibold tabular-nums text-foreground">{balance.toLocaleString("zh-CN")}</p>
                </div>
                <div className="rounded-xl border border-border bg-surface p-4 sm:p-5">
                    <div className="text-[var(--fs-caption)] text-muted-foreground">流水记录</div>
                    <p className="mt-2 text-[28px]/[36px] font-semibold tabular-nums text-foreground">{total.toLocaleString("zh-CN")}</p>
                    <p className="mt-1 text-[var(--fs-caption)] text-muted-foreground">按时间倒序展示每次积分变动</p>
                </div>
            </section>

            {error ? (
                <div className="mt-4">
                    <Callout tone="error" onClose={() => setError("")}>
                        <span role="alert">{error}</span>
                    </Callout>
                </div>
            ) : null}

            <section className="mt-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h2 className="text-[var(--fs-body)] font-medium text-foreground">积分明细</h2>
                    {loading ? (
                        <span className="inline-flex items-center gap-1.5 text-[var(--fs-caption)] text-muted-foreground" role="status">
                            <Loader2 className="size-3.5 animate-spin" aria-hidden />
                            正在加载…
                        </span>
                    ) : null}
                </div>

                {!loading && entries.length === 0 && !error ? (
                    <div className="mt-4">
                        <EmptyState icon={Coins} title="暂无积分流水" description="完成一次生成任务或充值后，这里会显示积分变动明细。" />
                    </div>
                ) : (
                    <>
                        <div className="mt-3 space-y-2 md:hidden">
                            {entries.map((entry) => (
                                <LedgerEntryRow key={entry.id} entry={entry} />
                            ))}
                        </div>
                        <div className="mt-3 hidden overflow-x-auto rounded-lg border border-border md:block">
                            <table className="w-full border-collapse text-left text-[var(--fs-caption)]">
                                <thead className="bg-surface-secondary text-muted-foreground">
                                    <tr>
                                        <th scope="col" className="px-3 py-2 font-medium">时间</th>
                                        <th scope="col" className="px-3 py-2 font-medium">类型</th>
                                        <th scope="col" className="px-3 py-2 text-right font-medium">积分变动</th>
                                        <th scope="col" className="px-3 py-2 text-right font-medium">变动后余额</th>
                                        <th scope="col" className="px-3 py-2 font-medium">流水号</th>
                                    </tr>
                                </thead>
                                <tbody className="divide-y divide-border">
                                    {entries.map((entry) => (
                                        <tr key={entry.id}>
                                            <td className="whitespace-nowrap px-3 py-2 tabular-nums text-muted-foreground">{formatDateTime(entry.createdAt)}</td>
                                            <td className="px-3 py-2 font-medium text-foreground">{creditReasonLabel(entry.reason)}</td>
                                            <td className={cn("whitespace-nowrap px-3 py-2 text-right font-semibold tabular-nums", entry.delta > 0 ? "text-status-success" : "text-status-error")}>
                                                {formatDelta(entry.delta)}
                                            </td>
                                            <td className="whitespace-nowrap px-3 py-2 text-right tabular-nums text-muted-foreground">{entry.balanceAfter.toLocaleString("zh-CN")}</td>
                                            <td className="max-w-[240px] truncate px-3 py-2 font-mono text-[12px]/[20px] text-muted-foreground" title={entry.id}>{entry.id}</td>
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </div>
                        <PaginationBar
                            current={page}
                            pageSize={pageSize}
                            total={total}
                            itemLabel="条"
                            onChange={(nextPage, nextSize) => {
                                setPage(nextPage);
                                setPageSize(nextSize);
                            }}
                        />
                    </>
                )}
            </section>
        </WorkspacePage>
    );
}
