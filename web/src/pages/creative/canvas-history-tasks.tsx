import { useEffect, useState } from "react";
import { Link } from "react-router";
import { http } from "@/services/api/request";
import { CanvasHistoryDetail } from "./canvas-history-detail";

type CanvasTask = { id: string; projectId: string; type: string; status: string; stage: string; error?: string; createdAt: string; updatedAt: string; startedAt?: string; completedAt?: string };
const statusLabels: Record<string, string> = { queued: "等待中", pending: "等待中", running: "处理中", succeeded: "已完成", completed: "已完成", failed: "失败", canceled: "已取消", cancelled: "已取消" };
const typeLabels: Record<string, string> = { canvas_video: "画布视频生成", canvas_image: "画布图片生成", canvas_audio: "画布音频生成", canvas_text: "画布文本生成" };
const time = (value?: string) => value && !Number.isNaN(Date.parse(value)) ? new Date(value).toLocaleString("zh-CN") : "—";
const elapsed = (start?: string, end?: string) => {
    if (!start || !end) return "";
    const ms = Date.parse(end) - Date.parse(start);
    return Number.isFinite(ms) && ms >= 0 ? ` · 用时 ${(ms / 1000).toFixed(1)} 秒` : "";
};

export function CanvasHistoryTasks() {
    const [tasks, setTasks] = useState<CanvasTask[]>([]);
    const [page, setPage] = useState(1);
    const [hasMore, setHasMore] = useState(false);
    const [error, setError] = useState("");
    const [revision, setRevision] = useState(0);
    useEffect(() => {
        const controller = new AbortController();
        setError("");
        http.get<{ tasks: CanvasTask[]; hasMore?: boolean }>("/creative-history/tasks", { params: { page, pageSize: 50 }, signal: controller.signal })
            .then((data) => { setTasks(data.tasks || []); setHasMore(data.hasMore === true); })
            .catch(() => { if (!controller.signal.aborted) { setTasks([]); setHasMore(false); setError("画布历史任务暂时无法读取，请重试。"); } });
        return () => controller.abort();
    }, [page, revision]);
    return <section className="rounded-xl border border-border bg-surface p-5" aria-labelledby="canvas-history-title">
        <div className="flex items-center justify-between gap-3"><h2 id="canvas-history-title" className="text-[var(--fs-body-lg)] font-semibold text-foreground">画布历史任务</h2><button type="button" className="rounded-lg border border-border bg-surface-secondary px-3 py-1.5 text-[var(--fs-caption)] font-medium text-foreground hover:bg-surface-hover" onClick={() => setRevision((n) => n + 1)}>刷新</button></div>
        <p className="mt-1.5 text-[var(--fs-caption)] text-muted-foreground">历史记录只读，展示已核验归属的画布任务。</p>
        {error ? <p role="status" aria-live="polite" className="mt-2 text-[var(--fs-caption)] text-status-error">{error}</p> : <p role="status" aria-live="polite" className="sr-only" />}
        <ul className="mt-4 space-y-2.5">{tasks.map((task) => <li key={task.id} className="rounded-xl border border-border bg-surface-secondary/40 p-3.5 text-[var(--fs-caption)] text-muted-foreground">
            <p className="text-[var(--fs-body)] font-medium text-foreground">{typeLabels[task.type] || "画布任务"} · {statusLabels[task.status] || "未知状态"}</p>
            {task.stage && <p className="mt-1">阶段：{task.stage}</p>}
            <p className="mt-1 tabular-nums">创建：{time(task.createdAt)} · 开始：{time(task.startedAt)} · 结束：{time(task.completedAt)}{elapsed(task.startedAt, task.completedAt)} · 更新：{time(task.updatedAt)}</p>
            {task.error && <p className="mt-1 text-status-error">错误：{task.error}</p>}
            {task.projectId && /^[A-Za-z0-9_-]{1,128}$/.test(task.projectId) && <Link className="mt-2 inline-block font-medium text-primary hover:underline" to={`/canvas/${encodeURIComponent(task.projectId)}`}>打开画布</Link>}
            <CanvasHistoryDetail taskId={task.id} />
        </li>)}{!tasks.length && !error && <li className="py-4 text-center text-[var(--fs-caption)] text-muted-foreground">暂无画布历史任务</li>}</ul>
        <nav aria-label="画布任务分页" className="mt-4 flex items-center gap-3 text-[var(--fs-caption)] text-muted-foreground"><button type="button" className="rounded border border-border bg-surface-secondary px-2.5 py-1 text-foreground disabled:opacity-40" disabled={page <= 1} onClick={() => setPage((n) => n - 1)}>上一页</button><span className="tabular-nums">第 {page} 页</span><button type="button" className="rounded border border-border bg-surface-secondary px-2.5 py-1 text-foreground disabled:opacity-40" disabled={!hasMore} onClick={() => setPage((n) => n + 1)}>下一页</button></nav>
    </section>;
}
