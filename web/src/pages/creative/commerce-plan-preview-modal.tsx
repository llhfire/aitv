import { FileText, Sparkles } from "lucide-react";

import { AppModal } from "@/components/ui/product/app-modal";
import { cn } from "@/lib/utils";
import type { CommerceScriptPlan, CommerceScriptVersion } from "@/services/api/creative-commerce";
import { CommercePlanTimeline } from "./commerce-plan-timeline";
import {
    COMMERCE_SLOT_TYPE_OPTIONS,
    commerceSectionMeta,
    formatSeconds,
    normalizeScriptSectionValue,
    versionAIInsertions,
    versionOralScript,
} from "./commerce-workbench-shared";

export type CommercePlanPreviewModalProps = {
    open: boolean;
    plan: CommerceScriptPlan | null;
    version: CommerceScriptVersion | null;
    onClose: () => void;
};

function DigestList({ label, items }: { label: string; items?: string[] }) {
    const values = (items ?? []).map((item) => item.trim()).filter(Boolean);
    if (values.length === 0) return null;
    return (
        <div className="rounded-lg border border-border bg-surface-secondary p-3">
            <div className="text-[var(--fs-caption)] font-medium text-foreground">{label}</div>
            <ul className="mt-1.5 list-disc space-y-1 pl-4 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                {values.map((item, index) => (
                    <li key={`${label}-${index}-${item}`}>{item}</li>
                ))}
            </ul>
        </div>
    );
}

