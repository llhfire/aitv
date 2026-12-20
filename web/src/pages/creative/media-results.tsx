import { useEffect, useMemo, useState, useRef } from "react";
import { Link } from "react-router";
import { Button } from "antd";
import { creativeMediaDetails } from "@/services/api/creative-library";
import { createCommerceProject, updateCommerceProject, renderCommerceVideos, type CommerceUpdateProjectPayload } from "@/services/api/creative-commerce";
import { saveMediaReview, type MediaReport } from "@/services/api/creative-media-tools";
import { errorMessageOf } from "@/services/api/creative-oneclick";
import { resourceFileUrl, resourceDownloadUrl } from "@/services/api/resources";
import { exportEDLAsSRT } from "./commerce-timeline-bridge";
import { collectCues, cutList, checkVideo, planFromText, type Cue } from "./media-analysis";
import { downloadTextFile, TOOLBOX_INPUT_CLASS as input, TOOLBOX_LINK_BUTTON_CLASS as link } from "./toolbox-panel-shared";

function ScriptDocument({ value }: { value: unknown }) {
    const text = useMemo(() => {
        const lines: string[] = [];
        function visit(item: unknown) {
            if (Array.isArray(item)) {
                for (const row of item) visit(row);
            } else if (item && typeof item === "object") {
                for (const field of Object.values(item)) visit(field);
            } else if (typeof item === "string" && item.trim()) lines.push(item.trim());
        }
        visit(value);
        return lines.join("\n");
    }, [value]);
    if (!text) return <p>未提取到可读正文，请展开完整分析数据。</p>;
    return (
        <section className="space-y-2">
            <h3 className="font-medium">剧本文本摘录</h3>
            <p className="whitespace-pre-wrap">
                {text.slice(0, 1600)}
                {text.length > 1600 ? "…" : ""}
            </p>
            <Button onClick={() => downloadTextFile("剧本文本.txt", text, "text/plain;charset=utf-8")}>下载完整文本</Button>
        </section>
    );
}

