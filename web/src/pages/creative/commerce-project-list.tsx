import { ChevronRight, Loader2, Plus, ShoppingBag, Trash2 } from "lucide-react";
import { Link } from "react-router";

import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { resourceThumbnailUrl } from "@/services/api/resources";
import type { CommerceProjectSummary } from "@/services/api/creative-commerce";
import {
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    formatDateTime,
    projectStatusLabel,
} from "./commerce-workbench-shared";

export type CommerceProjectListProps = {
    projects: CommerceProjectSummary[];
    loading: boolean;
    error: string;
    onRetry: () => void;
    onCreate: () => void;
    onDelete: (project: CommerceProjectSummary) => void;
};

function ProjectCard({
    project,
    onDelete,
}: {
    project: CommerceProjectSummary;
    onDelete: (project: CommerceProjectSummary) => void;
}) {
    const projectPath = `/studio/commerce/${encodeURIComponent(project.id)}`;
    const coverSrc = project.coverResourceId ? resourceThumbnailUrl(project.coverResourceId) : "";
    return (
        <article className="flex flex-col overflow-hidden rounded-xl border border-border bg-surface">
            <Link to={projectPath} className="block h-36 overflow-hidden bg-surface-secondary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" aria-label={`打开项目 ${project.title}`}>
                {coverSrc ? (
                    <img src={coverSrc} alt="" loading="lazy" decoding="async" className="h-full w-full object-cover" />
                ) : (
                    <span className="flex h-full w-full items-center justify-center">
                        <ShoppingBag className="size-8 text-muted-foreground" aria-hidden />
                    </span>
                )}
            </Link>
            <div className="flex flex-1 flex-col gap-2 p-3.5">
                <div className="min-w-0 space-y-0.5">
                    <Link
                        to={projectPath}
                        className="block truncate text-[var(--fs-body)] font-medium text-foreground hover:underline focus-visible:outline-none focus-visible:underline"
                        title={project.title}
                    >
                        {project.title || "未命名带货项目"}
                    </Link>
                    <p className="truncate text-[var(--fs-caption)] text-muted-foreground" title={project.productTitle || undefined}>
                        {project.productTitle?.trim() || "尚未解析商品"}
                    </p>
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                    <span className="rounded-md border border-primary/40 bg-primary/10 px-1.5 py-0.5 text-[var(--fs-caption)] font-medium text-primary">
                        {projectStatusLabel(project.status)}
                    </span>
                    <span className="rounded-md border border-border bg-surface-secondary px-1.5 py-0.5 text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                        成片 {project.outputCount} 条
                    </span>
                </div>
                <p className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">更新于 {formatDateTime(project.updatedAt)}</p>
                <div className="mt-auto flex items-center justify-between gap-2 pt-1">
                    <Link to={projectPath} className={`${COMMERCE_PRIMARY_BUTTON_CLASS} flex-1`}>
                        打开项目
                        <ChevronRight className="size-3.5" aria-hidden />
                    </Link>
                    <button
                        type="button"
                        onClick={() => onDelete(project)}
                        aria-label={`删除项目 ${project.title}`}
                        title="删除项目"
                        className="inline-flex size-8 shrink-0 items-center justify-center rounded-lg border border-border bg-surface text-status-error transition-colors hover:bg-surface-hover"
                    >
                        <Trash2 className="size-3.5" aria-hidden />
                    </button>
                </div>
            </div>
        </article>
    );
}

export function CommerceProjectList({ projects, loading, error, onRetry, onCreate, onDelete }: CommerceProjectListProps) {
    if (loading) {
        return (
            <div role="status" className="mt-6 flex items-center gap-2 text-[var(--fs-body)] text-muted-foreground">
                <Loader2 className="size-4 animate-spin" aria-hidden />
                正在加载带货项目…
            </div>
        );
    }

    if (error) {
        return (
            <div className="mt-4">
                <Callout
                    tone="error"
                    title="项目列表加载失败"
                    action={
                        <button type="button" onClick={onRetry} className={COMMERCE_SECONDARY_BUTTON_CLASS}>
                            重试
                        </button>
                    }
                >
                    {error}
                </Callout>
            </div>
        );
    }

    if (projects.length === 0) {
        return (
            <div className="mt-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
                <EmptyState
                    icon={ShoppingBag}
                    title="还没有带货项目"
                    description="新建一个带货项目，从抖音选品与飞书 Brief 开始，四阶段完成脚本、AI 钩子镜头与口播一键成片。"
                    action={
                        <button type="button" onClick={onCreate} className={COMMERCE_PRIMARY_BUTTON_CLASS}>
                            <Plus className="size-3.5" aria-hidden />
                            新建第一个带货项目
                        </button>
                    }
                />
            </div>
        );
    }

    return (
        <div className="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
            <button
                type="button"
                onClick={onCreate}
                className="flex min-h-56 flex-col items-center justify-center gap-2 rounded-xl border border-dashed border-border bg-surface p-4 text-[var(--fs-body)] font-medium text-muted-foreground transition-colors hover:border-primary hover:bg-surface-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            >
                <span className="flex size-10 items-center justify-center rounded-full bg-surface-secondary">
                    <Plus className="size-5" aria-hidden />
                </span>
                快速新建带货项目
            </button>
            {projects.map((project) => (
                <ProjectCard key={project.id} project={project} onDelete={onDelete} />
            ))}
        </div>
    );
}

export default CommerceProjectList;
