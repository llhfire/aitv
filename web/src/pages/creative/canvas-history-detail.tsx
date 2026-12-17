import { useEffect, useState } from "react";

import { getCanvasHistoryDetail, type CanvasHistoryDetail } from "@/services/api/creative-history";
import { useUserStore } from "@/stores/use-user-store";

const levels: Record<string, string> = { info: "信息", warn: "警告", warning: "警告", error: "错误", debug: "调试" };
const time = (value: string) => value && !Number.isNaN(Date.parse(value)) ? new Date(value).toLocaleString("zh-CN") : "时间未知";

export function CanvasHistoryDetailContent({ data }: { data: CanvasHistoryDetail }) {
    return <>
        <p>错误详情：{data.error || "无"}</p>
        {data.errorCode && <p>错误码：{data.errorCode}</p>}
        <p>日志按记录时间排序；敏感内容已由服务端处理。</p>
        <ol className="space-y-2">{(data.logs || []).map((log) => <li key={log.id} className="rounded-lg border border-border bg-surface p-2.5 text-[var(--fs-caption)]">
            <p className="text-muted-foreground tabular-nums">{time(log.createdAt)} · {levels[(log.level || "").toLowerCase()] || "记录"}</p>
            <p className="mt-0.5 whitespace-pre-wrap break-words text-foreground">{log.message || "（无内容）"}</p>
        </li>)}{!data.logs?.length && <li className="text-muted-foreground">暂无日志</li>}</ol>
    </>;
}

export function CanvasHistoryDetail({ taskId }: { taskId: string }) {
    const owner = useUserStore((state) => state.user?.id || "");
    const [open, setOpen] = useState(false);
    const [data, setData] = useState<{ owner: string; taskId: string; value: CanvasHistoryDetail } | null>(null);
    const [failed, setFailed] = useState(false);
    const [revision, setRevision] = useState(0);

    useEffect(() => {
        setData(null); setFailed(false);
        if (!open || !owner) return;
        const controller = new AbortController();
        getCanvasHistoryDetail(taskId, controller.signal)
            .then((result) => { if (!controller.signal.aborted) setData({ owner, taskId, value: result }); })
            .catch(() => { if (!controller.signal.aborted) setFailed(true); });
        return () => controller.abort();
    }, [open, owner, taskId, revision]);

    const visible = data?.owner === owner && data.taskId === taskId ? data.value : null;
    return <details className="mt-2.5" onToggle={(event) => setOpen(event.currentTarget.open)}>
        <summary className="cursor-pointer font-medium text-primary hover:underline">查看错误和日志</summary>
        {open && <div className="mt-2 space-y-2">
            <p role="status" aria-live="polite" className="text-status-error">{failed ? "详情暂时无法读取，请重试。" : ""}</p>
            {failed && <button type="button" className="rounded border border-border bg-surface-secondary px-2 py-1 text-foreground" onClick={() => setRevision((n) => n + 1)}>重试</button>}
            {!visible && !failed && <p className="text-muted-foreground">正在读取详情…</p>}
            {visible && <CanvasHistoryDetailContent data={visible} />}
        </div>}
    </details>;
}