function MediaMetadata({ data }: { data: Record<string, unknown> }) {
    const labels: Record<string, string> = { duration: "时长（秒）", container: "容器", codec: "编码", width: "宽度", height: "高度", fps: "帧率", bitrate: "码率", size: "大小", dynamic_range: "动态范围", sample_rate: "采样率", channels: "声道数" };
    return (
        <div className="grid gap-3 sm:grid-cols-3">
            {Object.entries({ format_meta: "文件", video_stream_meta: "视频", audio_stream_meta: "音频" }).map(([key, title]) =>
                data[key] && typeof data[key] === "object" ? (
                    <section key={key} className="rounded-lg bg-surface-secondary p-3">
                        <h3 className="font-medium">{title}</h3>
                        <dl>
                            {Object.entries(data[key] as Record<string, unknown>).map(([k, v]) =>
                                labels[k] && v != null ? (
                                    <div className="flex flex-wrap justify-between gap-2" key={k}>
                                        <dt>{labels[k]}</dt>
                                        <dd>{String(v)}</dd>
                                    </div>
                                ) : null,
                            )}
                        </dl>
                    </section>
                ) : null,
            )}
        </div>
    );
}
function time(ms: number) {
    return (ms / 1000).toFixed(2) + " 秒";
}
function Player({ cue }: { cue: Cue }) {
    const [size, setSize] = useState([0, 0]);
    const box = cue.box;
    return (
        <div className="relative mx-auto w-fit max-w-full">
            <video
                controls
                playsInline
                preload="metadata"
                className="max-h-96 max-w-full"
                aria-label="原片定位回放"
                src={resourceFileUrl(cue.source) + "#t=" + cue.start / 1000 + "," + cue.end / 1000}
                onLoadedMetadata={(e) => setSize([e.currentTarget.videoWidth, e.currentTarget.videoHeight])}
            />
            {box && size[0] > 0 && size[1] > 0 && (
                <div
                    aria-hidden
                    className="pointer-events-none absolute border-2 border-primary"
                    style={{ left: (100 * box[0]) / size[0] + "%", top: (100 * box[1]) / size[1] + "%", width: (100 * (box[2] - box[0])) / size[0] + "%", height: (100 * (box[3] - box[1])) / size[1] + "%" }}
                />
            )}
        </div>
    );
}
function Review({ report, cues, seek, job, completed }: { job: string; completed: boolean; report: MediaReport; cues: Cue[]; seek: (c: Cue) => void }) {
    const [values, setValues] = useState(report.review?.values ?? report.input.values);
    const [notes, setNotes] = useState<Record<number, string>>(report.review?.notes ?? {});
    const [revision, setRevision] = useState(report.review?.revision ?? 0);
    const [saving, setSaving] = useState(false);
    const [info, setInfo] = useState("");
    const lock = useRef(false);
    async function persist() {
        if (lock.current) return;
        lock.current = true;
        setSaving(true);
        setInfo("");
        try {
            const saved = await saveMediaReview(job, { values, notes, revision });
            setRevision(saved.revision);
            setInfo("已保存到本次任务");
        } catch (e) {
            setInfo(errorMessageOf(e, "保存失败，请保留导出副本。"));
        } finally {
            setSaving(false);
            lock.current = false;
        }
    }
    const issues = useMemo(() => checkVideo(cues, values), [cues, values]);
    return (
        <section className="space-y-3">
            <h3 className="font-medium">待复查 {issues.length} 项</h3>
            <p className="text-[var(--fs-caption)] text-muted-foreground">按文字和时间匹配常见价格、赠品数量与关键词。不同规格、复杂优惠和未识别的语音需要人工核对。</p>
            <details>
                <summary className="cursor-pointer">调整核对要求（不重复识别）</summary>
                <p>更改要求会重新计算差异并清空本页备注，建议先导出报告。</p>
                {Object.entries({ price: "到手价", gift: "赠品数量", spoken: "口播必提词", visible: "画面必显词", avoid: "禁用词" }).map(([key, name]) => (
                    <div key={key}>
                        <label htmlFor={"review-" + key}>{name}</label>
                        <textarea
                            rows={1}
                            disabled={saving}
                            id={"review-" + key}
                            className={input}
                            value={values[key] ?? ""}
                            onChange={(e) => {
                                setValues({ ...values, [key]: e.target.value });
                                setNotes({});
                                setInfo("");
                            }}
                        />
                    </div>
                ))}
            </details>
            {issues.map(({ cue, message, other }, i) => (
                <div key={i} className="space-y-2 rounded-lg bg-surface-secondary p-3">
                    <p>{message}</p>
                    {cue && (
                        <button className={link} type="button" onClick={() => seek(cue)}>
                            {time(cue.start)} · 回看片段
                        </button>
                    )}
                    {cue && (
                        <p>
                            {cue.channel} · {cue.text}
                        </p>
                    )}
                    {other && (
                        <p>
                            {other.channel} · {other.text}
                        </p>
                    )}
                    <label htmlFor={"note-" + i} className="block text-[var(--fs-caption)]">
                        人工结论或忽略原因
                    </label>
                    <input
                        className={input}
                        disabled={saving}
                        maxLength={1000}
                        id={"note-" + i}
                        value={notes[i] ?? ""}
                        onChange={(e) => {
                            setInfo("");
                            setNotes({ ...notes, [i]: e.target.value });
                        }}
                    />
                </div>
            ))}
            <div className="flex flex-wrap gap-2">
                {completed && (
                    <Button loading={saving} onClick={() => void persist()}>
                        保存核对要求与备注
                    </Button>
                )}
                <Button onClick={() => downloadTextFile("成片核对.json", JSON.stringify({ job, revision, resources: report.input.resources, values, issues: issues.map((issue, i) => ({ ...issue, note: notes[i] })) }, null, 2), "application/json")}>
                    导出带备注的核对报告
                </Button>
            </div>
            <p role="status">{info}</p>
        </section>
    );
}

