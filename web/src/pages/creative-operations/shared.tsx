import type { ReactNode } from "react";
import { Button } from "antd";

import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";

export type Grant = { accountId: string; operationId: string; reason: string; amount: number };
export type LoadState = "loading" | "ready" | "error";
export type RunAction = (action: () => Promise<unknown>, success: string) => void;

export const LIST_PAGE_SIZE = 30;

export const INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-2 text-[var(--fs-body)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none focus-visible:ring-2 focus-visible:ring-ring";

export const readField = (form: HTMLFormElement, field: string) => String(new FormData(form).get(field) || "").trim();

export function Field({ htmlFor, label, children }: { htmlFor: string; label: string; children: ReactNode }) {
    return (
        <div className="flex min-w-0 flex-col gap-1.5">
            <label htmlFor={htmlFor} className="text-[var(--fs-caption)] font-medium text-muted-foreground">
                {label}
            </label>
            {children}
        </div>
    );
}

export function SectionCard({
    id,
    title,
    description,
    children,
    className,
}: {
    id: string;
    title: string;
    description?: string;
    children: ReactNode;
    className?: string;
}) {
    return (
        <section aria-labelledby={`${id}-title`} className={cn("rounded-xl border border-border bg-surface p-4 sm:p-5", className)}>
            <div className="flex flex-col gap-1">
                <h2 id={`${id}-title`} className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">
                    {title}
                </h2>
                {description ? <p className="text-[var(--fs-caption)] text-muted-foreground">{description}</p> : null}
            </div>
            <div className="mt-4">{children}</div>
        </section>
    );
}

export function TableRegion({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div
            role="region"
            aria-label={label}
            tabIndex={0}
            className="overflow-x-auto rounded-lg border border-border focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
            {children}
        </div>
    );
}

export function Table({
    caption,
    columns,
    children,
}: {
    caption: string;
    columns: Array<{ label: string; align?: "left" | "right" }>;
    children: ReactNode;
}) {
    return (
        <table className="w-full border-collapse text-left text-[var(--fs-body)] text-foreground">
            <caption className="sr-only">{caption}</caption>
            <thead className="text-[var(--fs-caption)] text-muted-foreground">
                <tr>
                    {columns.map((column) => (
                        <th
                            key={column.label}
                            scope="col"
                            className={cn("whitespace-nowrap bg-surface-secondary px-3 py-2 font-medium", column.align === "right" && "text-right")}
                        >
                            {column.label}
                        </th>
                    ))}
                </tr>
            </thead>
            <tbody>{children}</tbody>
        </table>
    );
}

export const ROW_CLASS = "border-t border-border transition-colors hover:bg-surface-hover";
export const CELL_CLASS = "px-3 py-2.5 align-middle";

export function TableMessageRow({
    colSpan,
    state,
    emptyTitle,
    emptyDescription,
}: {
    colSpan: number;
    state: LoadState;
    emptyTitle: string;
    emptyDescription?: string;
}) {
    return (
        <tr>
            <td colSpan={colSpan} className="px-3 py-2">
                {state === "loading" ? (
                    <p className="py-6 text-center text-[var(--fs-caption)] text-muted-foreground">正在加载…</p>
                ) : state === "error" ? (
                    <p className="py-6 text-center text-[var(--fs-caption)] text-status-error">数据读取失败，请稍后重试。</p>
                ) : (
                    <EmptyState size="compact" title={emptyTitle} description={emptyDescription} />
                )}
            </td>
        </tr>
    );
}

export function Pager({
    ariaLabel,
    page,
    total,
    onChange,
}: {
    ariaLabel: string;
    page: number;
    total: number;
    onChange: (page: number) => void;
}) {
    return (
        <nav aria-label={ariaLabel} className="mt-4 flex flex-wrap items-center justify-between gap-3 text-[var(--fs-caption)] text-muted-foreground">
            <span className="tabular-nums">
                第 {page} 页，共 {total} 条
            </span>
            <div className="flex items-center gap-2">
                <Button size="small" disabled={page <= 1} onClick={() => onChange(page - 1)}>
                    上一页
                </Button>
                <Button size="small" disabled={page * LIST_PAGE_SIZE >= total} onClick={() => onChange(page + 1)}>
                    下一页
                </Button>
            </div>
        </nav>
    );
}
