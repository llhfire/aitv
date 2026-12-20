import { Check, ChevronLeft, Loader2, Plus } from "lucide-react";
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router";

import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { useIsMobileViewport } from "@/hooks/use-media-query";
import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import { cn } from "@/lib/utils";
import type {
    CommerceCapabilities,
    CommerceProject,
    CommerceProjectSummary,
} from "@/services/api/creative-commerce";
import { CommerceCapabilityNotices } from "./commerce-capability-notices";
import { CommerceProjectList } from "./commerce-project-list";
import { CommerceStageAutoEdit } from "./commerce-stage-autoedit";
import { CommerceStageInput } from "./commerce-stage-input";
import { CommerceStageScript } from "./commerce-stage-script";
import { CommerceStageStoryboard } from "./commerce-stage-storyboard";
import { useStageRequest } from "./commerce-stage-hooks";
import {
    COMMERCE_INPUT_CLASS,
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    COMMERCE_STAGES,
    commerceErrorMessage,
    deriveCommerceStage,
    isAbortError,
    projectStatusLabel,
    stageCompletion,
    type CommerceStageId,
} from "./commerce-workbench-shared";
import {
    createCommerceProjectFromTitle,
    deleteCommerceProjectById,
    fetchCommerceProjectDetail,
    fetchCommerceProjectList,
    renameCommerceProject,
} from "./commerce-workbench-actions";
import { getCommerceCapabilities } from "@/services/api/creative-commerce";

const DANGER_BUTTON_CLASS =
    "inline-flex items-center justify-center gap-1.5 rounded-lg border border-status-error bg-status-error px-3.5 py-1.5 text-[var(--fs-caption)] font-medium text-primary-foreground transition-colors hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50";

function CommerceStageStepper({
    project,
    activeStage,
    onSelect,
    isMobile,
}: {
    project: CommerceProject;
    activeStage: CommerceStageId;
    onSelect: (stage: CommerceStageId) => void;
    isMobile: boolean;
}) {
    const completion = stageCompletion(project);
    const stages = isMobile ? COMMERCE_STAGES.filter((stage) => stage.id <= 3) : COMMERCE_STAGES;
    return (
        <ol
            className={cn(
                "mt-3 grid gap-2",
                isMobile ? "grid-cols-3" : "grid-cols-1 sm:grid-cols-2 lg:grid-cols-4",
            )}
            aria-label="带货项目四阶段"
        >
            {stages.map((stageDef) => {
                const active = stageDef.id === activeStage;
                const done = completion[stageDef.id];
                return (
                    <li key={stageDef.key}>
                        <button
                            type="button"
                            aria-current={active ? "step" : undefined}
                            aria-pressed={active}
                            title={stageDef.hint}
                            onClick={() => onSelect(stageDef.id)}
                            className={cn(
                                "flex w-full items-center gap-2.5 rounded-xl border p-3 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                                active ? "border-primary bg-primary/10" : "border-border bg-surface hover:bg-surface-hover",
                                isMobile && "flex-col items-start gap-1.5 p-2.5",
                            )}
                        >
                            <span
                                className={cn(
                                    "flex size-7 shrink-0 items-center justify-center rounded-full text-[var(--fs-caption)] font-semibold tabular-nums",
                                    active
                                        ? "bg-primary text-primary-foreground"
                                        : done
                                          ? "bg-primary/15 text-primary"
                                          : "bg-surface-secondary text-muted-foreground",
                                )}
                            >
                                {done && !active ? <Check className="size-3.5" aria-hidden /> : stageDef.id}
                            </span>
                            <span className="min-w-0">
                                <span
                                    className={cn(
                                        "block truncate text-[var(--fs-body)] font-medium",
                                        active || done ? "text-foreground" : "text-muted-foreground",
                                    )}
                                >
                                    {stageDef.label}
                                </span>
                                {!isMobile ? (
                                    <span className="block truncate text-[var(--fs-caption)] text-muted-foreground">
                                        {active ? stageDef.hint : done ? "已完成" : "待进行"}
                                    </span>
                                ) : null}
                            </span>
                        </button>
                    </li>
                );
            })}
        </ol>
    );
}