function EditCues({ report, cues, seek, save, busy }: { report: MediaReport; cues: Cue[]; seek: (c: Cue) => void; save: (patch: CommerceUpdateProjectPayload, render: boolean) => void; busy: boolean }) {
    const [selected, setSelected] = useState<number[]>([]);
    const [edits, setEdits] = useState<Record<number, string>>({});
    const [limit, setLimit] = useState(40);
    const action = report.input.action;
    const data = report.outputs[action]?.data;
    const duration = Math.round(Number(data?.duration ?? 0) * 1000);
    const audio = data?.audio_only === true;
    const subtitles = action === "video-ocr" || action === "asr-subtitles";
    const [replacement, setReplacement] = useState("");
    const [ratio, setRatio] = useState("9:16");
    const chosen = selected.map((i) => ({ ...cues[i], text: edits[i] ?? cues[i].text }));
    const build = (whole: boolean) => ({ ...cutList(whole ? chosen.map((c) => ({ ...c, source: replacement || c.source })) : chosen, whole, duration), aspectRatio: ratio });
    function transfer(whole: boolean) {
        const edl = build(whole);
        save({ edl, rawVideoIds: [...new Set(edl.items.map((v) => v.sourceResourceId))] }, true);
    }
    return (
        <section className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
                <h3 className="font-medium">
                    时间片段 · 已选 {selected.length} / {cues.length}
                </h3>
                <Button size="small" onClick={() => setSelected(selected.length === cues.length ? [] : cues.map((_, i) => i))}>
                    {selected.length === cues.length ? "取消全选" : "全选"}
                </Button>
            </div>
            <p className="text-[var(--fs-caption)] text-muted-foreground">按勾选顺序拼接。字幕导出保留原片时间，另存剪辑会按选中片段重排。</p>
            {Array.isArray(data?.storyline_highlights) &&
                data.storyline_highlights.map((v, i) => {
                    const indexes: unknown[] = Array.isArray(v?.highlight_clips_index) ? v.highlight_clips_index : [];
                    const group = indexes.map((index) => cues.findIndex((c) => c.index !== undefined && c.index === index)).filter((n) => n >= 0);
                    return (
                        <div key={i} className="flex flex-wrap items-center gap-2">
                            <span>
                                故事线 {i + 1} · {String(v?.highlight_summary ?? "")}
                            </span>
                            {group.length > 0 && group.length === indexes.length && (
                                <Button size="small" onClick={() => setSelected([...new Set(group)])}>
                                    选用这条故事线
                                </Button>
                            )}
                        </div>
                    );
                })}
            {cues.slice(0, limit).map((cue, i) => {
                const order = selected.indexOf(i);
                return (
                    <article key={i} className="space-y-2 border-b border-border pb-2">
                        <div className="flex flex-wrap items-center gap-2">
                            <input type="checkbox" id={"cue-" + i} checked={order >= 0} onChange={(e) => setSelected(e.target.checked ? [...selected, i] : selected.filter((n) => n !== i))} />
                            <label htmlFor={"cue-" + i}>
                                {order >= 0 ? "第 " + (order + 1) + " 段 · " : ""}
                                {cue.variant && "方案 " + cue.variant + " · "}
                                {cue.channel} {cue.score !== undefined && " · 精彩度 " + cue.score + "/5"} {cue.speaker && " · " + cue.speaker} {report.input.resources.length > 1 ? " · 第 " + (report.input.resources.indexOf(cue.source) + 1) + " 集" : ""}
                            </label>
                            <button type="button" className={link} onClick={() => seek(cue)}>
                                {time(cue.start)} – {time(cue.end)}
                            </button>
                            {order > 0 && (
                                <Button size="small" onClick={() => setSelected([i, ...selected.filter((n) => n !== i)])}>
                                    移到开头
                                </Button>
                            )}
                        </div>
                        {cue.channel === "片段" ? <p>{cue.text}</p> : <textarea rows={1} aria-label={"字幕 " + (i + 1)} className={input} value={edits[i] ?? cue.text} onChange={(e) => setEdits({ ...edits, [i]: e.target.value })} />}
                    </article>
                );
            })}
            {limit < cues.length && <Button onClick={() => setLimit(limit + 40)}>继续显示</Button>}
            <div className="flex flex-wrap items-center gap-2">
                {!audio && (
                    <>
                        <label htmlFor="edit-ratio">输出比例</label>
                        <select id="edit-ratio" value={ratio} onChange={(e) => setRatio(e.target.value)} className="rounded-md border border-border bg-surface p-2">
                            {["9:16", "16:9", "1:1"].map((v) => (
                                <option key={v}>{v}</option>
                            ))}
                        </select>
                        <Button disabled={!chosen.length || busy} onClick={() => transfer(false)}>
                            新建项目并拼接所选片段
                        </Button>
                    </>
                )}
                {subtitles && (
                    <Button disabled={!chosen.some((c) => c.text.trim())} onClick={() => downloadTextFile("校对字幕.srt", exportEDLAsSRT(build(true)), "application/x-subrip")}>
                        导出所选字幕
                    </Button>
                )}
            </div>
            {subtitles && !audio && duration > 0 && (
                <details>
                    <summary className="cursor-pointer">给整片重新加字幕</summary>
                    <p>默认使用原片。如已擦除字幕，可填入同一时长的干净副本素材 ID。</p>
                    <label htmlFor="subtitle-source">干净副本素材 ID（选填）</label>
                    <input id="subtitle-source" className={input} value={replacement} onChange={(e) => setReplacement(e.target.value.trim())} />
                    <Button disabled={!chosen.length || busy} onClick={() => transfer(true)}>
                        新建项目并渲染字幕版
                    </Button>
                </details>
            )}
        </section>
    );
}

