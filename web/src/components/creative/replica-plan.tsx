import { Button } from "antd";
import { useState } from "react";
import { AppModal } from "@/components/ui/product/app-modal";
import type { OneClickJobHistory, ReplicaAsset, ReplicaRevision, ReplicaShot } from "@/services/api/creative-oneclick";
import { resourceFileUrl } from "@/services/api/resources";
import { formatStepName, ONECLICK_STATUS_LABELS } from "./creative-studio-constants";

const labels = { pass: "沿用原片", still: "定帧替换", video: "动态复刻" };

function formatTime(frame: number) {
    return (frame / 30).toFixed(3);
}

export function revisionRequest(asset: ReplicaAsset, version?: string): ReplicaRevision | null {
    if ((!asset.resourceId && !version) || !asset.step) return null;
    if (version !== undefined && (!version || version === asset.resourceId || !asset.versions?.includes(version))) return null;
    const maxCredits = version ? asset.restoreTotal : asset.redoTotal;
    if (maxCredits == null || !Number.isSafeInteger(maxCredits) || maxCredits < 0) return null;
    return {
        replicaStep: asset.step,
        expectedResourceId: asset.resourceId,
        ...(version ? { version } : {}),
        maxCredits,
    };
}

type PlanProps = {
    shots: ReplicaShot[];
    assets?: ReplicaAsset[] | null;
    history?: OneClickJobHistory | null;
    busy?: boolean;
    onRevise?: (body: ReplicaRevision) => void;
};

