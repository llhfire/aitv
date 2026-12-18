import { Callout } from "@/components/ui/product/callout";
import { AppDrawer } from "@/components/ui/product/app-drawer";
import type { AdminTaskItem } from "@/services/api/creative-admin";

import { AdminNotice, AdminStatusBadge } from "./admin-shared";
import {
    formatDateTime,
    formatDurationSec,
    formatStageLabel,
    formatTaskSource,
    formatTaskStatus,
    taskOverdueTone,
    taskStatusTone,
} from "./admin-utils";

function Field({ label, children }: { label: string; children: React.ReactNode }) {
    return (
        <div className="flex min-w-0 flex-col gap-0.5">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="text-foreground [overflow-wrap:anywhere]">{children}</dd>
        </div>
    );
}

export function AdminTaskDiagnosticDrawer({ task, onClose }: { task: AdminTaskItem | null; onClose: () => void }) {
    if (!task) {
        return (
            <AppDrawer open={false} onClose={onClose} title="任务诊断" aria-label="任务诊断" destroyOnHidden>
                <AdminNotice notice={null} />
            </AppDrawer>
        );
    }
    const overdueTone = taskOverdueTone(task);
    return (
        <AppDrawer
            open
            onClose={onClose}
            size="min(560px, 100vw)"
            title="任务诊断"
            aria-label="任务诊断"
            destroyOnHidden
        >
            <div className="flex flex-col gap-4">
                <section aria-label="任务概览" className="rounded-xl border border-border bg-surface p-4">
                    <div className="flex flex-wrap items-center gap-2">
                        <AdminStatusBadge tone={taskStatusTone(task.status)}>{formatTaskStatus(task.status)}</AdminStatusBadge>
                        <AdminStatusBadge tone="neutral">{formatTaskSource(task.source)}</AdminStatusBadge>
                        {overdueTone !== "none" ? (
                            <AdminStatusBadge tone={overdueTone === "danger" ? "error" : "warning"}>
                                {overdueTone === "danger" ? "已超时" : "超时预警"}
                            </AdminStatusBadge>
                        ) : null}
                    </div>
                    <dl className="mt-3 grid grid-cols-1 gap-x-4 gap-y-2 text-[var(--fs-caption)] leading-[18px] sm:grid-cols-2">
                        <Field label="任务 ID">
                            <span className="font-mono">{task.id}</span>
                        </Field>
                        <Field label="来源">{formatTaskSource(task.source)}</Field>
                        <Field label="任务类型">
                            <span className="font-mono">{task.kind || "—"}</span>
                        </Field>
                        <Field label="业务阶段">{formatStageLabel(task.stage)}</Field>
                        <Field label="模型">
                            <span className="font-mono">{task.model || "—"}</span>
                        </Field>
                        <Field label="进度">
                            <span className="tabular-nums">{Math.max(0, Math.min(100, Math.round(task.progress)))}%</span>
                        </Field>
                        <Field label="已耗时">
                            <span className="tabular-nums">{formatDurationSec(task.durationSec)}</span>
                        </Field>
                        <Field label="用户 / 企业">
                            {task.username || task.userId || "—"}
                            {task.orgName ? ` · ${task.orgName}` : ""}
                        </Field>
                        <Field label="外部请求 ID">
                            <span className="font-mono">{task.externalId || "—"}</span>
                        </Field>
                        <Field label="创建时间">
                            <span className="tabular-nums">{formatDateTime(task.createdAt)}</span>
                        </Field>
                        <Field label="更新时间">
                            <span className="tabular-nums">{formatDateTime(task.updatedAt)}</span>
                        </Field>
                        <Field label="运维可用操作">
                            {[task.canRecover ? "续取" : "", task.canCancel ? "取消并退积分" : "", task.canRetry ? "重试" : ""]
                                .filter(Boolean)
                                .join(" / ") || "无"}
                        </Field>
                    </dl>
                </section>

                <section aria-label="完整报错信息" className="rounded-xl border border-border bg-surface p-4">
                    <h3 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">完整错误信息</h3>
                    {task.error ? (
                        <div className="mt-2">
                            <Callout tone="error">
                                <span className="whitespace-pre-wrap [overflow-wrap:anywhere]">{task.error}</span>
                            </Callout>
                        </div>
                    ) : (
                        <p className="mt-2 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">该任务暂无错误信息。</p>
                    )}
                </section>

                <section aria-label="任务元数据" className="rounded-xl border border-border bg-surface p-4">
                    <h3 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">元数据</h3>
                    <pre className="mt-2 max-h-64 overflow-auto rounded-lg border border-border bg-surface-secondary p-3 font-mono text-[var(--fs-caption)] leading-[18px] text-foreground [overflow-wrap:anywhere]">
                        {JSON.stringify(
                            {
                                id: task.id,
                                source: task.source,
                                kind: task.kind,
                                stage: task.stage,
                                status: task.status,
                                progress: task.progress,
                                durationSec: task.durationSec,
                                timedOut: task.timedOut,
                                userId: task.userId,
                                orgName: task.orgName || null,
                                model: task.model,
                                externalId: task.externalId || null,
                                canRecover: task.canRecover,
                                canCancel: task.canCancel,
                                canRetry: task.canRetry,
                            },
                            null,
                            2,
                        )}
                    </pre>
                </section>
            </div>
        </AppDrawer>
    );
}
