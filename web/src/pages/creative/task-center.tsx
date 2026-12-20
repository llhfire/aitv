import { useMemo, useState } from "react";
import { Link } from "react-router";

import { CreativeJobStatusPanel } from "@/components/creative/creative-job-status-panel";
import { CORE_STUDIOS, ONECLICK_KIND_NAMES } from "@/components/creative/creative-studio-constants";
import { useCreativeStudioWorkspace } from "@/components/creative/use-creative-studio-workspace";
import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";
import { cn } from "@/lib/utils";
import { errorMessageOf, type OneClickKind } from "@/services/api/creative-oneclick";
import { CanvasHistoryTasks } from "./canvas-history-tasks";

type TaskTab = "oneclick" | "canvas";

export default function CreativeTaskCenterPage() {
    const [tab, setTab] = useState<TaskTab>("oneclick");
    const [kindFilter, setKindFilter] = useState<OneClickKind | "all">("all");
    const workspace = useCreativeStudioWorkspace({});

    const filteredJobs = useMemo(
        () => (kindFilter === "all" ? workspace.jobs : workspace.jobs.filter((job) => job.kind === kindFilter)),
        [kindFilter, workspace.jobs],
    );

    const filterOptions: Array<{ value: OneClickKind | "all"; label: string }> = [
        { value: "all", label: "全部类型" },
        { value: "mediakit", label: ONECLICK_KIND_NAMES.mediakit },
        { value: "marketing-studio", label: ONECLICK_KIND_NAMES["marketing-studio"] },
        { value: "drama-studio", label: ONECLICK_KIND_NAMES["drama-studio"] },
        { value: "ad-skit", label: ONECLICK_KIND_NAMES["ad-skit"] },
        { value: "ad-reference", label: ONECLICK_KIND_NAMES["ad-reference"] },
        { value: "voice-only", label: ONECLICK_KIND_NAMES["voice-only"] },
    ];

    return (
        <WorkspacePage>
            <PageHeader
                title="任务中心"
                description="统一查看创作任务进度、阶段耗时、成片交付与画布历史记录。"
                actions={
                    <div className="flex flex-wrap items-center gap-2">
                        {CORE_STUDIOS.map((studio) => (
                            <Link
                                key={studio.kind}
                                to={studio.path}
                                className="inline-flex items-center rounded-lg border border-border bg-surface px-2.5 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover"
                            >
                                {studio.shortTitle}
                            </Link>
                        ))}
                    </div>
                }
            />

            <div className="mt-4 space-y-4">
                {workspace.notice ? (
                    <Callout tone="info" onClose={() => workspace.setNotice("")}>
                        <span role="status" aria-live="polite">{workspace.notice}</span>
                    </Callout>
                ) : null}

                <div className="flex flex-wrap items-center justify-between gap-3">
                    <SegmentedControl<TaskTab>
                        value={tab}
                        onChange={setTab}
                        ariaLabel="任务类型"
                        options={[
                            { value: "oneclick", label: "一键创作任务" },
                            { value: "canvas", label: "画布历史任务" },
                        ]}
                    />

                    {tab === "oneclick" ? (
                        <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="按制作方式筛选">
                            {filterOptions.map((option) => (
                                <button
                                    key={option.value}
                                    type="button"
                                    aria-pressed={kindFilter === option.value}
                                    onClick={() => setKindFilter(option.value)}
                                    className={cn(
                                        "rounded-lg border px-2.5 py-1 text-[var(--fs-caption)] font-medium transition-colors",
                                        kindFilter === option.value
                                            ? "border-primary bg-primary/10 text-primary"
                                            : "border-border bg-surface text-muted-foreground hover:bg-surface-hover hover:text-foreground",
                                    )}
                                >
                                    {option.label}
                                </button>
                            ))}
                        </div>
                    ) : null}
                </div>

                {tab === "oneclick" ? (
                    <CreativeJobStatusPanel
                        title="一键创作任务"
                        jobs={filteredJobs}
                        selectedJobId={workspace.selectedJobId}
                        detail={workspace.detail}
                        history={workspace.history}
                        showHidden={workspace.showHidden}
                        busy={workspace.actionBusy}
                        showKindLabel
                        onSelectJob={(jobId) => void workspace.loadDetail(jobId).catch((e) => workspace.setNotice(errorMessageOf(e)))}
                        onRefresh={() => void workspace.refreshCurrent().catch((e) => workspace.setNotice(errorMessageOf(e)))}
                        onToggleHidden={() => void workspace.toggleHidden()}
                        onRecover={(jobId) => void workspace.runJobAction(jobId, "recover")}
                        onHide={(jobId) => void workspace.runJobAction(jobId, "hide")}
                        onRestore={(jobId) => void workspace.runJobAction(jobId, "restore")}
                        onResume={(jobId, options) => void workspace.runJobAction(jobId, "resume", options)}
                    />
                ) : (
                    <CanvasHistoryTasks />
                )}
            </div>
        </WorkspacePage>
    );
}
