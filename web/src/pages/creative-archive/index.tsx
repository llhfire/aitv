import { useEffect, useState } from "react";
import { Link } from "react-router";

import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { getCreativeArchive, type ArchiveMedia, type CreativeArchive } from "@/services/api/creative-archive";

function FileLink({ file }: { file: ArchiveMedia }) {
    return <a href={`/legacy/media/${encodeURIComponent(file.id)}`} target="_blank" rel="noreferrer" className="text-primary underline">{file.name || "查看素材"}</a>;
}

export default function CreativeArchivePage() {
    const [archive, setArchive] = useState<CreativeArchive | null>(null);
    const [error, setError] = useState("");
    const [revision, setRevision] = useState(0);
    useEffect(() => {
        const controller = new AbortController();
        setError(""); setArchive(null);
        getCreativeArchive(controller.signal).then(setArchive).catch(() => { if (!controller.signal.aborted) setError("旧作品暂时无法读取，请稍后重试。"); });
        return () => controller.abort();
    }, [revision]);
    return <WorkspacePage>
        <PageHeader title="旧作品" description="查看迁入的历史作品及其素材，原始记录会保留。" />
        {error ? <div role="alert" className="mt-4"><p>{error}</p><button type="button" className="mt-2 rounded border px-3 py-1" onClick={() => setRevision((value) => value + 1)}>重试</button></div> : null}
        {!archive && !error ? <p className="mt-4">正在读取旧作品…</p> : null}
        {archive && <>
            <section className="mt-5" aria-labelledby="archive-works-title"><h2 id="archive-works-title" className="text-lg font-semibold">历史作品</h2>
                {archive.works?.length ? <ul className="mt-3 grid grid-cols-[repeat(auto-fill,minmax(260px,1fr))] gap-4">{archive.works.map((work, index) => <li key={`${work.title}-${index}`} className="rounded-lg border bg-surface p-4"><h3 className="font-medium">{work.title}</h3><p className="mt-2 text-sm text-foreground/60">{work.type} · {work.status}</p>{work.files?.length ? <ul className="mt-3 space-y-1 text-sm">{work.files.map((file) => <li key={file.id}><FileLink file={file} /></li>)}</ul> : <p className="mt-3 text-sm text-foreground/60">原记录未关联可查看的素材。</p>}</li>)}</ul> : <p className="mt-3">暂无历史作品。</p>}
            </section>
            <section className="mt-8" aria-labelledby="archive-media-title"><h2 id="archive-media-title" className="text-lg font-semibold">旧素材</h2>{archive.media?.length ? <ul className="mt-3 grid grid-cols-[repeat(auto-fill,minmax(220px,1fr))] gap-2 text-sm">{archive.media.map((file, index) => <li key={`${file.id}-${index}`} className="rounded border p-3"><FileLink file={file} /></li>)}</ul> : <p className="mt-3">暂无旧素材。</p>}</section>
            <section className="mt-8" aria-labelledby="archive-canvas-title"><h2 id="archive-canvas-title" className="text-lg font-semibold">旧画布</h2><p className="mt-2 text-sm">已归档 {archive.canvases} 个旧画布记录。已迁入的画布可在画布工作区查看。</p><Link to="/canvas" className="mt-2 inline-block text-primary underline">进入画布</Link></section>
        </>}
    </WorkspacePage>;
}
