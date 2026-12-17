import type { FormEvent } from "react";
import { Button } from "antd";

import { StatusBadge } from "@/components/ui/base/badges";
import { Callout } from "@/components/ui/product/callout";
import { cn } from "@/lib/utils";
import { creativeOperations, type Account } from "@/services/api/creative-operations";
import {
    CELL_CLASS,
    Field,
    INPUT_CLASS,
    Pager,
    ROW_CLASS,
    SectionCard,
    Table,
    TableMessageRow,
    TableRegion,
    readField,
    type Grant,
    type LoadState,
    type RunAction,
} from "./shared";

interface AccountsSectionProps {
    accounts: Account[];
    accountPage: number;
    accountTotal: number;
    loadState: LoadState;
    busy: boolean;
    pending: Grant | null;
    onAccountPageChange: (page: number) => void;
    onRun: RunAction;
    onGrant: (data: Grant) => void;
    onUnsupported: () => void;
}

export function AccountsSection({
    accounts,
    accountPage,
    accountTotal,
    loadState,
    busy,
    pending,
    onAccountPageChange,
    onRun,
    onGrant,
    onUnsupported,
}: AccountsSectionProps) {
    function handleCreateAccount(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const form = event.currentTarget;
        void onRun(
            () =>
                creativeOperations
                    .createAccount(readField(form, "username"), String(new FormData(form).get("secret") || ""))
                    .then(() => form.reset()),
            "账号已创建。",
        );
    }

    function handleGrant(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const form = event.currentTarget;
        if (pending) {
            onGrant(pending);
            return;
        }
        if (!crypto?.randomUUID) {
            onUnsupported();
            return;
        }
        onGrant({
            accountId: readField(form, "accountId"),
            amount: Number(readField(form, "amount")),
            reason: readField(form, "reason"),
            operationId: crypto.randomUUID(),
        });
    }

    return (
        <SectionCard id="ops-accounts" title="账号与积分">
            <TableRegion label="账号列表">
                <Table
                    caption="账号列表"
                    columns={[{ label: "账号" }, { label: "角色" }, { label: "状态" }, { label: "积分", align: "right" }]}
                >
                    {accounts.length > 0 ? (
                        accounts.map((account) => (
                            <tr key={account.ID} className={ROW_CLASS}>
                                <td className={cn(CELL_CLASS, "font-medium")}>{account.Username}</td>
                                <td className={CELL_CLASS}>{account.Role === "admin" ? "管理员" : "用户"}</td>
                                <td className={CELL_CLASS}>
                                    <StatusBadge
                                        tone={account.Disabled ? "warning" : "success"}
                                        label={account.Disabled ? "已停用" : "正常"}
                                    />
                                </td>
                                <td className={cn(CELL_CLASS, "text-right tabular-nums")}>{account.Credits}</td>
                            </tr>
                        ))
                    ) : (
                        <TableMessageRow
                            colSpan={4}
                            state={loadState}
                            emptyTitle="暂无账号"
                            emptyDescription="新建账号后会显示在这里。"
                        />
                    )}
                </Table>
            </TableRegion>
            <Pager ariaLabel="账号分页" page={accountPage} total={accountTotal} onChange={onAccountPageChange} />

            <div className="mt-5 grid gap-4 md:grid-cols-2">
                <form
                    aria-label="创建账号"
                    method="post"
                    action="/api/creative-operations/accounts/create"
                    onSubmit={handleCreateAccount}
                    className="flex flex-col gap-3 rounded-lg border border-border bg-surface-secondary p-4"
                >
                    <h3 className="text-[var(--fs-body)] font-semibold text-foreground">创建账号</h3>
                    <Field htmlFor="ops-user" label="用户名">
                        <input className={INPUT_CLASS} id="ops-user" name="username" required autoComplete="off" />
                    </Field>
                    <Field htmlFor="ops-secret" label="初始密码">
                        <input
                            className={INPUT_CLASS}
                            id="ops-secret"
                            name="secret"
                            type="password"
                            required
                            autoComplete="new-password"
                        />
                    </Field>
                    <div>
                        <Button type="primary" htmlType="submit" disabled={busy}>
                            创建账号
                        </Button>
                    </div>
                </form>

                <form
                    aria-label="增加积分"
                    method="post"
                    action="/api/creative-operations/accounts/grant"
                    onSubmit={handleGrant}
                    className="flex flex-col gap-3 rounded-lg border border-border bg-surface-secondary p-4"
                >
                    <h3 className="text-[var(--fs-body)] font-semibold text-foreground">增加积分</h3>
                    {pending ? (
                        <Callout tone="warning">
                            上次结果未确认：账号 {pending.accountId}，{pending.amount} 积分，原因 {pending.reason}。
                        </Callout>
                    ) : (
                        <>
                            <Field htmlFor="ops-account" label="账号">
                                <select className={INPUT_CLASS} id="ops-account" name="accountId" required>
                                    {accounts.map((account) => (
                                        <option key={account.ID} value={account.ID}>
                                            {account.Username}
                                        </option>
                                    ))}
                                </select>
                            </Field>
                            <Field htmlFor="ops-amount" label="增加积分">
                                <input
                                    className={cn(INPUT_CLASS, "tabular-nums")}
                                    id="ops-amount"
                                    name="amount"
                                    type="number"
                                    min="1"
                                    max="1000000000"
                                    required
                                />
                            </Field>
                            <Field htmlFor="ops-reason" label="原因">
                                <input className={INPUT_CLASS} id="ops-reason" name="reason" maxLength={200} required />
                            </Field>
                        </>
                    )}
                    <div>
                        <Button type="primary" htmlType="submit" disabled={busy}>
                            {pending ? "重试相同积分操作" : "确认增加积分"}
                        </Button>
                    </div>
                </form>
            </div>
        </SectionCard>
    );
}
