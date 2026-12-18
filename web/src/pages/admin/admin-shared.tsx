import { Button, Input } from "antd";
import copy from "copy-to-clipboard";
import { ArrowLeft, Copy, RefreshCw, ShieldAlert, TriangleAlert, type LucideIcon } from "lucide-react";
import {
    useCallback,
    useEffect,
    useRef,
    useState,
    type DependencyList,
    type HTMLAttributes,
    type KeyboardEvent,
    type ReactNode,
} from "react";
import { useNavigate } from "react-router";

import { PageHeader, PaginationBar } from "@/components/layout/workspace-page";
import { AppModal } from "@/components/ui/product/app-modal";
import { Callout, type CalloutTone } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";

import {
    adminErrorMessage,
    evaluateMarginTone,
    formatPercent,
    generateStrongPassword,
    isAbortError,
    isForbiddenError,
} from "./admin-utils";

export const ADMIN_INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-2 text-[var(--fs-body)] leading-[22px] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none focus-visible:ring-2 focus-visible:ring-ring";

export const ADMIN_TEXTAREA_CLASS = `${ADMIN_INPUT_CLASS} min-h-20 resize-y`;

export const ADMIN_SECONDARY_BUTTON_CLASS =
    "inline-flex items-center justify-center gap-1.5 rounded-lg border border-border bg-surface px-3 py-1.5 text-[var(--fs-caption)] leading-[18px] font-medium text-foreground transition-colors hover:bg-surface-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50";

export const ADMIN_DANGER_BUTTON_CLASS =
    "inline-flex items-center justify-center gap-1.5 rounded-lg border border-status-error bg-status-error px-3 py-1.5 text-[var(--fs-caption)] leading-[18px] font-medium text-[var(--destructive-foreground)] transition-colors hover:opacity-90 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50";

export type AdminNoticePayload = { text: string; tone: CalloutTone };

export type StatusTone = "success" | "warning" | "error" | "info" | "neutral";

export async function copyTextToClipboard(text: string): Promise<boolean> {
    if (!text) return false;
    try {
        if (typeof navigator !== "undefined" && typeof navigator.clipboard?.writeText === "function") {
            await navigator.clipboard.writeText(text);
            return true;
        }
    } catch {
        // fall through to legacy copy helper
    }
    return copy(text);
}

export function freshRequestSignal(): AbortSignal {
    return new AbortController().signal;
}

export type AdminQueryResult<T> = {
    data: T | null;
    loading: boolean;
    initialLoading: boolean;
    error: string;
    forbidden: boolean;
    reload: () => void;
    setData: (next: T | null | ((previous: T | null) => T | null)) => void;
};

