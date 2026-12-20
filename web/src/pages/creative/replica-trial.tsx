import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { useState } from "react";
import { useNavigate } from "react-router";

import { CreativeQuoteModal, useCreativeQuoteFlow } from "@/components/creative/creative-quote-modal";
import { errorMessageOf, type ReplicaShot, type TrialSettings } from "@/services/api/creative-oneclick";
import { creativeWorkspaceIdentity, getWorkspaceBootstrap } from "@/services/api/workspace";

const defaultSettings: TrialSettings = { mode: "reference", keyframes: 2, note: "", captions: true };
type Selection = Partial<Record<number, TrialSettings>>;

export function trialTargets(shots: ReplicaShot[]) {
    if (shots.some((shot) => shot.sourceIndex)) return [];
    return shots.filter((shot): shot is ReplicaShot & { index: number } => shot.kind === "video" && !!shot.index);
}

export function trialRequest(sourceJobId: string, shots: ReplicaShot[], selected: Selection) {
    const chosen = trialTargets(shots).flatMap(({ index }) => {
        const settings = selected[index];
        if (!settings) return [];
        return [{
            index, mode: settings.mode, keyframes: settings.mode === "edit" ? 0 : settings.keyframes,
            note: settings.note.trim(), captions: settings.captions,
        }];
    });
    if (!sourceJobId || chosen.length < 1 || chosen.length > 3) return null;
    return { referenceMode: "replica", replicaTrial: { sourceJobId, shots: chosen } };
}

export function ReplicaTrial({ jobId, shots, busy }: { jobId: string; shots: ReplicaShot[]; busy: boolean }) {
    const navigate = useNavigate();
    const [notice, setNotice] = useState("");
    const account = useQuery({
        queryKey: ["replica-trial-owner", jobId],
        queryFn: async () => creativeWorkspaceIdentity(await getWorkspaceBootstrap()),
    });
    const flow = useCreativeQuoteFlow({
        owner: account.data ? `${account.data}:replica-trial:${jobId}` : "",
        onNotice: setNotice,
        onConfirmed: (job) => { void navigate(`/studio/reference/${encodeURIComponent(job.id)}`); },
    });
    return (
        <div className="space-y-3 rounded-lg border border-border bg-surface p-3">
            <ReplicaTrialForm
                jobId={jobId} shots={shots} busy={busy || flow.busy || !account.data}
                request={(input) => { setNotice(""); void flow.requestQuote("ad-reference", input); }}
            />
            {account.isError || (!account.isPending && !account.data) ? (
                <p role="alert">{errorMessageOf(account.error, "无法确认工作区身份。")}
                    <Button disabled={account.isFetching} onClick={() => void account.refetch()}>重试</Button>
                </p>
            ) : null}
            <p role="status">{flow.busy ? "正在处理试制报价…" : notice}</p>
            <CreativeQuoteModal
                quote={flow.quote} notice={flow.quoteNotice} busy={flow.busy}
                onCancel={flow.close} onConfirm={() => void flow.confirm()}
            />
        </div>
    );
}

export function ReplicaTrialForm({ jobId, shots, busy, request }: {
    jobId: string;
    shots: ReplicaShot[];
    busy: boolean;
    request: (input: NonNullable<ReturnType<typeof trialRequest>>) => void;
}) {
    const [settings, update] = useState<Selection>({});
    const targets = trialTargets(shots);
    if (!targets.length) return null;
    const count = targets.filter(({ index }) => settings[index]).length;
    function patch(index: number, changes: Partial<TrialSettings>) {
        update((prev) => ({ ...prev, [index]: { ...defaultSettings, ...prev[index], ...changes } }));
    }
    return (
        <form aria-label="镜头试制" onSubmit={(event) => {
            event.preventDefault();
            const input = trialRequest(jobId, shots, settings);
            if (input && !busy) request(input);
        }}>
            <fieldset disabled={busy} className="min-w-0 space-y-3">
                <legend className="font-medium">选择 1–3 个动态镜头试制</legend>
                <p className="text-[var(--fs-caption)] text-muted-foreground">
                    使用本任务的原片和商品图创建独立任务。未选片段沿用原片。编辑对照是否可用以系统报价为准。
                </p>
                {targets.map(({ index, startFrame, endFrame }) => {
                    const item = settings[index];
                    return (
                        <div key={index} className="space-y-2 border-t border-border pt-2">
                            <label className="flex cursor-pointer flex-wrap items-center gap-2 py-1">
                                <input type="checkbox" name="shot" value={index} checked={!!item} disabled={!item && count >= 3}
                                    onChange={() => update((prev) => ({ ...prev, [index]: prev[index] ? undefined : defaultSettings }))} />
                                原镜头 {index}
                                <span className="tabular-nums text-muted-foreground">{(startFrame / 30).toFixed(3)}–{(endFrame / 30).toFixed(3)} 秒</span>
                            </label>
                            {item && (
                                <fieldset className="min-w-0 space-y-2 rounded-lg bg-surface-secondary p-3">
                                    <legend className="sr-only">原镜头 {index} 试制设置</legend>
                                    <div className="flex flex-wrap gap-x-4 gap-y-2">
                                        {(["reference", "edit"] as const).map((mode) => (
                                            <label key={mode} className="inline-flex items-center gap-2 py-1">
                                                <input type="radio" name={`mode-${index}`} checked={item.mode === mode}
                                                    value={mode} onChange={() => patch(index, { mode })} />
                                                {mode === "reference" ? "视频参考" : "编辑对照"}
                                            </label>
                                        ))}
                                    </div>
                                    {item.mode === "edit" ? <p>在原镜头上编辑商品。系统按报价生成关键帧，复核通过后用于视频编辑。</p> : (
                                        <div className="flex flex-wrap gap-x-4 gap-y-2">
                                            {([2, 3] as const).map((keyframes) => (
                                                <label key={keyframes} className="inline-flex items-center gap-2 py-1">
                                                    <input type="radio" name={`keyframes-${index}`} value={keyframes} checked={item.keyframes === keyframes}
                                                        onChange={() => patch(index, { keyframes })} />
                                                    {keyframes} 张关键帧
                                                </label>
                                            ))}
                                        </div>
                                    )}
                                    <label className="flex items-center gap-2 py-1">
                                        <input type="checkbox" name={`captions-${index}`} checked={item.captions}
                                            onChange={(event) => patch(index, { captions: event.target.checked })} />
                                        独立处理字幕
                                    </label>
                                    <label className="block">
                                        仅此镜头的补充指令（可选）
                                        <textarea rows={2} name={`note-${index}`} value={item.note}
                                            className="mt-1 block w-full rounded-lg border border-input bg-background p-2 text-foreground"
                                            onChange={(event) => patch(index, { note: event.target.value })} />
                                    </label>
                                </fieldset>
                            )}
                        </div>
                    );
                })}
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <span role="status">已选 {count} / 3 个镜头</span>
                    <Button htmlType="submit" disabled={busy || !count}>查看试制报价</Button>
                </div>
            </fieldset>
        </form>
    );
}