export function MediaResults({ report, job, completed }: { report: MediaReport; job: string; completed: boolean }) {
    const { outputs, input: params } = report;
    const cues = useMemo(() => collectCues(report), [report]);
    const [cue, setCue] = useState<Cue>();
    const player = useRef<HTMLDivElement>(null);
    const action = params.action;
    const source = params.resources?.[0];
    const data = Object.values(outputs)[0]?.data;
    const [fileLimit, setFileLimit] = useState(20);
    const files = Object.values(outputs).flatMap((v) => v.files);
    const [draft, setText] = useState<string>();
    const text = draft ?? (Array.isArray(data?.contents) ? data.contents.join("\n") : "");
    const [busy, setBusy] = useState(false);
    const [message, setMessage] = useState("");
    const [project, setProject] = useState("");
    const gate = useRef(false);
    async function perform(fn: () => Promise<string>) {
        if (gate.current) return;
        gate.current = true;
        setBusy(true);
        setMessage("");
        try {
            setMessage(await fn());
        } catch (e) {
            setMessage(errorMessageOf(e));
        } finally {
            gate.current = false;
            setBusy(false);
        }
    }
    function save(patch: CommerceUpdateProjectPayload, render = false) {
        void perform(async () => {
            const p = await createCommerceProject({ title: render ? "视频剪辑" : "参考片拍摄稿" });
            setProject(p.id);
            await updateCommerceProject(p.id, patch);
            if (!render) return "已保存为新脚本方案";
            const result = await renderCommerceVideos(p.id);
            if (!result.outputs?.length) return "剪辑方案已保存，暂未取得成片。";
            return result.outputs.some((o) => !o.burnedSubs) && patch.edl?.subtitles.length ? "已生成视频，但当前渲染环境未烧录字幕。" : "成片已保存到新项目";
        });
    }
    function seek(c: Cue) {
        setCue(c);
    }
    useEffect(() => {
        if (cue) player.current?.scrollIntoView({ block: "center" });
    }, [cue]);
    if (!data) return null;
    return (
        <div className="space-y-4 break-words">
            {!completed && <p role="status">以下为已保存的部分结果。</p>}
            <div ref={player}>
                {cue &&
                    (data.audio_only === true ? (
                        <audio controls className="max-w-full" aria-label="原音定位回放" src={resourceFileUrl(cue.source) + "#t=" + cue.start / 1000 + "," + cue.end / 1000} />
                    ) : (
                        <Player key={cue.source + cue.start + "-" + cue.end} cue={cue} />
                    ))}
            </div>
            {action === "review" && <Review job={job} completed={completed} key={Object.keys(outputs).length} report={report} cues={cues} seek={seek} />}
            {action === "probe-video-metadata" && <MediaMetadata data={data} />}
            {!cues.length &&
                Array.isArray(data.storyline_highlights) &&
                data.storyline_highlights.map((v, i) => (
                    <p key={i}>
                        故事线 {i + 1} · {String(v?.highlight_summary ?? "")}
                    </p>
                ))}
            {action === "drama-script" && !!data.document && <ScriptDocument value={data.document} />}
            {typeof data.vq_score === "number" && <p className="text-[var(--fs-heading)]">画质得分 {data.vq_score} / 100</p>}
            {Array.isArray(data.watermark_contents) && (
                <p>
                    交付编号 ·{" "}
                    {data.watermark_contents
                        .map((v) => (typeof v === "object" ? v?.watermark_content : v))
                        .filter((v) => v != null)
                        .map(String)
                        .join("、") || "未检出"}
                </p>
            )}
            {typeof data.failed_count === "number" && data.failed_count > 0 && <p role="alert">部分生成失败，共 {data.failed_count} 条</p>}
            {Array.isArray(data.contents) && (
                <section className="space-y-2">
                    <label htmlFor="media-draft">分析与拍摄稿（每行一个镜头，可按「段落｜口播｜机位｜动作｜花字」填写，初始时长 5 秒）</label>
                    <textarea id="media-draft" className={input} rows={10} value={text} onChange={(e) => setText(e.target.value)} />
                    <Button disabled={!text.trim() || busy} onClick={() => save({ scriptPlan: planFromText(text), briefText: params.values.product ?? "" })}>
                        另存为带货脚本方案
                    </Button>
                </section>
            )}
            {files.slice(0, fileLimit).map((f, i) => (
                <article key={f.id + i} className="space-y-2">
                    {f.kind === "video" ? (
                        <video className="max-h-96 w-full" controls playsInline aria-label={"处理结果 " + (i + 1)} preload="none" src={resourceFileUrl(f.id)} />
                    ) : (
                        <img loading="lazy" alt={"提取图片 " + (i + 1)} src={resourceFileUrl(f.id)} className="max-h-80 max-w-full" />
                    )}
                    <div className="flex flex-wrap items-center gap-2">
                        <a className={link} href={resourceDownloadUrl(f.id)}>
                            下载结果 {i + 1}
                        </a>
                        {f.kind === "video" && source && (
                            <Button
                                disabled={busy}
                                onClick={() =>
                                    void perform(async () => {
                                        await creativeMediaDetails.addVersion(source, f.id);
                                        return "已关联原素材版本";
                                    })
                                }
                            >
                                关联为原片新版本
                            </Button>
                        )}
                        {f.kind === "video" && (
                            <Link className={link} to={"/studio/tools?media=review&source=" + encodeURIComponent(f.id)}>
                                核对成片
                            </Link>
                        )}
                        <span className="select-all text-[var(--fs-caption)]">素材 ID　{f.id}</span>
                    </div>
                </article>
            ))}
            {fileLimit < files.length && (
                <Button onClick={() => setFileLimit(fileLimit + 20)}>
                    继续显示文件（已显示 {fileLimit} / {files.length}）
                </Button>
            )}
            {cues.length > 0 && action !== "review" && <EditCues report={report} cues={cues} seek={seek} save={save} busy={busy} />}
            <p role="status">{busy ? "正在保存，请勿重复操作…" : message}</p>
            {project && (
                <Link className={link} to={"/studio/commerce/" + project}>
                    打开新项目
                </Link>
            )}
            <div className="flex flex-wrap gap-2">
                {action === "drama-script" && completed && data.can_recap === true && (
                    <Link className={link} to={"/studio/tools?media=drama-recap&script=" + job}>
                        用这个剧本制作解说
                    </Link>
                )}
                {source && action === "asr-subtitles" && !data.audio_only && cues.length > 0 && completed && (
                    <Link className={link} to={"/studio/tools?media=review&source=" + encodeURIComponent(source) + "&transcript=" + encodeURIComponent(job)}>
                        沿用口播核对成片
                    </Link>
                )}
                {source && ["video-ocr", "review"].includes(action) && (
                    <Link className={link} to={"/studio/tools?media=erase-video-subtitle-pro&source=" + source}>
                        擦除原字幕
                    </Link>
                )}
                {action === "assess-video-quality" && (
                    <Link className={link} to={"/studio/tools?media=enhance-video-fast&source=" + source}>
                        快速增强
                    </Link>
                )}
                {params.project && (
                    <Link className={link} to={"/studio/commerce/" + params.project}>
                        返回原项目
                    </Link>
                )}
                <Button onClick={() => downloadTextFile("处理结果.json", JSON.stringify(report, null, 2), "application/json")}>下载结果数据</Button>
            </div>
            <details open={!cues.length && !files.length && !text && !["review", "probe-video-metadata", "assess-video-quality", "extract-video-invisible-watermark", "drama-script"].includes(action)}>
                <summary className="cursor-pointer">完整分析数据</summary>
                <pre className="whitespace-pre-wrap [overflow-wrap:anywhere]">{JSON.stringify(outputs, null, 2)}</pre>
            </details>
        </div>
    );
}