export function CommercePlanPreviewModal({ open, plan, version, onClose }: CommercePlanPreviewModalProps) {
    if (!version) return null;
    const oralScript = versionOralScript(version);
    const insertions = versionAIInsertions(version);
    const digest = plan?.briefDigest;
    const prep = plan?.shootPrep;

    return (
        <AppModal
            open={open}
            title={version.name ? `方案预览 · ${version.name}` : "方案预览"}
            footer={null}
            width={1000}
            onCancel={onClose}
            styles={{ body: { paddingTop: 8 } }}
            className="commerce-plan-preview-modal"
        >
            <div className="max-h-[72dvh] space-y-4 overflow-y-auto overscroll-contain pr-1">
                <section className="rounded-xl border border-border bg-surface-secondary p-3">
                    <div className="flex flex-wrap items-center gap-2 text-[var(--fs-caption)] text-muted-foreground">
                        <span className="font-medium text-foreground">{version.name || version.id}</span>
                        <span>切入角度：{version.angle || "—"}</span>
                        <span className="tabular-nums">预计总时长 {formatSeconds(version.durationSec)}</span>
                        <span className="tabular-nums">{version.shots.length} 镜</span>
                        <span className="tabular-nums">{insertions.length} 处 AI 元素</span>
                    </div>
                    {version.summary ? (
                        <p className="mt-1.5 whitespace-pre-wrap text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                            {version.summary}
                        </p>
                    ) : null}
                </section>

                {digest ? (
                    <section className="space-y-2">
                        <h3 className="text-[var(--fs-body)] font-medium text-foreground">商品 Brief 提炼</h3>
                        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                            {digest.brandName || digest.productName || digest.productLink ? (
                                <div className="rounded-lg border border-border bg-surface-secondary p-3 text-[var(--fs-caption)] text-muted-foreground sm:col-span-2">
                                    {digest.brandName ? <div>品牌：{digest.brandName}</div> : null}
                                    {digest.productName ? <div>商品：{digest.productName}</div> : null}
                                    {digest.productLink ? (
                                        <div className="break-all">链接：{digest.productLink}</div>
                                    ) : null}
                                </div>
                            ) : null}
                            <DigestList label="必讲卖点" items={digest.requiredSellingPoints} />
                            <DigestList label="可选卖点" items={digest.optionalSellingPoints} />
                            <DigestList label="必拍镜头" items={digest.mustShootShots} />
                            <DigestList label="创作方向" items={digest.directions} />
                            <DigestList label="发布要求" items={digest.publishNotes} />
                            <DigestList label="格式规格" items={digest.formatSpecs} />
                            <DigestList label="合规要求" items={digest.complianceRules} />
                        </div>
                    </section>
                ) : null}

                <section className="space-y-2">
                    <h3 className="flex items-center gap-1.5 text-[var(--fs-body)] font-medium text-foreground">
                        <FileText className="size-4 text-primary" aria-hidden />
                        一、达人口播文案脚本
                    </h3>
                    <div className="whitespace-pre-wrap rounded-xl border border-border bg-surface p-3 text-[var(--fs-body)] leading-relaxed text-foreground">
                        {oralScript || "（暂未填写口播文案）"}
                    </div>
                </section>

                <section className="space-y-2">
                    <h3 className="text-[var(--fs-body)] font-medium text-foreground">二、达人拍摄视频执行脚本</h3>
                    <h4 className="text-[var(--fs-caption)] font-medium text-muted-foreground">分镜安排</h4>
                    <div className="overflow-x-auto rounded-lg border border-border">
                        <table className="w-full min-w-[760px] border-collapse text-left text-[var(--fs-caption)]">
                            <thead className="bg-surface-secondary text-muted-foreground">
                                <tr>
                                    <th scope="col" className="whitespace-nowrap px-3 py-2 font-medium">镜号 / 时长</th>
                                    <th scope="col" className="whitespace-nowrap px-3 py-2 font-medium">段落 / 类型</th>
                                    <th scope="col" className="whitespace-nowrap px-3 py-2 font-medium">景别运镜</th>
                                    <th scope="col" className="px-3 py-2 font-medium">画面动作</th>
                                    <th scope="col" className="px-3 py-2 font-medium">台词</th>
                                    <th scope="col" className="px-3 py-2 font-medium">花字 / 音效</th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-border bg-surface text-foreground">
                                {version.shots.map((shot, index) => {
                                    const section = normalizeScriptSectionValue(
                                        shot.section,
                                        index,
                                        version.shots.length,
                                    );
                                    const meta = commerceSectionMeta(section);
                                    const slotTypeLabel =
                                        COMMERCE_SLOT_TYPE_OPTIONS.find((option) => option.value === shot.slotType)
                                            ?.label ?? "真人实拍";
                                    return (
                                        <tr key={`${version.id}-preview-shot-${index}`} className="align-top">
                                            <td className="whitespace-nowrap px-3 py-2 font-medium tabular-nums">
                                                <div>{shot.shotNo || String(index + 1).padStart(2, "0")}</div>
                                                <div className="text-muted-foreground">
                                                    {shot.timeRange || "—"} · {shot.durationSec} 秒
                                                </div>
                                            </td>
                                            <td className="whitespace-nowrap px-3 py-2">
                                                <span className={cn("inline-flex rounded-md border px-1.5 py-0.5 font-medium", meta.badgeClass)}>
                                                    {meta.shortLabel}
                                                </span>
                                                <div className="mt-1 text-muted-foreground">{slotTypeLabel}</div>
                                            </td>
                                            <td className="px-3 py-2 text-muted-foreground">{shot.camera || "—"}</td>
                                            <td className="px-3 py-2 text-muted-foreground">{shot.action || "—"}</td>
                                            <td className="px-3 py-2 font-medium text-foreground">{shot.spokenText || "—"}</td>
                                            <td className="px-3 py-2 text-muted-foreground">{shot.overlayHint || "—"}</td>
                                        </tr>
                                    );
                                })}
                            </tbody>
                        </table>
                    </div>
                </section>

                <section className="space-y-2">
                    <h4 className="text-[var(--fs-caption)] font-medium text-muted-foreground">槽位规划与 AI 元素植入</h4>
                    <CommercePlanTimeline version={version} />
                </section>

                {insertions.length > 0 ? (
                    <section className="space-y-2">
                        <h4 className="flex items-center gap-1.5 text-[var(--fs-caption)] font-medium text-muted-foreground">
                            <Sparkles className="size-3.5 text-status-warning" aria-hidden />
                            AI 元素植入位置汇总
                        </h4>
                        <ul className="space-y-1.5 text-[var(--fs-caption)]">
                            {insertions.map((insertion) => (
                                <li key={insertion.id} className="rounded-lg border border-status-warning/35 bg-status-warning/5 p-2">
                                    <div className="flex flex-wrap items-center gap-1.5">
                                        <span className="rounded border border-status-warning/40 px-1.5 py-0.5 font-medium text-status-warning">
                                            {insertion.positionLabel}
                                        </span>
                                        <span className="font-medium text-foreground">{insertion.title}</span>
                                        <span className="text-muted-foreground">
                                            {insertion.styleLabel} · 镜号 {insertion.shotNo || "—"} · 约 {formatSeconds(insertion.durationSec)}
                                        </span>
                                    </div>
                                    {insertion.reason ? <p className="mt-1 text-muted-foreground">原因：{insertion.reason}</p> : null}
                                    <p className="mt-0.5 whitespace-pre-wrap text-muted-foreground">提示词：{insertion.prompt || "—"}</p>
                                </li>
                            ))}
                        </ul>
                    </section>
                ) : null}

                {prep ? (
                    <section className="space-y-2">
                        <h4 className="text-[var(--fs-caption)] font-medium text-muted-foreground">拍摄前期筹备</h4>
                        <div className="grid grid-cols-1 gap-2 text-[var(--fs-caption)] sm:grid-cols-2">
                            <DigestList label="场景" items={[prep.scene]} />
                            <DigestList label="穿搭" items={[prep.outfit]} />
                            <DigestList label="灯光参数" items={[prep.lighting]} />
                            <DigestList label="手机参数" items={[prep.cameraParams]} />
                            <DigestList label="收音" items={[prep.audioNote]} />
                            <DigestList label="道具" items={prep.props} />
                        </div>
                    </section>
                ) : null}
            </div>
        </AppModal>
    );
}

export default CommercePlanPreviewModal;