/** 运营后台统一读取 hook：始终传入 AbortSignal，支持筛选依赖硬刷新与 reload 软刷新（保留旧数据）。 */
export function useAdminQuery<T>(loader: (signal: AbortSignal) => Promise<T>, deps: DependencyList, errorFallback: string): AdminQueryResult<T> {
    const loaderRef = useRef(loader);
    loaderRef.current = loader;
    const [tick, setTick] = useState(0);
    const [snapshot, setSnapshot] = useState<{ data: T | null; loading: boolean; error: string; forbidden: boolean }>({
        data: null,
        loading: true,
        error: "",
        forbidden: false,
    });
    const triggerRef = useRef<{ tick: number | null; deps: unknown[] | null }>({ tick: null, deps: null });
    const requestIdRef = useRef(0);

    useEffect(() => {
        const previous = triggerRef.current;
        const depsChanged =
            previous.deps === null ||
            previous.deps.length !== deps.length ||
            deps.some((value, index) => !Object.is(value, previous.deps?.[index]));
        const tickChanged = previous.tick !== null && previous.tick !== tick;
        const soft = tickChanged && !depsChanged;
        triggerRef.current = { tick, deps: [...deps] };

        const controller = new AbortController();
        const requestId = ++requestIdRef.current;
        setSnapshot((current) =>
            soft && current.data !== null
                ? { data: current.data, loading: true, error: "", forbidden: false }
                : { data: null, loading: true, error: "", forbidden: false },
        );
        loaderRef
            .current(controller.signal)
            .then((data) => {
                if (controller.signal.aborted || requestId !== requestIdRef.current) return;
                setSnapshot({ data, loading: false, error: "", forbidden: false });
            })
            .catch((error: unknown) => {
                if (controller.signal.aborted || requestId !== requestIdRef.current || isAbortError(error)) return;
                setSnapshot((current) => ({
                    data: current.data,
                    loading: false,
                    error: adminErrorMessage(error, errorFallback),
                    forbidden: isForbiddenError(error),
                }));
            });
        return () => controller.abort();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [...deps, tick]);

    const reload = useCallback(() => setTick((value) => value + 1), []);
    const setData = useCallback((next: T | null | ((previous: T | null) => T | null)) => {
        setSnapshot((current) => ({
            ...current,
            data: typeof next === "function" ? (next as (previous: T | null) => T | null)(current.data) : next,
        }));
    }, []);

    return {
        data: snapshot.data,
        loading: snapshot.loading,
        initialLoading: snapshot.loading && snapshot.data === null,
        error: snapshot.error,
        forbidden: snapshot.forbidden,
        reload,
        setData,
    };
}

export function AdminPage({
    title,
    description,
    actions,
    children,
}: {
    title: string;
    description?: string;
    actions?: ReactNode;
    children: ReactNode;
}) {
    return (
        <div className="mx-auto flex w-full max-w-[1440px] flex-1 flex-col px-5 pb-12 md:px-10">
            <PageHeader title={title} description={description} actions={actions} />
            <div className="mt-4 flex min-w-0 flex-col gap-4">{children}</div>
        </div>
    );
}

export function AdminSection({
    title,
    description,
    actions,
    children,
    className,
}: {
    title: string;
    description?: string;
    actions?: ReactNode;
    children: ReactNode;
    className?: string;
}) {
    return (
        <section aria-label={title} className={cn("min-w-0 rounded-xl border border-border bg-surface p-4 md:p-5", className)}>
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                    <h2 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">{title}</h2>
                    {description ? <p className="mt-1 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">{description}</p> : null}
                </div>
                {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
            </div>
            <div className="mt-4 min-w-0">{children}</div>
        </section>
    );
}

export function AdminNotice({ notice, onClose }: { notice: AdminNoticePayload | null; onClose?: () => void }) {
    if (!notice) {
        return <p role="status" aria-live="polite" className="sr-only" />;
    }
    return (
        <Callout tone={notice.tone} onClose={onClose}>
            <span role="status" aria-live="polite" aria-atomic="true">
                {notice.text}
            </span>
        </Callout>
    );
}

export function AdminForbidden({
    title = "仅平台运营管理员可访问",
    description = "当前账号不具备平台运营管理员权限，无法查看或操作运营后台。",
}: {
    title?: string;
    description?: string;
}) {
    const navigate = useNavigate();
    return (
        <div className="flex flex-1 items-center justify-center px-5 py-16" role="alert">
            <section className="flex w-full max-w-lg flex-col items-center gap-3 rounded-xl border border-border bg-surface px-6 py-10 text-center">
                <span className="flex size-12 shrink-0 items-center justify-center rounded-full bg-surface-secondary text-status-error">
                    <ShieldAlert className="size-6" aria-hidden />
                </span>
                <h1 className="text-[var(--fs-heading-lg)] font-semibold leading-7 text-foreground">{title}</h1>
                <p className="max-w-md text-[var(--fs-body)] leading-[22px] text-muted-foreground">{description}</p>
                <Button type="primary" icon={<ArrowLeft className="size-4" />} onClick={() => navigate("/canvas")}>
                    返回工作台
                </Button>
            </section>
        </div>
    );
}

export function AdminStatusBadge({
    tone = "neutral",
    children,
    className,
    ...props
}: HTMLAttributes<HTMLSpanElement> & { tone?: StatusTone }) {
    const dotClass: Record<StatusTone, string> = {
        success: "bg-status-success",
        warning: "bg-status-warning",
        error: "bg-status-error",
        info: "bg-status-loading",
        neutral: "bg-muted-foreground",
    };
    const textClass = tone === "error" ? "text-status-error" : tone === "neutral" ? "text-muted-foreground" : "text-foreground";
    return (
        <span
            data-tone={tone}
            className={cn(
                "inline-flex items-center gap-1.5 whitespace-nowrap rounded-full border border-border bg-surface-secondary px-2 py-0.5 text-[var(--fs-caption)] font-medium leading-[18px]",
                textClass,
                className,
            )}
            {...props}
        >
            <span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", dotClass[tone])} />
            {children}
        </span>
    );
}

export function MarginBadge({ marginPct, free = false }: { marginPct: number; free?: boolean }) {
    const tone = evaluateMarginTone(marginPct, free);
    const color =
        tone === "negative"
            ? "var(--status-error)"
            : tone === "low"
              ? "color-mix(in srgb, var(--status-warning) 62%, var(--foreground))"
              : "var(--foreground)";
    return (
        <span
            data-margin-tone={tone}
            className="inline-flex items-center gap-1.5 whitespace-nowrap rounded-md border border-border bg-surface-secondary px-2 py-0.5 text-[var(--fs-caption)] font-medium leading-[18px] tabular-nums"
            style={{ color }}
        >
            {tone === "negative" || tone === "low" ? <TriangleAlert className="size-3.5 shrink-0" aria-hidden /> : null}
            <span>{formatPercent(marginPct)}</span>
            {tone === "negative" ? <span>负毛利</span> : tone === "low" ? <span>低毛利</span> : null}
        </span>
    );
}

export function AdminStatCard({
    label,
    value,
    detail,
    icon: Icon,
    tone = "neutral",
}: {
    label: string;
    value: ReactNode;
    detail?: ReactNode;
    icon?: LucideIcon;
    tone?: StatusTone;
}) {
    const iconClass: Record<StatusTone, string> = {
        success: "text-status-success",
        warning: "text-status-warning",
        error: "text-status-error",
        info: "text-status-loading",
        neutral: "text-muted-foreground",
    };
    return (
        <div data-tone={tone} className="min-w-0 rounded-xl border border-border bg-surface p-4">
            <div className="flex items-center justify-between gap-2">
                <p className="text-[var(--fs-caption)] font-medium leading-[18px] text-muted-foreground">{label}</p>
                {Icon ? (
                    <span className={cn("flex size-8 shrink-0 items-center justify-center rounded-lg bg-surface-secondary", iconClass[tone])}>
                        <Icon className="size-4" aria-hidden />
                    </span>
                ) : null}
            </div>
            <p className="mt-2 text-[20px] font-semibold leading-[28px] tabular-nums text-foreground">{value}</p>
            {detail ? <p className="mt-1 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">{detail}</p> : null}
        </div>
    );
}

export function AdminField({
    label,
    htmlFor,
    hint,
    error,
    children,
}: {
    label: ReactNode;
    htmlFor?: string;
    hint?: ReactNode;
    error?: string;
    children: ReactNode;
}) {
    return (
        <div className="flex min-w-0 flex-col gap-1.5">
            <label htmlFor={htmlFor} className="text-[var(--fs-caption)] font-medium leading-[18px] text-foreground">
                {label}
            </label>
            {children}
            {error ? (
                <p role="alert" className="text-[var(--fs-caption)] leading-[18px] text-status-error [overflow-wrap:anywhere]">
                    {error}
                </p>
            ) : hint ? (
                <div className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">{hint}</div>
            ) : null}
        </div>
    );
}

export function AdminPasswordField({
    value,
    onChange,
    label = "密码",
    ariaLabel = "密码",
    error,
    disabled = false,
}: {
    value: string;
    onChange: (next: string) => void;
    label?: string;
    ariaLabel?: string;
    error?: string;
    disabled?: boolean;
}) {
    const [copied, setCopied] = useState(false);
    useEffect(() => {
        setCopied(false);
    }, [value]);
    return (
        <AdminField label={label} error={error} hint="至少 12 位字符；生成后请复制并线下安全交付给用户。">
            <div className="flex flex-wrap items-start gap-2">
                <Input.Password
                    value={value}
                    onChange={(event) => onChange(event.target.value)}
                    autoComplete="new-password"
                    aria-label={ariaLabel}
                    disabled={disabled}
                    status={error ? "error" : undefined}
                    className="min-w-[200px] flex-1"
                />
                <Button icon={<RefreshCw className="size-4" />} disabled={disabled} onClick={() => onChange(generateStrongPassword(16))}>
                    一键生成 16 位强密码
                </Button>
                <Button
                    icon={<Copy className="size-4" />}
                    disabled={disabled || !value}
                    onClick={() => {
                        void copyTextToClipboard(value).then((ok) => setCopied(ok));
                    }}
                >
                    {copied ? "已复制" : "复制"}
                </Button>
            </div>
        </AdminField>
    );
}

export function AdminModal({
    open,
    title,
    onClose,
    onConfirm,
    confirmText = "确定",
    danger = false,
    busy = false,
    width = 520,
    children,
    footer,
}: {
    open: boolean;
    title: string;
    onClose: () => void;
    onConfirm?: () => void;
    confirmText?: string;
    danger?: boolean;
    busy?: boolean;
    width?: number;
    children: ReactNode;
    footer?: ReactNode;
}) {
    return (
        <AppModal
            open={open}
            title={title}
            width={width}
            destroyOnHidden
            onCancel={() => {
                if (!busy) onClose();
            }}
            maskClosable={!busy}
            keyboard={!busy}
            closable={!busy}
            footer={footer}
            okText={confirmText}
            cancelText="取消"
            onOk={onConfirm}
            confirmLoading={busy}
            okButtonProps={{ danger, disabled: busy }}
            cancelButtonProps={{ disabled: busy }}
        >
            <div className="flex flex-col gap-3">{children}</div>
        </AppModal>
    );
}

export type AdminColumn<T> = {
    key: string;
    header: ReactNode;
    cell: (row: T, index: number) => ReactNode;
    align?: "left" | "center" | "right";
    className?: string;
};

export function AdminTable<T>({
    caption,
    columns,
    rows,
    rowKey,
    loading = false,
    error = "",
    emptyTitle = "暂无数据",
    emptyDescription,
    emptyAction,
    onRowClick,
    rowClassName,
}: {
    caption: string;
    columns: Array<AdminColumn<T>>;
    rows: T[];
    rowKey: (row: T, index: number) => string;
    loading?: boolean;
    error?: string;
    emptyTitle?: string;
    emptyDescription?: string;
    emptyAction?: ReactNode;
    onRowClick?: (row: T) => void;
    rowClassName?: (row: T) => string;
}) {
    const alignClass = (align?: "left" | "center" | "right") =>
        align === "right" ? "text-right" : align === "center" ? "text-center" : "text-left";
    const hasRows = rows.length > 0;
    const handleRowClick = (row: T) => {
        onRowClick?.(row);
    };
    return (
        <div
            role="region"
            aria-label={caption}
            tabIndex={0}
            className="w-full overflow-x-auto rounded-lg border border-border focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
            <table className="w-full min-w-[720px] border-collapse text-left text-[var(--fs-body)] text-foreground">
                <caption className="sr-only">{caption}</caption>
                <thead>
                    <tr>
                        {columns.map((column) => (
                            <th
                                key={column.key}
                                scope="col"
                                className={cn(
                                    "whitespace-nowrap border-b border-border bg-surface-secondary px-3 py-2.5 text-[var(--fs-caption)] font-medium leading-[18px] text-muted-foreground",
                                    alignClass(column.align),
                                )}
                            >
                                {column.header}
                            </th>
                        ))}
                    </tr>
                </thead>
                <tbody>
                    {!hasRows ? (
                        <tr>
                            <td colSpan={columns.length} className="px-3 py-2">
                                {loading ? (
                                    <p className="py-8 text-center text-[var(--fs-caption)] text-muted-foreground">正在加载…</p>
                                ) : error ? (
                                    <p role="alert" className="py-8 text-center text-[var(--fs-caption)] text-status-error [overflow-wrap:anywhere]">
                                        {error}
                                    </p>
                                ) : (
                                    <EmptyState size="compact" title={emptyTitle} description={emptyDescription} action={emptyAction} />
                                )}
                            </td>
                        </tr>
                    ) : (
                        rows.map((row, index) => (
                            <tr
                                key={rowKey(row, index)}
                                tabIndex={onRowClick ? 0 : undefined}
                                onClick={
                                    onRowClick
                                        ? (event) => {
                                              const target = event.target as HTMLElement | null;
                                              if (target?.closest("button,a,input,textarea,select,label,[role='switch'],[data-row-action]")) return;
                                              handleRowClick(row);
                                          }
                                        : undefined
                                }
                                onKeyDown={
                                    onRowClick
                                        ? (event: KeyboardEvent<HTMLTableRowElement>) => {
                                              if (event.key !== "Enter" && event.key !== " ") return;
                                              const target = event.target as HTMLElement | null;
                                              if (target?.closest("button,a,input,textarea,select,label,[role='switch']")) return;
                                              event.preventDefault();
                                              handleRowClick(row);
                                          }
                                        : undefined
                                }
                                className={cn(
                                    "border-t border-border align-middle transition-colors hover:bg-surface-hover",
                                    onRowClick && "cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring",
                                    rowClassName?.(row),
                                )}
                            >
                                {columns.map((column) => (
                                    <td key={column.key} className={cn("px-3 py-2.5 align-middle", alignClass(column.align), column.className)}>
                                        {column.cell(row, index)}
                                    </td>
                                ))}
                            </tr>
                        ))
                    )}
                </tbody>
            </table>
        </div>
    );
}

export function AdminPagination({
    page,
    pageSize,
    total,
    onChange,
    label = "分页",
}: {
    page: number;
    pageSize: number;
    total: number;
    onChange: (page: number, pageSize: number) => void;
    label?: string;
}) {
    return (
        <div aria-label={label}>
            <PaginationBar current={page} pageSize={pageSize} total={total} onChange={onChange} itemLabel="条" />
        </div>
    );
}

export function AdminLoadingBlock({ label = "正在加载…" }: { label?: string }) {
    return <p className="py-10 text-center text-[var(--fs-caption)] text-muted-foreground">{label}</p>;
}

export function RequiredMark() {
    return (
        <span aria-hidden className="ml-0.5 text-status-error">
            *
        </span>
    );
}
