import { useEffect, useRef, useState } from "react";

import { formatVideoGenerationElapsed } from "@/lib/canvas/video-generation-timing";
import { canvasThemes } from "@/lib/canvas-theme";
import { listVideoNodeTasks, listVideoTaskHistory, type GenerationTask, type VideoHistoryRecord } from "@/services/api/task-center";
import { useActiveTheme } from "@/stores/canvas/use-canvas-theme-store";
import { formatDateTimeExact } from "./image-viewer/canvas-media-info-sidebar";

type Entry = VideoHistoryRecord & { taskId: string; elapsed: string | null; label: string };
const PAGE_SIZE = 20;
const statusNames: Record<string, string> = { queued: "排队中", running: "进行中", pending: "等待结果", succeeded: "成功", failed: "失败", cancelled: "已取消" };

async function taskEntries(task: GenerationTask, signal: AbortSignal): Promise<Entry[]> {
    const logs = await listVideoTaskHistory(task.id, signal);
    const records = new Map<string, VideoHistoryRecord>();
    for (const log of logs) if (log.videoHistory) records.set(log.videoHistory.kind === "generation" ? `generation-${log.videoHistory.run || 0}` : log.videoHistory.id, log.videoHistory);
    const saved = [...records.values()].filter((entry) => !(entry.kind === "generation" && (entry.run || 0) === (task.routeRun || 0) && (task.status === "failed" || task.status === "cancelled")));
    const legacy = logs.filter((log) => log.summary?.includes("人工查询上游视频任务失败") && !saved.some((item) => item.kind === "retrieve" && Math.abs(Date.parse(log.createdAt) - Date.parse(item.completedAt || item.startedAt || "")) < 5000))
        .map((log): VideoHistoryRecord => ({ id: `legacy-${log.id}`, kind: "retrieve", status: "failed", startedAt: log.createdAt, error: log.summary }));
    const latestSnapshot = [...logs].reverse().find((log) => log.videoHistory?.kind === "generation" && (log.videoHistory.run || 0) === (task.routeRun || 0) - 1);
    const current: VideoHistoryRecord = {
        id: `task-${task.id}`, kind: "generation", isRetry: Boolean(task.clientContext?.retry || latestSnapshot || (task.routeRun && task.routeRun > 1)), status: task.status,
        startedAt: latestSnapshot?.createdAt || (task.routeRun && task.routeRun > 1 ? task.startedAt : task.createdAt), completedAt: task.completedAt,
        error: task.failureDiagnostics?.summary || task.error,
    };
    return Promise.all([...saved, ...legacy, current].map(async (entry) => ({
        ...entry, taskId: task.id, label: entry.id.startsWith("legacy-") ? "原任务查询（旧记录）" : entry.kind === "retrieve" ? "尝试取回" : entry.isRetry ? "重新生成" : "视频生成",
        elapsed: entry.startedAt && entry.completedAt ? await formatVideoGenerationElapsed(entry.startedAt, entry.completedAt) : null,
    })));
}

export function VideoHistoryList({ projectId, nodeId, refreshKey }: { projectId: string; nodeId: string; refreshKey?: string }) {
    const theme = canvasThemes[useActiveTheme()];
    const [entries, setEntries] = useState<Entry[]>([]);
    const [page, setPage] = useState(0);
    const [hasMore, setHasMore] = useState(false);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState(false);
    const [retry, setRetry] = useState(0);
    const active = useRef<AbortController | null>(null);

    useEffect(() => {
        const controller = new AbortController();
        active.current = controller;
        setEntries([]); setPage(0); setHasMore(false); setError(false); setLoading(true);
        void loadPage(1, controller.signal).then(({ rows, more }) => {
            if (controller.signal.aborted) return;
            setEntries(rows); setPage(1); setHasMore(more);
        }).catch(() => { if (!controller.signal.aborted) setError(true); })
            .finally(() => { if (!controller.signal.aborted) setLoading(false); });
        return () => controller.abort();
        // The request is scoped to the current node and its observed task revision.
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [projectId, nodeId, refreshKey, retry]);

    async function loadPage(nextPage: number, signal: AbortSignal) {
        const tasks = await listVideoNodeTasks(projectId, nodeId, nextPage, signal);
        const groups = await Promise.all(tasks.map((task) => taskEntries(task, signal)));
        return { rows: groups.flat(), more: tasks.length === PAGE_SIZE };
    }
    async function loadMore() {
        const controller = active.current;
        if (!controller || loading) return;
        setLoading(true); setError(false);
        try {
            const result = await loadPage(page + 1, controller.signal);
            if (controller.signal.aborted) return;
            setEntries((current) => Array.from(new Map([...current, ...result.rows].map((entry) => [`${entry.taskId}:${entry.id}`, entry])).values()));
            setPage((current) => current + 1); setHasMore(result.more);
        } catch { if (!controller.signal.aborted) setError(true); }
        finally { if (!controller.signal.aborted) setLoading(false); }
    }

    const ordered = [...entries].sort((a, b) => (Date.parse(b.startedAt || "") || 0) - (Date.parse(a.startedAt || "") || 0));
    return (
        <section aria-label="视频历史记录" className="space-y-2" data-testid="video-history-list">
            <h3 className="text-sm font-medium">历史记录</h3>
            {loading && !entries.length ? <p>正在读取历史记录…</p> : null}
            {!loading && !error && !entries.length ? <p>暂无可关联的历史记录</p> : null}
            <ol className="space-y-2">
                {ordered.map((entry) => (
                    <li key={`${entry.taskId}:${entry.id}`} className="rounded-md border p-2" style={{ borderColor: theme.toolbar.border }}>
                        <details>
                            <summary className="cursor-pointer text-sm font-medium">{entry.label} · {statusNames[entry.status] || entry.status} · {formatDateTimeExact(entry.startedAt)}</summary>
                            <dl className="mt-2 space-y-1 text-sm" style={{ color: theme.node.label }}>
                                <div><dt className="inline">{entry.id.startsWith("legacy-") ? "记录时间：" : "开始时间："}</dt><dd className="inline">{formatDateTimeExact(entry.startedAt)}</dd></div>
                                <div><dt className="inline">结束时间：</dt><dd className="inline">{formatDateTimeExact(entry.completedAt)}</dd></div>
                                <div><dt className="inline">耗时：</dt><dd className="inline">{entry.elapsed || "未记录"}</dd></div>
                                {entry.error ? <div><dt>错误信息：</dt><dd className="whitespace-pre-wrap break-words" style={{ color: theme.node.text, overflowWrap: "anywhere" }}>{entry.error}</dd></div> : null}
                            </dl>
                        </details>
                    </li>
                ))}
            </ol>
            {error ? <p role="status">历史记录读取失败，请重试。</p> : null}
            {error && page === 0 ? <button type="button" className="min-h-8 underline" onClick={() => setRetry((value) => value + 1)}>重新读取</button> : null}
            {(hasMore || (error && page > 0)) ? <button type="button" className="min-h-8 underline" disabled={loading} onClick={() => void loadMore()}>{loading ? "正在读取…" : error ? "重试读取" : "加载更多"}</button> : null}
        </section>
    );
}
