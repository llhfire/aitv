import { useEffect, useState } from "react";
import { Link } from "react-router";
import { videoResourceCanvasHandoffPath } from "@/lib/canvas/canvas-asset-handoff";
import { http } from "@/services/api/request";

type CanvasSummary = { id: string; title?: string; canvasTitle?: string };

export function CanvasTargetPicker({ resourceId }: { resourceId: string }) {
    const [open, setOpen] = useState(false);
    const [page, setPage] = useState(1);
    const [projects, setProjects] = useState<CanvasSummary[]>([]);
    const [hasMore, setHasMore] = useState(false);
    const [selected, setSelected] = useState("");
    const [error, setError] = useState("");
    useEffect(() => {
        if (!open) return;
        const controller = new AbortController();
        setError("");
        http.get<{ projects: CanvasSummary[]; hasMore?: boolean }>("/canvas-projects", { params: { page, pageSize: 50, sort: "updated" }, signal: controller.signal })
            .then((result) => { setProjects(result.projects || []); setHasMore(result.hasMore === true); })
            .catch(() => { if (!controller.signal.aborted) { setProjects([]); setHasMore(false); setError("画布列表读取失败，请重新展开重试。"); } });
        return () => controller.abort();
    }, [open, page]);
    const destination = videoResourceCanvasHandoffPath(resourceId, selected || undefined);
    return <details className="mt-3 rounded-lg border border-border bg-surface p-3" onToggle={(e) => setOpen(e.currentTarget.open)}>
        <summary className="cursor-pointer text-[var(--fs-caption)] font-medium text-primary hover:underline">送入画布编辑</summary>
        <div className="mt-3 space-y-2.5 text-[var(--fs-caption)] text-foreground">
            <label htmlFor={`canvas-target-${resourceId}`} className="block font-medium">选择目标画布</label>
            <select id={`canvas-target-${resourceId}`} className="w-full rounded-lg border border-input bg-background px-2.5 py-2 text-[var(--fs-body)] text-foreground" value={selected} onChange={(e) => setSelected(e.target.value)}>
                <option value="">新建画布</option>
                {selected && !projects.some((p) => p.id === selected) && <option value={selected}>已选画布（其他页）</option>}
                {projects.map((p) => <option key={p.id} value={p.id}>{p.canvasTitle || p.title || "未命名画布"}</option>)}
            </select>
            <nav aria-label="选择画布分页" className="flex items-center gap-3 text-muted-foreground">
                <button type="button" className="rounded border border-border bg-surface-secondary px-2 py-1 text-foreground disabled:opacity-40" disabled={page <= 1} onClick={() => setPage((n) => n - 1)}>上一页</button>
                <span className="tabular-nums">第 {page} 页</span>
                <button type="button" className="rounded border border-border bg-surface-secondary px-2 py-1 text-foreground disabled:opacity-40" disabled={!hasMore} onClick={() => setPage((n) => n + 1)}>下一页</button>
            </nav>
            {error ? <p role="status" aria-live="polite" className="text-status-error">{error}</p> : <p role="status" aria-live="polite" className="sr-only" />}
            <p className="text-muted-foreground">视频会作为新节点加入画布，原有内容会保留。</p>
            {destination ? <Link to={destination} className="inline-flex items-center rounded-lg bg-primary px-3 py-1.5 font-medium text-primary-foreground transition-opacity hover:opacity-90">打开画布</Link> : <p className="text-status-error">素材或画布标识无效，请刷新后重试。</p>}
        </div>
    </details>;
}
