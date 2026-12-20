import { useEffect, useId, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { CreativeMediaPicker } from "@/components/creative/creative-media-picker";
import { ONECLICK_STATUS_LABELS } from "@/components/creative/creative-studio-constants";
import { getCommerceProject, listCommerceProjects } from "@/services/api/creative-commerce";
import { getMediaCatalog, type MediaCatalog, type MediaField, type MediaTool } from "@/services/api/creative-media-tools";
import { confirmOneClickQuote, createOneClickQuote, getOneClickJobDetail, listOneClickJobs, errorMessageOf, isActiveOneClickStatus, type OneClickQuoteBundle } from "@/services/api/creative-oneclick";
import { TOOLBOX_INPUT_CLASS as input, TOOLBOX_FIELD_LABEL_CLASS as label, type ToolboxPanelProps } from "./toolbox-panel-shared";
import { MediaResults } from "./media-results";

const labels: Record<string, string> = {
    sy_black: "思源黑体",
    pm_zhengdao: "庞门正道标题体",
    Detailed: "全部画面文字",
    Subtitle: "字幕",
    Text: "文本",
    Economy: "经济",
    Balanced: "均衡",
    Quality: "高质量",
    speech: "说话",
    singing: "歌唱",
    TimeInterval: "定时",
    SceneChange: "场景变化",
    SpecifiedTime: "指定时间",
    SpecifiedFrames: "首帧 0 或尾帧 -1",
    Mixed: "混剪",
    Sequential: "顺剪",
    text: "屏显",
    narrate: "旁白",
    Miniseries: "短剧",
    Game: "小游戏",
    "zh-CN": "中文",
    "en-US": "英语",
    mosaic: "马赛克",
    blur: "模糊",
    medium: "中",
    low: "低",
    high: "高",
    normal: "正常",
    standard: "标准",
    professional: "专业",
    hd: "清晰",
    natural: "自然",
    green: "绿",
    white: "白",
    black: "黑",
};
function Option({ field: f, value, change }: { field: MediaField; value: string; change: (v: string) => void }) {
    const id = useId();
    const name = (
        <label className={label} htmlFor={id}>
            {f.label}
            {f.required ? "（必填）" : ""}
        </label>
    );
    if (f.kind === "checkbox")
        return (
            <div className="flex items-center gap-2">
                <input id={id} type="checkbox" checked={value === "true"} onChange={(e) => change(String(e.target.checked))} />
                {name}
            </div>
        );
    const props = { id, value, className: input, required: f.required };
    return (
        <div className={f.kind === "text" ? "sm:col-span-2" : ""}>
            {name}
            {f.options ? (
                <select {...props} onChange={(e) => change(e.target.value)}>
                    {f.options.map((v) => (
                        <option key={v} value={v}>
                            {labels[v] ?? v}
                        </option>
                    ))}
                </select>
            ) : f.kind === "number" ? (
                <input {...props} type="number" min={f.min} max={f.max} onChange={(e) => change(e.target.value)} />
            ) : (
                <textarea {...props} rows={["gift", "price", "watermark_content", "points"].includes(f.key) ? 1 : 3} onChange={(e) => change(e.target.value)} />
            )}
        </div>
    );
}

export function MediaToolsPanel(props: ToolboxPanelProps) {
    const [params, setParams] = useSearchParams();
    const job = params.get("job") || "";
    const catalog = useQuery({ queryKey: ["creative-media-catalog"], queryFn: ({ signal }) => getMediaCatalog(signal), retry: false, gcTime: 0 });
    const detail = useQuery({
        queryKey: ["creative-media-job", job],
        queryFn: ({ signal }) => getOneClickJobDetail(job, signal),
        enabled: !!job,
        refetchOnWindowFocus: false,
        retry: false,
        gcTime: 0,
        refetchInterval: (q) => (isActiveOneClickStatus(q.state.data?.job.status) ? 5000 : false),
    });
    if (catalog.isError)
        return (
            <p role="alert">
                视频工具服务不可用。<Button onClick={() => void catalog.refetch()}>重新加载</Button>
            </p>
        );
    if (!catalog.data) return <p role="status">正在读取视频工具…</p>;
    const c = catalog.data;
    const report = detail.data?.result?.media;
    const tool = c.tools.find((t) => t.id === (report?.input.action || params.get("media"))) ?? c.tools[0];
    if (!tool) return <p role="alert">未读取到可用工具。</p>;
    const groups = [...new Set(c.tools.map((t) => t.group))];
    function choose(media: string) {
        setParams({ media, ...(params.get("source") ? { source: params.get("source")! } : {}), ...(params.get("project") ? { project: params.get("project")! } : {}) });
    }
    return (
        <div className="grid items-start gap-4 lg:grid-cols-[minmax(12rem,15rem)_minmax(0,1fr)]">
            <div className="min-w-0 lg:hidden">
                <label htmlFor="video-action" className={label}>
                    视频处理方式
                </label>
                <select id="video-action" className={input} value={tool.id} onChange={(e) => choose(e.target.value)}>
                    {groups.map((group) => (
                        <optgroup key={group} label={group}>
                            {c.tools
                                .filter((t) => t.group === group)
                                .map((t) => (
                                    <option key={t.id} value={t.id}>
                                        {t.label}
                                    </option>
                                ))}
                        </optgroup>
                    ))}
                </select>
            </div>
            <nav aria-label="视频处理方式" className="hidden lg:block space-y-3 rounded-xl border border-border bg-surface p-3">
                {groups.map((group) => (
                    <div key={group}>
                        <h3 className="mb-1 px-2 text-[var(--fs-caption)] text-muted-foreground">{group}</h3>
                        <div className="flex flex-wrap gap-1 lg:flex-col">
                            {c.tools
                                .filter((t) => t.group === group)
                                .map((t) => (
                                    <button
                                        key={t.id}
                                        type="button"
                                        aria-pressed={tool.id === t.id}
                                        className="rounded-md px-2 py-1.5 text-left text-[var(--fs-body)] text-foreground hover:bg-surface-hover aria-pressed:bg-surface-secondary aria-pressed:font-medium"
                                        onClick={() => choose(t.id)}
                                    >
                                        {t.label}
                                    </button>
                                ))}
                        </div>
                    </div>
                ))}
            </nav>
            <section className="min-w-0 space-y-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h2 className="text-[var(--fs-heading)] font-semibold">{job && !report ? "视频处理任务" : tool.label}</h2>
                    <Link className="text-primary underline" to="/tasks">
                        任务中心
                    </Link>
                </div>
                {job ? (
                    <>
                        {detail.isError ? (
                            <p role="alert">
                                任务读取失败。<Button onClick={() => void detail.refetch()}>重新读取</Button>
                            </p>
                        ) : (
                            <p role="status">
                                {ONECLICK_STATUS_LABELS[detail.data?.job.status ?? ""] ?? "正在读取任务…"} {detail.data?.job.error}
                            </p>
                        )}
                        {report && <MediaResults key={job} report={report} job={job} completed={detail.data?.job.status === "completed"} />}
                        <Button onClick={() => setParams({ media: tool.id, ...(report?.input.resources?.[0] ? { source: report.input.resources[0] } : {}), ...(report?.input.project ? { project: report.input.project } : {}) })}>新建同类任务</Button>
                    </>
                ) : (
                    <MediaForm {...props} tool={tool} catalog={c} />
                )}
            </section>
        </div>
    );
}

function MediaForm({ tool, catalog, ...props }: ToolboxPanelProps & { tool: MediaTool; catalog: MediaCatalog }) {
    const [params, setParams] = useSearchParams();
    const id = useId();
    const source = params.get("source");
    const [ids, setIds] = useState<string[]>(source && tool.max ? [source] : []);
    const [kind, setKind] = useState<"video" | "audio">("video");
    const [script, setScript] = useState(params.get("script") || "");
    const [project, setProject] = useState(params.get("project") || "");
    const [values, setValues] = useState<Record<string, string>>({});
    const [quote, setQuote] = useState<OneClickQuoteBundle>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const gate = useRef(false);
    const active = useRef(true);
    const [draft, setDraft] = useState("");
    const [hint, setHint] = useState("");
    useEffect(() => {
        active.current = true;
        return () => {
            active.current = false;
        };
    }, []);
    const business = tool.id === "review" || tool.id === "adapt";
    const projects = useQuery({ queryKey: ["media-business"], queryFn: ({ signal }) => listCommerceProjects(signal), enabled: business, gcTime: 0 });
    const selected = useQuery({ queryKey: ["media-project", project], queryFn: ({ signal }) => getCommerceProject(project, signal), enabled: business && !!project, gcTime: 0 });
    const scripts = useQuery({ queryKey: ["media-scripts"], queryFn: ({ signal }) => listOneClickJobs({ signal }), enabled: tool.max === 0, gcTime: 0 });
    const profile = selected.data?.profile;
    const defaults: Record<string, string> = { avoid: profile?.avoidWords?.join("\n") ?? "", product: [profile?.productName, ...(profile?.coreSellingPoints ?? []), profile?.promoMechanism, selected.data?.briefText].filter(Boolean).join("\n") };
    const effective = Object.fromEntries((tool.fields ?? []).map((f) => [f.key, values[f.key] ?? defaults[f.key] ?? f.default]));
    const transcriptJob = tool.id === "review" && source && ids[0] === source ? params.get("transcript") || undefined : undefined;
    const cost = catalog.prices[transcriptJob ? "video-ocr" : tool.id];
    const unavailable = !catalog.online ? "视频处理服务未启动" : !catalog.configured ? "运营尚未配置视频处理接口" : cost === undefined ? "此项尚未启用或未定价" : "";
    async function submit() {
        if (gate.current) return;
        gate.current = true;
        setBusy(true);
        setError("");
        try {
            if (!quote) {
                const offer = await createOneClickQuote("mediakit", { action: tool.id, transcriptJob, resources: ids, values: effective, scriptJob: tool.max === 0 ? script : undefined, project: business ? project : undefined });
                if (active.current) setQuote(offer);
            } else {
                const response = await confirmOneClickQuote(quote.quote.id);
                if (active.current) setParams({ media: tool.id, job: response.job.id });
            }
        } catch (e) {
            if (active.current) setError(errorMessageOf(e, quote ? "提交未确认，请在任务中心核对后再操作。" : "无法报价，请检查素材、参数和服务配置。"));
        } finally {
            gate.current = false;
            if (active.current) setBusy(false);
        }
    }
    return (
        <form
            aria-label={tool.label}
            className="space-y-4"
            onSubmit={(e) => {
                e.preventDefault();
                if (!quote) void submit();
            }}
        >
            <p className="text-[var(--fs-body)] text-muted-foreground">{tool.hint}</p>
            {transcriptJob && <p role="status">沿用该原片的口播转写，本次仅计画面文字识别费用。换片后会重新转写。</p>}
            {unavailable && (
                <p role="status" className="rounded-lg bg-surface-secondary p-3">
                    {unavailable}，可以先查看参数。
                </p>
            )}
            <fieldset disabled={busy || !!quote} className="min-w-0 space-y-4">
                {business && (
                    <div>
                        <label htmlFor={id} className={label}>
                            使用带货项目要求
                        </label>
                        <select
                            id={id}
                            className={input}
                            value={project}
                            onChange={(e) => {
                                setProject(e.target.value);
                                setValues({});
                            }}
                        >
                            <option value="">手动填写</option>
                            {projects.data?.projects.map((p) => (
                                <option key={p.id} value={p.id}>
                                    {p.title}
                                </option>
                            ))}
                        </select>
                        {(projects.isError || selected.isError) && <p role="alert">无法读取项目，请重试或选择手动填写。</p>}
                        {profile && (
                            <p className="mt-2 whitespace-pre-wrap break-words text-[var(--fs-body)]">
                                {profile.productName}　{profile.promoMechanism}
                            </p>
                        )}
                    </div>
                )}
                {tool.max === 0 ? (
                    <div>
                        <label htmlFor={id + "script"} className={label}>
                            已还原的剧本
                        </label>
                        <select id={id + "script"} value={script} onChange={(e) => setScript(e.target.value)} className={input} required>
                            <option value="">请选择剧本</option>
                            {scripts.data
                                ?.filter((j) => j.kind === "mediakit" && j.stage === "drama-script" && j.status === "completed")
                                .map((j) => (
                                    <option key={j.id} value={j.id}>
                                        {new Date(j.createdAt).toLocaleString()}
                                    </option>
                                ))}
                        </select>
                        {scripts.isError && <p role="alert">剧本列表读取失败</p>}
                        <Link to="/studio/tools?media=drama-script" className="text-primary underline">
                            先还原剧本
                        </Link>
                    </div>
                ) : (
                    <>
                        {tool.id === "asr-subtitles" && (
                            <Button
                                htmlType="button"
                                disabled={busy || !!quote}
                                onClick={() => {
                                    setKind(kind === "video" ? "audio" : "video");
                                    setIds([]);
                                }}
                            >
                                切换为{kind === "video" ? "音频" : "视频"}
                            </Button>
                        )}
                        <CreativeMediaPicker
                            mediaKind={kind}
                            label={kind === "audio" ? "选择音频" : tool.max > 1 ? "按顺序选择视频" : "选择视频"}
                            maxSelect={tool.max}
                            selectedIds={ids}
                            onChange={setIds}
                            resources={props.resources}
                            page={props.resourcePage ?? 1}
                            hasNext={!!props.hasNextResources}
                            onPageChange={(p) => props.onResourcePageChange?.(p)}
                            onUploaded={() => props.onRefreshResources()}
                            disabled={busy || !!quote}
                        />
                    </>
                )}
                {!!tool.fields?.length && (
                    <details>
                        <summary className="cursor-pointer">导入助手方案</summary>
                        <label htmlFor={id + "draft"} className={label}>
                            粘贴当前工具的草稿 JSON，仅替换下方参数
                        </label>
                        <textarea
                            id={id + "draft"}
                            rows={3}
                            value={draft}
                            className={input}
                            onChange={(e) => {
                                setDraft(e.target.value);
                                setHint("");
                            }}
                        />
                        <Button
                            htmlType="button"
                            onClick={() => {
                                try {
                                    const parsed = JSON.parse(draft);
                                    const obj = parsed.draft ?? parsed;
                                    if (
                                        obj.action !== tool.id ||
                                        !obj.values ||
                                        typeof obj.values !== "object" ||
                                        Array.isArray(obj.values) ||
                                        Object.entries(obj.values).some(([k, v]) => typeof v !== "string" || !tool.fields?.some((f) => f.key === k && (!f.options || f.options.includes(v))))
                                    )
                                        throw new Error();
                                    setValues(obj.values);
                                    setDraft("");
                                    setHint("已填入方案，请核对参数和选中的素材。");
                                } catch {
                                    setHint("无法导入，请检查工具名称和草稿字段。");
                                }
                            }}
                        >
                            应用到表单
                        </Button>
                        <p role="status">{hint}</p>
                    </details>
                )}
                <div className="grid min-w-0 gap-3 sm:grid-cols-2">
                    {tool.fields
                        ?.filter((f) => {
                            if (f.key === "subtitle_config.font_type") return effective["subtitle_config.disable_subtitle"] !== "true";
                            if (f.key === "background_color") return effective.format === "MP4";
                            if (f.key === "time_interval") return effective.snapshot_type === "TimeInterval";
                            if (f.key === "points") return effective.snapshot_type?.startsWith("Specified");
                            return true;
                        })
                        .map((f) => (
                            <Option key={f.key} field={f} value={effective[f.key]} change={(v) => setValues((prev) => ({ ...prev, [f.key]: v }))} />
                        ))}
                </div>
            </fieldset>
            {error && <p role="alert">{error}</p>}
            <div className="flex flex-wrap items-center gap-3 border-t border-border pt-4">
                {quote ? (
                    <>
                        <div role="status" className="w-full">
                            本次共 {quote.quote.total} 积分。确认后将所选素材和必要参数发送至云端处理。
                            {quote.lines.map((line) => (
                                <p key={line.name}>
                                    {catalog.tools.find((t) => t.id === line.name)?.label} · {line.price} 积分
                                </p>
                            ))}
                        </div>
                        <Button type="primary" htmlType="button" loading={busy} onClick={() => void submit()}>
                            确认并开始
                        </Button>
                        <Button
                            disabled={busy}
                            onClick={() => {
                                setQuote(undefined);
                                setError("");
                            }}
                        >
                            返回修改
                        </Button>
                    </>
                ) : (
                    <>
                        <Button type="primary" htmlType="submit" loading={busy} disabled={!!unavailable || (!!project && business && !selected.data) || (tool.max ? !ids.length : !script)}>
                            查看报价
                        </Button>
                        {!unavailable && <span className="text-[var(--fs-caption)] text-muted-foreground">预计 {cost} 积分，确认前不扣费</span>}
                    </>
                )}
            </div>
        </form>
    );
}
