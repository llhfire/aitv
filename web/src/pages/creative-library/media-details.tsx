import { useState, type FormEvent } from "react";
import { Link } from "react-router";

import { creativeMediaDetails, type MediaLineage } from "@/services/api/creative-library";
import type { RemoteResource } from "@/services/api/resources";

export function MediaDetails({ item, candidates }: { item: RemoteResource; candidates: RemoteResource[] }) {
    const [tags, setTags] = useState<string[]>([]);
    const [data, setData] = useState<MediaLineage | null>(null);
    const [tag, setTag] = useState("");
    const [version, setVersion] = useState("");
    const [message, setMessage] = useState("");
    const [busy, setBusy] = useState(false);
    const id = item.id;
    async function refresh() {
        const [tagResult, lineage] = await Promise.all([creativeMediaDetails.tags(id), creativeMediaDetails.lineage(id)]);
        setTags(tagResult.tags || []); setData(lineage);
    }
    async function update(operation: () => Promise<unknown>, success: string) {
        if (busy) return;
        setBusy(true); setMessage("");
        try {
            await operation(); setMessage(success);
            try { await refresh(); } catch { setMessage(`${success} 详情刷新失败，请重新展开。`); }
        } catch { setMessage("操作未能确认，请重新展开并核对后重试。"); }
        finally { setBusy(false); }
    }
    function submitTag(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const value = tag.trim();
        if (value) void update(async () => { await creativeMediaDetails.updateTag(id, "add", value); setTag(""); }, "标签已添加。");
    }
    function submitVersion(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const value = version.trim();
        if (value) void update(async () => { await creativeMediaDetails.addVersion(id, value); setVersion(""); }, "版本已关联。");
    }
    return <details className="border-t px-3 py-2" onToggle={(event) => { if (event.currentTarget.open) { setMessage(""); void refresh().catch(() => { setData(null); setMessage("素材详情读取失败，请重新展开重试。"); }); } }}>
        <summary className="cursor-pointer text-sm">标签、版本与引用</summary>
        {item.kind==="video" && <Link className="text-primary underline" to={"/studio/tools?media=review&source="+encodeURIComponent(id)}>视频处理与核对</Link>}
        <p className="mt-2 break-all text-xs text-foreground/60">素材 ID：{id}</p>
        <p role="status" aria-live="polite" className="text-sm">{message}</p>
        <h3 className="mt-3 text-sm font-medium">标签</h3>
        <ul>{tags.map((value) => <li key={value} className="inline-flex items-center gap-1 text-xs"><span>{value}</span><button type="button" disabled={busy} aria-label={`移除标签 ${value}`} onClick={() => void update(() => creativeMediaDetails.updateTag(id, "remove", value), "标签已移除。")}>×</button></li>)}</ul>
        <form onSubmit={submitTag} aria-label="添加素材标签"><label htmlFor={`tag-${id}`} className="block text-xs">添加标签（最多 32 字）</label><div className="flex gap-1"><input id={`tag-${id}`} value={tag} onChange={(e) => setTag(e.target.value)} maxLength={32} required className="min-w-0 flex-1 rounded border px-2" /><button type="submit" disabled={busy} className="rounded border px-2">添加</button></div></form>
        {data && <>
            <h3 className="mt-3 text-sm font-medium">版本记录</h3>
            <ul className="text-xs">{(data.versions || []).map((v) => <li key={v.resourceId}>版本 {v.sequence} · <a href={`/api/resources/${encodeURIComponent(v.resourceId)}/file`} target="_blank" rel="noreferrer">查看文件</a></li>)}{(data.lineage.versions || []).map((v) => <li key={`${v.resourceId}-${v.version}`}>{v.title} · 版本 {v.version} · <a href={`/api/resources/${encodeURIComponent(v.resourceId)}/file`} target="_blank" rel="noreferrer">查看文件</a></li>)}{!data.versions?.length && !data.lineage.versions?.length && <li>暂无版本</li>}</ul>
            <form onSubmit={submitVersion} aria-label="关联素材版本"><label htmlFor={`version-${id}`} className="block text-xs">关联同类型素材 ID</label><input id={`version-${id}`} list={`version-options-${id}`} value={version} onChange={(e) => setVersion(e.target.value)} required className="w-full rounded border px-2 text-xs" /><datalist id={`version-options-${id}`}>{candidates.filter((v) => v.id !== id && v.kind === item.kind).map((v) => <option key={v.id} value={v.id}>{new Date(v.createdAt).toLocaleString("zh-CN")}</option>)}</datalist><button type="submit" disabled={busy} className="mt-1 rounded border px-2 text-xs">关联新版本</button></form>
            <h3 className="mt-3 text-sm font-medium">画布与项目引用</h3>
            <ul className="text-xs">{(data.lineage.current || []).map((v) => <li key={`c-${v.canvasId}`}>画布 · <Link to={`/canvas/${encodeURIComponent(v.canvasId)}`}>{v.canvasTitle || "未命名画布"}</Link></li>)}{(data.lineage.history || []).map((v) => <li key={`h-${v.snapshotId}`}>画布历史 · {v.canvasTitle} · 版本 {v.revision}</li>)}{(data.lineage.projects || []).map((v) => <li key={`p-${v.projectId}`}>项目 · {v.projectName}</li>)}{!data.lineage.current?.length && !data.lineage.history?.length && !data.lineage.projects?.length && <li>暂无引用</li>}</ul>
        </>}
    </details>;
}