export function ReplicaPlan({ shots, assets, history, busy, onRevise }: PlanProps) {
    const mediaAssets = assets ?? [];
    const trial = shots.some((item) => item.sourceIndex);
    const [request, setRequest] = useState<ReplicaRevision | null>(null);
    const active = mediaAssets.find((asset) => asset.step === request?.replicaStep && asset.resourceId === request.expectedResourceId);
    const canConfirm = request && active && onRevise && revisionRequest(active, request.version)?.maxCredits === request.maxCredits;
    return (
        <div className="space-y-2 text-[var(--fs-body)]">
            <h3 className="font-medium text-foreground">{trial ? "镜头试制" : "原片复刻"} · 镜头计划</h3>
            <p className="text-[var(--fs-caption)] text-muted-foreground">
                时间线按每秒 30 帧标记。动态镜头显示补齐后的提交时长，合成只保留有效帧。定帧无需生成视频。
            </p>
            <ol className="divide-y divide-border rounded-lg border border-border">
                {shots.map((shot) => {
                    const suffix = String(shot.index).padStart(2, "0");
                    const heading = shot.sourceIndex ? `原镜头 ${shot.sourceIndex} · ` : shot.index ? `镜头 ${shot.index} · ` : "";
                    const imageStep = "replica-image-" + suffix;
                    const media = shot.index ? mediaAssets.filter((item) =>
                        item.step === imageStep || item.step.startsWith(imageStep + "-k") || item.step === "replica-video-" + suffix) : [];
                    const reviews = shot.index ? history?.events?.filter((event) =>
                        event.stage === "reference-review-" + suffix || event.stage === "replica-review-" + suffix) : [];
                    return (
                        <li key={shot.startFrame} className="space-y-2 px-3 py-2 tabular-nums">
                            <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
                                <span className="font-medium text-foreground">{heading}{shot.mode === "edit" ? (trial ? "编辑对照" : "原片编辑") : labels[shot.kind]}</span>
                                <span>{formatTime(shot.startFrame)}–{formatTime(shot.endFrame)} 秒</span>
                            </div>
                            <p className="text-[var(--fs-caption)] text-muted-foreground">
                                {shot.endFrame - shot.startFrame} 帧
                                {shot.kind === "video" ? ` · 生成 ${shot.seconds} 秒` : shot.kind === "pass" ? " · 不提交生成" : " · 保持同一画面"}
                            </p>
                            {shot.kind === "video" && (shot.sourceIndex || shot.keyframes) ? (
                                <div className="space-y-1 text-[var(--fs-caption)]">
                                    <p>{shot.mode === "edit"
                                        ? shot.keyframes ? `商品图 + ${shot.keyframes} 张复核后用于编辑的关键帧` : "单商品图"
                                        : `视频参考 · ${shot.keyframes} 张关键帧`} · {shot.captions ? "独立处理字幕" : "随画面生成字幕"}</p>
                                    {shot.note && <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">补充指令 · {shot.note}</p>}
                                </div>
                            ) : null}
                            {reviews?.map((item) => (
                                <p key={item.id} className="whitespace-pre-wrap [overflow-wrap:anywhere]">
                                    {ONECLICK_STATUS_LABELS[item.status] || "复核记录"}{item.message ? ` · ${item.message}` : ""}
                                </p>
                            ))}
                            {media.map((asset) => (
                                <ReplicaPreview key={asset.step + asset.resourceId} asset={asset} shot={shot} busy={busy} onRequest={onRevise ? setRequest : undefined} />
                            ))}
                        </li>
                    );
                })}
            </ol>
            {request && (
                <AppModal
                    scrollBody
                    title={request.version ? "采用历史版本并继续制作" : "重做所选镜头并继续制作"}
                    open
                    onCancel={() => !busy && setRequest(null)}
                    footer={
                        <div className="flex flex-wrap justify-end gap-2">
                            <Button disabled={busy} onClick={() => setRequest(null)}>取消</Button>
                            <Button type="primary" loading={busy} disabled={!canConfirm} onClick={() => {
                                if (!canConfirm || busy) return;
                                setRequest(null);
                                onRevise(request);
                            }}>
                                确认 · 最多 {request.maxCredits} 积分
                            </Button>
                        </div>
                    }
                >
                    <p>{formatStepName(request.replicaStep, shots)}。本次最多预留 {request.maxCredits} 积分，包含后续未完成步骤，其他已完成镜头会复用。</p>
                    {shots.some((shot) => shot.kind === "video" && request.replicaStep.startsWith("replica-image-" + String(shot.index).padStart(2, "0"))) && (
                        <p>更换同场景图后，对应动态视频需要重新生成。</p>
                    )}
                    {!canConfirm && <p role="alert">可用版本或费用已变化，请关闭后重新选择。</p>}
                </AppModal>
            )}
        </div>
    );
}

export function approvalImages(shots: ReplicaShot[], assets: ReplicaAsset[]) {
    const expected = shots.reduce((count, shot) => count + (shot.kind === "pass"
        ? 0 : shot.kind === "still" ? 1 : shot.keyframes ?? (shot.mode === "edit" ? 0 : 1)), 0);
    const images = assets.filter((asset) => asset.step.startsWith("replica-image-"));
    return images.length === expected && images.every((asset) => asset.resourceId) ? images : [];
}

function ReplicaPreview({ asset, shot, busy, onRequest }: {
    shot: ReplicaShot;
    asset: ReplicaAsset;
    busy?: boolean;
    onRequest?: (request: ReplicaRevision) => void;
}) {
    const [open, setOpen] = useState(false);
    const [version, setVersion] = useState("");
    const [unavailable, setUnavailable] = useState("");
    const isImage = asset.step.startsWith("replica-image-");
    const versions = asset.versions?.filter((id) => id && id !== asset.resourceId) ?? [];
    const selected = versions.includes(version) ? version : asset.resourceId ? "" : versions[0];
    if (!asset.resourceId && !selected) return null;
    const request = revisionRequest(asset, selected || undefined);
    const title = formatStepName(asset.step, [shot]);
    const src = resourceFileUrl(selected || asset.captionedResourceId || asset.resourceId);
    return (
        <details className="rounded-lg bg-surface-secondary px-3" onToggle={(e) => setOpen(e.currentTarget.open)}>
            <summary className="cursor-pointer py-2 font-medium">
                {isImage ? shot.keyframes ? `预览${title}` : "预览同场景图" : asset.captionedResourceId ? "预览字幕回填视频" : "预览视频片段"}{versions.length ? ` · ${versions.length} 个历史版本` : ""}
            </summary>
            <div className="space-y-3 pb-3">
                {!asset.resourceId && <p>当前步骤尚未完成，可预览此前版本。</p>}
                {versions.length > 0 && (
                    <label className="flex flex-wrap items-center gap-2">
                        预览版本
                        <select
                            name={asset.step} value={selected} disabled={busy}
                            onChange={(event) => setVersion(event.target.value)}
                            className="rounded-md border border-border bg-background px-2 py-1 text-foreground"
                        >
                            {asset.resourceId && <option value="">当前版本</option>}
                            {versions.map((id, i) => <option key={id} value={id}>历史版本 {i + 1}</option>)}
                        </select>
                    </label>
                )}
                {open && (isImage
                    ? <img className="max-h-72 w-full object-contain" alt={title} src={src} onError={() => setUnavailable(src)} onLoad={() => setUnavailable("")} />
                    : <video key={src} className="max-h-72 w-full object-contain" aria-label={title} controls playsInline preload="metadata" src={src} onError={() => setUnavailable(src)} onLoadedMetadata={() => setUnavailable("")} />)}
                {unavailable === src && <p role="alert">此版本暂时无法预览，请稍后重新展开或切换版本。</p>}
                {onRequest && request && (
                    <div className="flex flex-wrap items-center gap-2">
                        <Button htmlType="button" disabled={busy} onClick={() => onRequest(request)}>
                            {selected ? "采用此版本" : isImage ? "重做同场景图" : "重做此视频"}
                        </Button>
                        <span className="tabular-nums text-muted-foreground">含后续步骤最多 {request.maxCredits} 积分</span>
                    </div>
                )}
            </div>
        </details>
    );
}
