import type { FormEvent } from "react";
import { Button } from "antd";

import { cn } from "@/lib/utils";
import type { OperationRecord } from "@/services/api/creative-operations";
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
    type LoadState,
} from "./shared";

interface DataSectionProps {
    rows: OperationRecord[];
    dataPage: number;
    total: number;
    loadState: LoadState;
    onFilter: (category: string, owner: string) => void;
    onDataPageChange: (page: number) => void;
}

export function DataSection({ rows, dataPage, total, loadState, onFilter, onDataPageChange }: DataSectionProps) {
    function handleFilter(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const form = event.currentTarget;
        onFilter(readField(form, "category"), readField(form, "owner"));
    }

    return (
        <SectionCard id="ops-data" title="运营数据">
            <form aria-label="筛选运营数据" onSubmit={handleFilter} className="flex flex-wrap items-end gap-3">
                <Field htmlFor="ops-category" label="类型">
                    <select id="ops-category" name="category" defaultValue="jobs" className={cn(INPUT_CLASS, "w-auto min-w-32")}>
                        <option value="jobs">生成任务</option>
                        <option value="ledger">积分流水</option>
                        <option value="audit">操作审计</option>
                        <option value="canvases">画布</option>
                        <option value="assets">素材</option>
                        <option value="works">旧作品</option>
                    </select>
                </Field>
                <Field htmlFor="ops-owner" label="账号或对象 ID">
                    <input className={cn(INPUT_CLASS, "w-56")} id="ops-owner" name="owner" maxLength={128} />
                </Field>
                <Button htmlType="submit">筛选</Button>
            </form>

            <div className="mt-4">
                <TableRegion label="运营记录">
                    <Table
                        caption="运营记录"
                        columns={[
                            { label: "记录 ID" },
                            { label: "账号或对象" },
                            { label: "操作人" },
                            { label: "类型" },
                            { label: "状态" },
                            { label: "数值", align: "right" },
                            { label: "时间" },
                        ]}
                    >
                        {rows.length > 0 ? (
                            rows.map((row) => (
                                <tr key={row.ID} className={ROW_CLASS}>
                                    <td className={cn(CELL_CLASS, "font-mono text-[var(--fs-caption)] [overflow-wrap:anywhere]")}>
                                        {row.ID}
                                    </td>
                                    <td className={cn(CELL_CLASS, "[overflow-wrap:anywhere]")}>{row.Owner}</td>
                                    <td className={CELL_CLASS}>{row.Actor}</td>
                                    <td className={CELL_CLASS}>{row.Kind}</td>
                                    <td className={CELL_CLASS}>{row.Status}</td>
                                    <td className={cn(CELL_CLASS, "text-right tabular-nums")}>{row.Amount}</td>
                                    <td className={cn(CELL_CLASS, "whitespace-nowrap tabular-nums")}>
                                        {new Date(row.CreatedAt).toLocaleString("zh-CN")}
                                    </td>
                                </tr>
                            ))
                        ) : (
                            <TableMessageRow
                                colSpan={7}
                                state={loadState}
                                emptyTitle="暂无运营记录"
                                emptyDescription="调整筛选条件或稍后再试。"
                            />
                        )}
                    </Table>
                </TableRegion>
            </div>
            <Pager ariaLabel="运营数据分页" page={dataPage} total={total} onChange={onDataPageChange} />
        </SectionCard>
    );
}
