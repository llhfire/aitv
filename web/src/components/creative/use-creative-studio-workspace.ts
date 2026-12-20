import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { listCreativeLibrary } from "@/services/api/creative-library";
import {
    errorMessageOf,
    getOneClickCapabilities,
    getOneClickJobDetail,
    getOneClickJobHistory,
    hideOneClickJob,
    isActiveOneClickStatus,
    listOneClickJobs,
    recoverOneClickJob,
    restoreOneClickJob,
    resumeOneClickJob,
    type OneClickJob,
    type OneClickJobDetail,
    type OneClickJobHistory,
    type OneClickKind,
    type ReplicaResume,
} from "@/services/api/creative-oneclick";
import { creativeWorkspaceIdentity, getWorkspaceBootstrap } from "@/services/api/workspace";
import { ONECLICK_ACTIVE_POLL_INTERVAL_MS } from "./creative-studio-constants";
import type { CreativeMediaResource } from "./creative-media-picker";

export function useCreativeStudioWorkspace(options: {
    filterKind?: OneClickKind;
    onJobCompleted?: (detail: OneClickJobDetail) => void;
}) {
    const { filterKind, onJobCompleted } = options;
    const [owner, setOwner] = useState("");
    const [loading, setLoading] = useState(true);
    const [available, setAvailable] = useState<Record<string, boolean>>({});
    const [jobs, setJobs] = useState<OneClickJob[]>([]);
    const [showHidden, setShowHidden] = useState(false);
    const [resources, setResources] = useState<CreativeMediaResource[]>([]);
    const [resourcePage, setResourcePage] = useState(1);
    const [hasNextResources, setHasNextResources] = useState(false);
    const [selectedJobId, setSelectedJobId] = useState("");
    const [detail, setDetail] = useState<OneClickJobDetail | null>(null);
    const [history, setHistory] = useState<OneClickJobHistory | null>(null);
    const [notice, setNotice] = useState("");
    const [actionBusy, setActionBusy] = useState(false);

    const currentJob = useRef("");
    const completedSeenRef = useRef<Set<string>>(new Set());
    const onJobCompletedRef = useRef(onJobCompleted);
    onJobCompletedRef.current = onJobCompleted;

    const visibleJobs = useMemo(
        () => (filterKind ? jobs.filter((job) => job.kind === filterKind) : jobs),
        [filterKind, jobs],
    );

    const loadResources = useCallback(async (page = 1, signal?: AbortSignal) => {
        const data = await listCreativeLibrary(page, signal);
        setResources((data.resources ?? []) as CreativeMediaResource[]);
        setResourcePage(page);
        setHasNextResources(data.hasNext === true);
    }, []);

    const detailRequest = useRef(0);
    const loadDetail = useCallback(async (jobId: string, signal?: AbortSignal) => {
        currentJob.current = jobId;
        const seq = ++detailRequest.current;
        setSelectedJobId(jobId);
        const [item, events] = await Promise.all([
            getOneClickJobDetail(jobId, signal),
            getOneClickJobHistory(jobId, signal),
        ]);
        if (seq === detailRequest.current && !signal?.aborted) {
            setDetail(item);
            setHistory(events);
        }
        return item;
    }, []);

    const loadJobs = useCallback(
        async (hidden = showHidden, signal?: AbortSignal) => {
            const list = await listOneClickJobs({ hidden, signal });
            setJobs(list);
            return list;
        },
        [showHidden],
    );

    useEffect(() => {
        const controller = new AbortController();
        setLoading(true);
        async function init() {
            try {
                const boot = await getWorkspaceBootstrap();
                const id = creativeWorkspaceIdentity(boot);
                if (!id) throw new Error("请先登录创意工作台");
                if (controller.signal.aborted) return;
                setOwner(id);
                const [caps, list] = await Promise.all([
                    getOneClickCapabilities(controller.signal),
                    listOneClickJobs({ hidden: false, signal: controller.signal }),
                    loadResources(1, controller.signal),
                ]);
                if (controller.signal.aborted) return;
                setAvailable(caps);
                setJobs(list);
                for (const item of list) {
                    if (item.status === "completed") completedSeenRef.current.add(item.id);
                }
                const scoped = filterKind ? list.filter((j) => j.kind === filterKind) : list;
                if (scoped[0]) {
                    await loadDetail(scoped[0].id, controller.signal);
                }
            } catch (error) {
                if (!controller.signal.aborted) setNotice(errorMessageOf(error));
            } finally {
                if (!controller.signal.aborted) setLoading(false);
            }
        }
        void init();
        return () => controller.abort();
    }, [filterKind, loadDetail, loadResources]);

    const serviceUnavailable = Boolean(filterKind && owner && !loading && !available[filterKind]);
    useEffect(() => {
        if (!serviceUnavailable) return;
        let cancelled = false;
        const refresh = () => {
            void getOneClickCapabilities()
                .then((caps) => {
                    if (!cancelled) setAvailable(caps);
                })
                .catch(() => {
                    // 服务重启或队列启动期间保持当前提示，等待下一次自动检查
                });
        };
        const timer = window.setInterval(refresh, 10000);
        const onFocus = () => refresh();
        const onVisibility = () => {
            if (document.visibilityState === "visible") refresh();
        };
        window.addEventListener("focus", onFocus);
        document.addEventListener("visibilitychange", onVisibility);
        return () => {
            cancelled = true;
            window.clearInterval(timer);
            window.removeEventListener("focus", onFocus);
            document.removeEventListener("visibilitychange", onVisibility);
        };
    }, [serviceUnavailable]);

    const hasActiveJob = useMemo(
        () => visibleJobs.some((job) => isActiveOneClickStatus(job.status)),
        [visibleJobs],
    );

    useEffect(() => {
        if (!owner || showHidden || !hasActiveJob) return;
        const timer = window.setInterval(() => {
            void (async () => {
                try {
                    const list = await listOneClickJobs({ hidden: false });
                    if (currentJob.current !== selectedJobId) return;
                    setJobs(list);
                    const scoped = filterKind ? list.filter((j) => j.kind === filterKind) : list;
                    for (const item of scoped) {
                        if (item.status === "completed" && !completedSeenRef.current.has(item.id)) {
                            completedSeenRef.current.add(item.id);
                            if (item.mode === "replica" && item.id !== selectedJobId) continue;
                            const completedDetail = await loadDetail(item.id);
                            onJobCompletedRef.current?.(completedDetail);
                        }
                    }
                    if (selectedJobId) {
                        const target = list.find((item) => item.id === selectedJobId);
                        if (target && (isActiveOneClickStatus(target.status) || (target.mode === "replica" && target.status === "failed"))) {
                            await loadDetail(selectedJobId);
                        }
                    }
                } catch {
                    // 轮询瞬态失败不打断用户当前编辑
                }
            })();
        }, ONECLICK_ACTIVE_POLL_INTERVAL_MS);
        return () => window.clearInterval(timer);
    }, [filterKind, hasActiveJob, loadDetail, owner, selectedJobId, showHidden]);

    const handleJobSubmitted = useCallback(
        async (job: OneClickJob) => {
            setShowHidden(false);
            await loadJobs(false);
            await loadDetail(job.id);
        },
        [loadDetail, loadJobs],
    );

    const refreshCurrent = useCallback(async () => {
        const id = currentJob.current;
        await Promise.all([loadJobs(), id ? loadDetail(id) : undefined]);
    }, [loadJobs, loadDetail]);

    const toggleHidden = useCallback(async () => {
        currentJob.current = "";
        ++detailRequest.current;
        const next = !showHidden;
        setShowHidden(next);
        setDetail(null);
        setHistory(null);
        setSelectedJobId("");
        try {
            const list = await loadJobs(next);
            const scoped = filterKind ? list.filter((j) => j.kind === filterKind) : list;
            if (scoped[0]) await loadDetail(scoped[0].id);
        } catch (error) {
            setNotice(errorMessageOf(error));
        }
    }, [filterKind, loadDetail, loadJobs, showHidden]);

    const runJobAction = useCallback(
        async (jobId: string, action: "recover" | "hide" | "restore" | "resume", options?: ReplicaResume) => {
            setActionBusy(true);
            try {
                if (action === "resume") {
                    await resumeOneClickJob(jobId, options);
                    setNotice(options && "replicaStep" in options ? "已提交镜头更新，请查看复核进度。" : "已按未完成步骤提交补跑，已完成分段不会重复扣费。");
                    await loadJobs(showHidden);
                    if (currentJob.current === jobId) await loadDetail(jobId);
                } else if (action === "recover") {
                    await recoverOneClickJob(jobId);
                    setNotice("已请求取回并继续处理，请关注任务进度。");
                    await loadJobs(showHidden);
                    if (currentJob.current === jobId) await loadDetail(jobId);
                } else if (action === "hide") {
                    await hideOneClickJob(jobId);
                    setNotice("任务已隐藏，可在“已隐藏任务”中恢复。");
                    currentJob.current = "";
                    ++detailRequest.current;
                    setDetail(null);
                    setHistory(null);
                    setSelectedJobId("");
                    await loadJobs(showHidden);
                } else {
                    await restoreOneClickJob(jobId);
                    setNotice("任务已恢复至任务列表。");
                    currentJob.current = "";
                    ++detailRequest.current;
                    setDetail(null);
                    setHistory(null);
                    setSelectedJobId("");
                    await loadJobs(showHidden);
                }
            } catch (error) {
                setNotice(errorMessageOf(error));
            } finally {
                setActionBusy(false);
            }
        },
        [loadDetail, loadJobs, showHidden],
    );

    return {
        owner,
        loading,
        available,
        jobs: visibleJobs,
        allJobs: jobs,
        showHidden,
        resources,
        resourcePage,
        hasNextResources,
        selectedJobId,
        detail,
        history,
        notice,
        setNotice,
        actionBusy,
        loadResources,
        refreshCurrent,
        loadJobs,
        loadDetail,
        handleJobSubmitted,
        toggleHidden,
        runJobAction,
    };
}
