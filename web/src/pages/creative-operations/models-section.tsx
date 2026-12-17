import type { FormEvent } from "react";
import { Button } from "antd";

import { StatusBadge } from "@/components/ui/base/badges";
import { Callout } from "@/components/ui/product/callout";
import { cn } from "@/lib/utils";
import { creativeOperations, type Price, type Stage } from "@/services/api/creative-operations";
import { hydrateLocalModelConfig } from "@/services/local-model-config-hydrator";
import {
    CELL_CLASS,
    Field,
    INPUT_CLASS,
    ROW_CLASS,
    SectionCard,
    Table,
    TableMessageRow,
    TableRegion,
    readField,
    type LoadState,
    type RunAction,
} from "./shared";

interface ModelsSectionProps {
    models: Stage[];
    prices: Price[];
    loadState: LoadState;
    busy: boolean;
    onRun: RunAction;
}

function stageStatus(stage: Stage): { tone: "success" | "warning" | "neutral"; label: string } {
    if (stage.Verified) return { tone: "success", label: "已验证" };
    if (stage.HasKey) return { tone: "warning", label: "待验证" };
    return { tone: "neutral", label: "未配置" };
}

export function ModelsSection({ models, prices, loadState, busy, onRun }: ModelsSectionProps) {
    const stageOptions = models.map((item) => (
        <option key={item.Stage} value={item.Stage}>
            {item.Label}
        </option>
    ));
    const unconfiguredPrices = prices.filter((price) => !price.Configured);

    function handleSaveModel(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const form = event.currentTarget;
        const data = {
            stage: readField(form, "stage"),
            model: readField(form, "model"),
            endpoint: readField(form, "endpoint"),
            key: String(new FormData(form).get("key") || ""),
        };
        void onRun(
            () =>
                creativeOperations.saveModel(data).then(() => {
                    const element = form.elements.namedItem("key");
                    if (element instanceof HTMLInputElement) element.value = "";
                }),
            "模型已保存，请验证。",
        );
    }

    function handleVerifyModel(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const stage = readField(event.currentTarget, "stage");
        void onRun(
            () =>
                creativeOperations.verifyModel(stage).then(() => {
                    void hydrateLocalModelConfig().catch(() => undefined);
                }),
            "模型验证成功。",
        );
    }

    function handleSavePrice(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const form = event.currentTarget;
        const stage = readField(form, "stage");
        const amount = Number(readField(form, "amount"));
        void onRun(() => creativeOperations.savePrice(stage, amount), "阶段积分已保存。");
    }

    return (
        <SectionCard id="ops-models" title="生成阶段模型" description="密钥保存在服务端；配置后需验证模型。">
            {unconfiguredPrices.length > 0 ? (
                <Callout tone="warning" title="有阶段尚未设置积分定价" className="mb-4">
                    未设置：{unconfiguredPrices.map((price) => price.Label).join("、")}。请在「阶段积分」中补齐后再投入运营。
                </Callout>
            ) : null}

            <TableRegion label="模型配置">
                <Table
                    caption="阶段模型"
                    columns={[{ label: "阶段" }, { label: "模型" }, { label: "服务地址" }, { label: "状态" }]}
                >
                    {models.length > 0 ? (
                        models.map((stage) => {
                            const status = stageStatus(stage);
                            return (
                                <tr key={stage.Stage} className={ROW_CLASS}>
                                    <td className={cn(CELL_CLASS, "font-medium")}>{stage.Label}</td>
                                    <td className={CELL_CLASS}>
                                        {stage.Model ? (
                                            <span className="font-mono text-[var(--fs-caption)]">{stage.Model}</span>
                                        ) : (
                                            "未配置"
                                        )}
                                    </td>
                                    <td className={cn(CELL_CLASS, "[overflow-wrap:anywhere]")}>
                                        {stage.Endpoint ? (
                                            <span className="font-mono text-[var(--fs-caption)]">{stage.Endpoint}</span>
                                        ) : (
                                            "—"
                                        )}
                                    </td>
                                    <td className={CELL_CLASS}>
                                        <StatusBadge tone={status.tone} label={status.label} />
                                    </td>
                                </tr>
                            );
                        })
                    ) : (
                        <TableMessageRow
                            colSpan={4}
                            state={loadState}
                            emptyTitle="暂无阶段模型"
                            emptyDescription="配置并验证阶段模型后会显示在这里。"
                        />
                    )}
                </Table>
            </TableRegion>

            <div className="mt-5 grid gap-4 lg:grid-cols-3">
                <form
                    aria-label="保存模型"
                    method="post"
                    action="/api/creative-operations/models/save"
                    onSubmit={handleSaveModel}
                    className="flex flex-col gap-3 rounded-lg border border-border bg-surface-secondary p-4"
                >
                    <h3 className="text-[var(--fs-body)] font-semibold text-foreground">保存模型</h3>
                    <Field htmlFor="ops-stage" label="阶段">
                        <select className={INPUT_CLASS} id="ops-stage" name="stage">
                            {stageOptions}
                        </select>
                    </Field>
                    <Field htmlFor="ops-model" label="模型 ID">
                        <input className={INPUT_CLASS} id="ops-model" name="model" required />
                    </Field>
                    <Field htmlFor="ops-endpoint" label="服务地址">
                        <input className={INPUT_CLASS} id="ops-endpoint" name="endpoint" type="url" required />
                    </Field>
                    <Field htmlFor="ops-key" label="密钥（同一地址留空可复用）">
                        <input
                            className={INPUT_CLASS}
                            id="ops-key"
                            name="key"
                            type="password"
                            autoComplete="new-password"
                        />
                    </Field>
                    <div>
                        <Button type="primary" htmlType="submit" disabled={busy}>
                            保存
                        </Button>
                    </div>
                </form>

                <form
                    aria-label="验证模型"
                    method="post"
                    action="/api/creative-operations/models/verify"
                    onSubmit={handleVerifyModel}
                    className="flex flex-col gap-3 rounded-lg border border-border bg-surface-secondary p-4"
                >
                    <h3 className="text-[var(--fs-body)] font-semibold text-foreground">验证模型</h3>
                    <Field htmlFor="ops-verify" label="阶段">
                        <select className={INPUT_CLASS} id="ops-verify" name="stage">
                            {stageOptions}
                        </select>
                    </Field>
                    <div>
                        <Button htmlType="submit" disabled={busy}>
                            验证
                        </Button>
                    </div>
                </form>

                <form
                    aria-label="阶段定价"
                    method="post"
                    action="/api/creative-operations/models/price"
                    onSubmit={handleSavePrice}
                    className="flex flex-col gap-3 rounded-lg border border-border bg-surface-secondary p-4"
                >
                    <h3 className="text-[var(--fs-body)] font-semibold text-foreground">阶段积分</h3>
                    {prices.length > 0 ? (
                        <ul className="flex flex-wrap gap-1.5" aria-label="阶段定价状态">
                            {prices.map((price) => (
                                <li key={price.Stage}>
                                    <StatusBadge
                                        tone={price.Configured ? "success" : "warning"}
                                        label={`${price.Label} · ${price.Configured ? `${price.Amount} 积分` : "未设置"}`}
                                    />
                                </li>
                            ))}
                        </ul>
                    ) : null}
                    <Field htmlFor="ops-price-stage" label="阶段">
                        <select className={INPUT_CLASS} id="ops-price-stage" name="stage">
                            {prices.map((price) => (
                                <option key={price.Stage} value={price.Stage}>
                                    {price.Label}（{price.Configured ? `${price.Amount} 积分` : "未设置"}）
                                </option>
                            ))}
                        </select>
                    </Field>
                    <Field htmlFor="ops-price" label="每次积分（0 表示免费）">
                        <input
                            className={cn(INPUT_CLASS, "tabular-nums")}
                            id="ops-price"
                            name="amount"
                            type="number"
                            min="0"
                            max="1000000000"
                            required
                        />
                    </Field>
                    <div>
                        <Button type="primary" htmlType="submit" disabled={busy}>
                            保存积分
                        </Button>
                    </div>
                </form>
            </div>
        </SectionCard>
    );
}
