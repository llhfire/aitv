import type { ReactNode } from "react";
import { Link } from "react-router";

import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { Callout } from "@/components/ui/product/callout";

export function CreativeStudioShell({
    title,
    description,
    serviceReady,
    loading,
    notice,
    onDismissNotice,
    headerActions,
    listHref,
    stepsBar,
    left,
    right,
}: {
    title: string;
    description: string;
    serviceReady: boolean;
    loading: boolean;
    notice?: string;
    onDismissNotice?: () => void;
    headerActions?: ReactNode;
    listHref?: string;
    stepsBar?: ReactNode;
    left: ReactNode;
    right: ReactNode;
}) {
    return (
        <WorkspacePage>
            <PageHeader
                title={title}
                description={description}
                actions={
                    <div className="flex flex-wrap items-center gap-2">
                        {listHref ? (
                            <Link
                                to={listHref}
                                className="inline-flex items-center rounded-lg border border-border bg-surface px-3 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                            >
                                返回任务列表
                            </Link>
                        ) : null}
                        {headerActions}
                        <Link
                            to="/tasks"
                            className="inline-flex items-center rounded-lg border border-border bg-surface px-3 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                        >
                            前往任务中心
                        </Link>
                    </div>
                }
            />

            <div className="mt-4 space-y-4">
                {!loading && !serviceReady ? (
                    <Callout tone="warning" title="当前制作服务暂未就绪">
                        制作队列可能尚未启动，或运营后台尚未完成该制作流程所需的模型与阶段价格配置，暂时无法提交报价。页面会自动重新检查；你也可以先编辑草稿、稍后刷新或联系运营人员。
                    </Callout>
                ) : null}

                {notice ? (
                    <Callout tone="info" onClose={onDismissNotice}>
                        <span role="status" aria-live="polite">{notice}</span>
                    </Callout>
                ) : null}

                {stepsBar}

                <div className="grid grid-cols-1 items-start gap-6 xl:grid-cols-[minmax(0,1.25fr)_minmax(340px,0.85fr)]">
                    <div className="min-w-0 space-y-5">{left}</div>
                    <div className="min-w-0 xl:sticky xl:top-4">{right}</div>
                </div>
            </div>
        </WorkspacePage>
    );
}