export default function CreativeCommercePage() {
    const { projectId = "" } = useParams<{ projectId?: string }>();
    const navigate = useNavigate();
    const { track } = useStageRequest();
    const isMobile = useIsMobileViewport();

    const [capabilities, setCapabilities] = useState<CommerceCapabilities | null>(null);

    const [projects, setProjects] = useState<CommerceProjectSummary[]>([]);
    const [listLoading, setListLoading] = useState(!projectId);
    const [listError, setListError] = useState("");

    const [createOpen, setCreateOpen] = useState(false);
    const [newTitle, setNewTitle] = useState("");
    const [creating, setCreating] = useState(false);
    const [createError, setCreateError] = useState("");

    const [deleteTarget, setDeleteTarget] = useState<CommerceProjectSummary | null>(null);
    const [deleting, setDeleting] = useState(false);
    const [deleteError, setDeleteError] = useState("");

    const [project, setProject] = useState<CommerceProject | null>(null);
    const [projectLoading, setProjectLoading] = useState(Boolean(projectId));
    const [projectError, setProjectError] = useState("");
    const [reloadToken, setReloadToken] = useState(0);
    const [activeStage, setActiveStage] = useState<CommerceStageId>(1);
    const [titleDraft, setTitleDraft] = useState("");
    const [renameBusy, setRenameBusy] = useState(false);
    const [notice, setNotice] = useState("");

    useEffect(() => {
        const controller = new AbortController();
        void getCommerceCapabilities(controller.signal)
            .then((caps) => {
                if (!controller.signal.aborted) setCapabilities(caps);
            })
            .catch(() => {
                if (!controller.signal.aborted) setCapabilities(null);
            });
        return () => controller.abort();
    }, []);

    const loadProjects = useCallback(async (signal?: AbortSignal) => {
        setListLoading(true);
        setListError("");
        try {
            const data = await fetchCommerceProjectList(signal);
            if (signal?.aborted) return;
            setProjects(Array.isArray(data.projects) ? data.projects : []);
        } catch (error) {
            if (isAbortError(error) || signal?.aborted) return;
            setListError(commerceErrorMessage(error, "项目列表加载失败，请稍后重试。"));
        } finally {
            if (!signal?.aborted) setListLoading(false);
        }
    }, []);

    useEffect(() => {
        if (projectId) {
            setListLoading(false);
            return;
        }
        const controller = new AbortController();
        void loadProjects(controller.signal);
        return () => controller.abort();
    }, [projectId, loadProjects]);

    useEffect(() => {
        if (!projectId) {
            setProject(null);
            setProjectError("");
            setProjectLoading(false);
            setTitleDraft("");
            setNotice("");
            return;
        }
        const controller = new AbortController();
        setProject(null);
        setProjectLoading(true);
        setProjectError("");
        setTitleDraft("");
        setNotice("");
        void fetchCommerceProjectDetail(projectId, controller.signal)
            .then((data) => {
                if (controller.signal.aborted) return;
                setProject(data);
                setTitleDraft(data.title ?? "");
                const derived = deriveCommerceStage(data);
                setActiveStage(isMobile && derived === 4 ? 3 : derived);
                setProjectLoading(false);
            })
            .catch((error) => {
                if (isAbortError(error) || controller.signal.aborted) return;
                setProjectError(commerceErrorMessage(error, "带货项目读取失败，请稍后重试。"));
                setProjectLoading(false);
            });
        return () => controller.abort();
    }, [projectId, reloadToken, isMobile]);

    useEffect(() => {
        if (isMobile && activeStage === 4) setActiveStage(3);
    }, [isMobile, activeStage]);

    const handleProjectChange = useCallback((updated: CommerceProject) => {
        setProject(updated);
    }, []);

    async function handleCreateProject(event: FormEvent) {
        event.preventDefault();
        if (creating) return;
        setCreating(true);
        setCreateError("");
        try {
            const result = await track((signal) => createCommerceProjectFromTitle(newTitle, signal));
            if (result.aborted) return;
            const created = result.value;
            const summary: CommerceProjectSummary = {
                id: created.id,
                title: created.title,
                status: created.status,
                productTitle: created.goods?.shortTitle || created.goods?.title || "",
                coverResourceId: created.goods?.importedImageResourceIds?.[0] || "",
                outputCount: created.outputs?.length ?? 0,
                updatedAt: created.updatedAt,
            };
            setProjects((prev) => [summary, ...prev.filter((item) => item.id !== created.id)]);
            setCreateOpen(false);
            setNewTitle("");
            navigate(`/studio/commerce/${encodeURIComponent(created.id)}`);
        } catch (error) {
            setCreateError(commerceErrorMessage(error, "新建带货项目失败，请稍后重试。"));
        } finally {
            setCreating(false);
        }
    }

    async function handleDeleteProject() {
        if (!deleteTarget || deleting) return;
        setDeleting(true);
        setDeleteError("");
        try {
            const result = await track((signal) => deleteCommerceProjectById(deleteTarget.id, signal));
            if (result.aborted) return;
            setProjects((prev) => prev.filter((item) => item.id !== deleteTarget.id));
            setDeleteTarget(null);
        } catch (error) {
            setDeleteError(commerceErrorMessage(error, "删除带货项目失败，请稍后重试。"));
        } finally {
            setDeleting(false);
        }
    }

    async function commitTitle() {
        if (!project || renameBusy) return;
        const nextTitle = titleDraft.trim();
        if (!nextTitle) {
            setTitleDraft(project.title);
            setNotice("项目名称不能为空，已恢复原项目名。");
            return;
        }
        if (nextTitle === project.title) {
            setTitleDraft(project.title);
            return;
        }
        setRenameBusy(true);
        setNotice("");
        try {
            const result = await track((signal) => renameCommerceProject(project.id, nextTitle, signal));
            if (result.aborted) return;
            setProject(result.value);
            setTitleDraft(result.value.title);
            setNotice("项目名称已更新。");
        } catch (error) {
            setTitleDraft(project.title);
            setNotice(commerceErrorMessage(error, "项目名称保存失败，请稍后重试。"));
        } finally {
            setRenameBusy(false);
        }
    }

    function openCreateModal() {
        setCreateError("");
        setCreateOpen(true);
    }

    function openDeleteModal(target: CommerceProjectSummary) {
        setDeleteError("");
        setDeleteTarget(target);
    }

    const titleDirty = Boolean(project && titleDraft.trim() !== project.title);

    return (
        <WorkspacePage>
            <PageHeader
                title="达人带货项目"
                description="从抖音选品与飞书 Brief 开始，四阶段完成多版本脚本、AI 钩子镜头编排、口播去气口对齐与一键成片交付。"
                leading={
                    projectId ? (
                        <Link
                            to="/studio/commerce"
                            className="inline-flex items-center gap-1 rounded-lg border border-border bg-surface px-2.5 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                        >
                            <ChevronLeft className="size-3.5" aria-hidden />
                            返回项目列表
                        </Link>
                    ) : undefined
                }
                actions={
                    projectId ? (
                        project ? (
                            <span className="rounded-md border border-primary/40 bg-primary/10 px-2 py-1 text-[var(--fs-caption)] font-medium text-primary">
                                {projectStatusLabel(project.status)}
                            </span>
                        ) : undefined
                    ) : (
                        <button type="button" onClick={openCreateModal} className={COMMERCE_PRIMARY_BUTTON_CLASS}>
                            <Plus className="size-3.5" aria-hidden />
                            新建带货项目
                        </button>
                    )
                }
            />

            <CommerceCapabilityNotices capabilities={capabilities} />

            {!projectId ? (
                <CommerceProjectList
                    projects={projects}
                    loading={listLoading}
                    error={listError}
                    onRetry={() => void loadProjects()}
                    onCreate={openCreateModal}
                    onDelete={openDeleteModal}
                />
            ) : projectLoading ? (
                <div role="status" className="mt-6 flex items-center gap-2 text-[var(--fs-body)] text-muted-foreground">
                    <Loader2 className="size-4 animate-spin" aria-hidden />
                    正在加载带货项目…
                </div>
            ) : projectError ? (
                <div className="mt-4">
                    <Callout
                        tone="error"
                        title="带货项目加载失败"
                        action={
                            <button type="button" onClick={() => setReloadToken((token) => token + 1)} className={COMMERCE_SECONDARY_BUTTON_CLASS}>
                                重新加载
                            </button>
                        }
                    >
                        {projectError}
                    </Callout>
                </div>
            ) : project ? (
                <div className="mt-4 space-y-4">
                    <section className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-surface p-3">
                        <label htmlFor="commerce-project-title" className="text-[var(--fs-caption)] font-medium text-muted-foreground">
                            项目名称
                        </label>
                        <input
                            id="commerce-project-title"
                            value={titleDraft}
                            onChange={(event) => setTitleDraft(event.target.value)}
                            onBlur={() => void commitTitle()}
                            onKeyDown={(event) => {
                                if (event.key === "Enter") {
                                    event.preventDefault();
                                    event.currentTarget.blur();
                                } else if (event.key === "Escape") {
                                    setTitleDraft(project.title);
                                    event.currentTarget.blur();
                                }
                            }}
                            disabled={renameBusy}
                            placeholder="输入带货项目名称"
                            className={`${COMMERCE_INPUT_CLASS} h-8 max-w-md min-w-48 flex-1 py-1 font-medium`}
                        />
                        {titleDirty ? (
                            <button
                                type="button"
                                onClick={() => void commitTitle()}
                                disabled={renameBusy}
                                className={COMMERCE_SECONDARY_BUTTON_CLASS}
                            >
                                {renameBusy ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}
                                保存名称
                            </button>
                        ) : null}
                        {renameBusy ? <span className="text-[var(--fs-caption)] text-muted-foreground">保存中…</span> : null}
                    </section>

                    {notice ? (
                        <Callout tone="info" onClose={() => setNotice("")}>
                            <span role="status" aria-live="polite">
                                {notice}
                            </span>
                        </Callout>
                    ) : null}

                    <section className="rounded-xl border border-border bg-surface p-3.5">
                        <h2 className="text-[var(--fs-body)] font-medium text-foreground">四阶段工作台</h2>
                        <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                            可随时点击步骤切换回看任意已完成或当前阶段。
                        </p>
                        <CommerceStageStepper project={project} activeStage={activeStage} onSelect={setActiveStage} isMobile={isMobile} />
                        {isMobile ? (
                            <Callout tone="info">
                                手机端支持第 1–3 阶段（选品建档、脚本生成、镜头编排）；第 4 阶段「口播上传与一键成片」请在电脑端打开进行剪辑。
                            </Callout>
                        ) : null}
                    </section>

                    {activeStage === 1 ? (
                        <CommerceStageInput
                            key={`${project.id}-input`}
                            project={project}
                            onProjectChange={handleProjectChange}
                            onNext={() => setActiveStage(2)}
                        />
                    ) : null}
                    {activeStage === 2 ? (
                        <CommerceStageScript
                            key={`${project.id}-script`}
                            project={project}
                            onProjectChange={handleProjectChange}
                            onNext={() => setActiveStage(3)}
                        />
                    ) : null}
                    {activeStage === 3 ? (
                        <CommerceStageStoryboard
                            key={`${project.id}-storyboard`}
                            project={project}
                            onProjectChange={handleProjectChange}
                            onNext={() => {
                                if (isMobile) {
                                    setNotice("第 4 阶段「口播上传与一键成片」请在电脑端打开进行剪辑。");
                                    return;
                                }
                                setActiveStage(4);
                            }}
                        />
                    ) : null}
                    {!isMobile && activeStage === 4 ? (
                        <CommerceStageAutoEdit
                            key={`${project.id}-autoedit`}
                            project={project}
                            onProjectChange={handleProjectChange}
                            capabilities={capabilities}
                        />
                    ) : null}
                </div>
            ) : null}

            <AppModal
                open={createOpen}
                title="新建带货项目"
                onCancel={() => {
                    if (!creating) {
                        setCreateOpen(false);
                        setCreateError("");
                    }
                }}
                maskClosable={!creating}
                closable={!creating}
                footer={
                    <div className="flex justify-end gap-2">
                        <button
                            type="button"
                            onClick={() => {
                                if (!creating) {
                                    setCreateOpen(false);
                                    setCreateError("");
                                }
                            }}
                            disabled={creating}
                            className={COMMERCE_SECONDARY_BUTTON_CLASS}
                        >
                            取消
                        </button>
                        <button
                            type="submit"
                            form="commerce-create-project-form"
                            disabled={creating}
                            className={COMMERCE_PRIMARY_BUTTON_CLASS}
                        >
                            {creating ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Plus className="size-3.5" aria-hidden />}
                            {creating ? "创建中…" : "创建并进入选品"}
                        </button>
                    </div>
                }
            >
                <form id="commerce-create-project-form" onSubmit={(event) => void handleCreateProject(event)} className="space-y-3">
                    <div>
                        <label htmlFor="commerce-new-title" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                            项目名称
                        </label>
                        <input
                            id="commerce-new-title"
                            value={newTitle}
                            onChange={(event) => setNewTitle(event.target.value)}
                            placeholder="例如：夏季控油粉底液带货"
                            className={COMMERCE_INPUT_CLASS}
                            disabled={creating}
                            autoFocus
                        />
                        <p className="mt-1 text-[var(--fs-caption)] text-muted-foreground">留空将自动命名为「未命名带货项目」。</p>
                    </div>
                    {createError ? (
                        <Callout tone="error">
                            <span role="alert">{createError}</span>
                        </Callout>
                    ) : null}
                </form>
            </AppModal>

            <AppModal
                open={Boolean(deleteTarget)}
                title="删除带货项目"
                onCancel={() => {
                    if (!deleting) {
                        setDeleteTarget(null);
                        setDeleteError("");
                    }
                }}
                maskClosable={!deleting}
                closable={!deleting}
                footer={
                    <div className="flex justify-end gap-2">
                        <button
                            type="button"
                            onClick={() => {
                                if (!deleting) {
                                    setDeleteTarget(null);
                                    setDeleteError("");
                                }
                            }}
                            disabled={deleting}
                            className={COMMERCE_SECONDARY_BUTTON_CLASS}
                        >
                            取消
                        </button>
                        <button type="button" onClick={() => void handleDeleteProject()} disabled={deleting} className={DANGER_BUTTON_CLASS}>
                            {deleting ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}
                            {deleting ? "删除中…" : "确认删除"}
                        </button>
                    </div>
                }
            >
                <div className="space-y-3">
                    <p className="text-[var(--fs-body)] leading-relaxed text-muted-foreground">
                        删除后项目档案、脚本矩阵、镜头编排、剪辑方案与成片记录将无法恢复，确定删除「
                        <span className="font-medium text-foreground">{deleteTarget?.title || "未命名带货项目"}</span>」吗？
                    </p>
                    {deleteError ? (
                        <Callout tone="error">
                            <span role="alert">{deleteError}</span>
                        </Callout>
                    ) : null}
                </div>
            </AppModal>
        </WorkspacePage>
    );
}
