import {
    Check,
    ChevronDown,
    ChevronUp,
    Clapperboard,
    Copy,
    Eye,
    Loader2,
    MonitorPlay,
    RefreshCw,
    Save,
    Share2,
} from "lucide-react";
import { useMemo, useRef, useState } from "react";

import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import type { CommerceScriptVersion } from "@/services/api/creative-commerce";
import { CommercePlanEditor } from "./commerce-plan-editor";
import {
    ensureVersionEditingShape,
    planVersionStats,
    replacePlanVersion,
    versionValidationError,
} from "./commerce-plan-editing";
import { CommercePlanPreviewModal } from "./commerce-plan-preview-modal";
import { CommercePlanShareModal } from "./commerce-plan-share-modal";
import { CommerceTeleprompterModal } from "./commerce-teleprompter-modal";
import { useStageRequest } from "./commerce-stage-hooks";
import {
    buildScriptMarkdown,
    buildVersionTeleprompterScript,
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    COMMERCE_TEXTAREA_CLASS,
    commerceErrorMessage,
    formatSeconds,
    resolveSelectedScriptVersion,
    type CommerceStageProps,
} from "./commerce-workbench-shared";
import {
    generatePlanForProject,
    saveScriptPlanForProject,
    selectScriptVersionForProject,
} from "./commerce-workbench-actions";

type Feedback = { tone: "info" | "success" | "warning" | "error"; text: string };

async function writeClipboard(text: string) {
    if (typeof navigator === "undefined" || typeof navigator.clipboard?.writeText !== "function") {
        throw new Error("clipboard_unavailable");
    }
    await navigator.clipboard.writeText(text);
}

function ShootPrepList({ label, items }: { label: string; items: string[] }) {
    const list = items.map((item) => item.trim()).filter(Boolean);
    return (
        <div className="rounded-lg border border-border bg-surface-secondary p-3">
            <div className="text-[var(--fs-caption)] font-medium text-foreground">{label}</div>
            {list.length > 0 ? (
                <ul className="mt-1.5 space-y-1 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                    {list.map((item, index) => (
                        <li key={`${label}-${index}-${item}`}>{item}</li>
                    ))}
                </ul>
            ) : (
                <p className="mt-1.5 text-[var(--fs-caption)] text-muted-foreground">—</p>
            )}
        </div>
    );
}

export function CommerceStageScript({ project, onProjectChange, onNext }: CommerceStageProps) {
    const { track } = useStageRequest();
    const plan = project.scriptPlan;
    const initialVersion = resolveSelectedScriptVersion(plan, project.selectedVersionId);
    const [selectedVersionId, setSelectedVersionId] = useState(initialVersion?.id ?? "");
    const [draftVersion, setDraftVersion] = useState<CommerceScriptVersion | null>(() =>
        initialVersion ? ensureVersionEditingShape(initialVersion) : null,
    );
    const [dirty, setDirty] = useState(false);
    const draftsRef = useRef<Record<string, CommerceScriptVersion>>({});
    const [extraRequirements, setExtraRequirements] = useState("");
    const [prepOpen, setPrepOpen] = useState(true);
    const [teleprompterOpen, setTeleprompterOpen] = useState(false);
    const [previewOpen, setPreviewOpen] = useState(false);
    const [shareOpen, setShareOpen] = useState(false);
    const [busy, setBusy] = useState("");
    const [feedback, setFeedback] = useState<Feedback | null>(null);

    const selectedVersion = useMemo(() => {
        const versions = plan?.versions ?? [];
        return versions.find((version) => version.id === selectedVersionId) ?? versions[0] ?? null;
    }, [plan, selectedVersionId]);

    const activeVersion = draftVersion ?? (selectedVersion ? ensureVersionEditingShape(selectedVersion) : null);

    const teleprompterScript = useMemo(() => buildVersionTeleprompterScript(activeVersion), [activeVersion]);

    function handleSelectVersionCard(versionId: string) {
        if (busy) return;
        if (versionId === selectedVersionId && draftVersion) return;
        if (draftVersion && dirty) draftsRef.current[draftVersion.id] = draftVersion;
        const next = plan?.versions.find((version) => version.id === versionId);
        if (!next) return;
        const restored = draftsRef.current[versionId];
        setSelectedVersionId(versionId);
        setDraftVersion(restored ?? ensureVersionEditingShape(next));
        setDirty(Boolean(restored));
        setFeedback(null);
    }

    function handleDraftChange(next: CommerceScriptVersion) {
        setDraftVersion(next);
        setDirty(true);
    }

    async function handleGeneratePlan() {
        if (busy) return;
        setBusy("generate-plan");
        setFeedback(null);
        try {
            const result = await track((signal) => generatePlanForProject(project.id, extraRequirements, signal));
            if (result.aborted) return;
            onProjectChange(result.value);
            draftsRef.current = {};
            const nextPlan = result.value.scriptPlan;
            const nextVersion = resolveSelectedScriptVersion(nextPlan, result.value.selectedVersionId);
            setSelectedVersionId(nextVersion?.id ?? "");
            setDraftVersion(nextVersion ? ensureVersionEditingShape(nextVersion) : null);
            setDirty(false);
            setFeedback({
                tone: "success",
                text: nextPlan
                    ? `已生成 ${nextPlan.versions.length} 套脚本方案，查看并选定其中一套进入镜头编排。`
                    : "脚本方案已更新。",
            });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "AI 脚本方案生成失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleSavePlan() {
        if (busy || !plan || !activeVersion) return;
        const validation = versionValidationError(activeVersion);
        if (validation) {
            setFeedback({ tone: "error", text: `请先完善方案：${validation}` });
            return;
        }
        setBusy("save-plan");
        setFeedback(null);
        try {
            const nextPlan = replacePlanVersion(plan, activeVersion);
            const result = await track((signal) => saveScriptPlanForProject(project.id, nextPlan, signal));
            if (result.aborted) return;
            onProjectChange(result.value);
            const savedVersion = result.value.scriptPlan?.versions.find((version) => version.id === activeVersion.id);
            if (savedVersion) {
                const shaped = ensureVersionEditingShape(savedVersion);
                setDraftVersion(shaped);
                delete draftsRef.current[activeVersion.id];
            }
            setDirty(false);
            setFeedback({ tone: "success", text: `已保存《${activeVersion.name}》方案修改。` });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "保存脚本方案失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleCopyScript() {
        if (!plan || !activeVersion) return;
        try {
            await writeClipboard(buildScriptMarkdown(plan, activeVersion));
            setFeedback({ tone: "success", text: `已复制《${activeVersion.name}》打印版脚本。` });
        } catch {
            setFeedback({ tone: "error", text: "复制失败，请手动选中脚本内容复制。" });
        }
    }

    async function handleSelectVersion() {
        if (busy || !activeVersion) return;
        setBusy("select-version");
        setFeedback(null);
        try {
            let currentProject = project;
            if (dirty && plan) {
                const validation = versionValidationError(activeVersion);
                if (validation) {
                    setFeedback({ tone: "error", text: `请先完善方案：${validation}` });
                    return;
                }
                const saveResult = await track((signal) =>
                    saveScriptPlanForProject(project.id, replacePlanVersion(plan, activeVersion), signal),
                );
                if (saveResult.aborted) return;
                currentProject = saveResult.value;
                onProjectChange(currentProject);
                const savedVersion = currentProject.scriptPlan?.versions.find(
                    (version) => version.id === activeVersion.id,
                );
                if (savedVersion) {
                    setDraftVersion(ensureVersionEditingShape(savedVersion));
                    delete draftsRef.current[activeVersion.id];
                }
                setDirty(false);
            }
            const result = await track((signal) =>
                selectScriptVersionForProject(currentProject.id, activeVersion.id, signal),
            );
            if (result.aborted) return;
            onProjectChange(result.value);
            onNext();
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "选定脚本版本失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    const prep = plan?.shootPrep;
    const digest = plan?.briefDigest;
    const hasDigest = Boolean(
        digest &&
            (digest.brandName.trim() ||
                digest.productName.trim() ||
                digest.productLink.trim() ||
                digest.requiredSellingPoints?.length ||
                digest.optionalSellingPoints?.length ||
                digest.mustShootShots?.length ||
                digest.directions?.length ||
                digest.publishNotes?.length ||
                digest.formatSpecs?.length ||
                digest.complianceRules?.length),
    );

    return (
        <div className="space-y-4">
            {feedback ? (
                <Callout tone={feedback.tone} onClose={() => setFeedback(null)}>
                    <span role="status" aria-live="polite">
                        {feedback.text}
                    </span>
                </Callout>
            ) : null}

            <section className="space-y-3 rounded-xl border border-border bg-surface p-4 sm:p-5">
                <div>
                    <h2 className="text-[var(--fs-heading)] font-semibold text-foreground">AI 脚本矩阵与拍摄指引</h2>
                    <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                        可追加创作要求重新生成多版本策略；每套方案都包含达人口播文案脚本、达人拍摄视频执行脚本、视频槽位时间轴与 AI 元素植入，可直接编辑、预览并分享给达人选择。
                    </p>
                </div>
                <div className="space-y-2">
                    <label htmlFor="commerce-extra-requirements" className="block text-[var(--fs-caption)] font-medium text-foreground">
                        额外创作要求（可选）
                    </label>
                    <textarea
                        id="commerce-extra-requirements"
                        rows={2}
                        value={extraRequirements}
                        onChange={(event) => setExtraRequirements(event.target.value)}
                        placeholder="例如：重点突出夏季油皮持妆场景，开头 3 秒用反差语气吸引停留，避免医疗功效表述。"
                        className={COMMERCE_TEXTAREA_CLASS}
                        disabled={Boolean(busy)}
                    />
                </div>
                <div className="flex flex-wrap items-center gap-2">
                    <button
                        type="button"
                        onClick={() => void handleGeneratePlan()}
                        disabled={Boolean(busy)}
                        className={COMMERCE_PRIMARY_BUTTON_CLASS}
                    >
                        {busy === "generate-plan" ? (
                            <Loader2 className="size-3.5 animate-spin" aria-hidden />
                        ) : plan ? (
                            <RefreshCw className="size-3.5" aria-hidden />
                        ) : (
                            <Clapperboard className="size-3.5" aria-hidden />
                        )}
                        {busy === "generate-plan" ? "AI 生成中…" : plan ? "重新生成脚本方案" : "生成脚本方案"}
                    </button>
                    {plan ? (
                        <span className="text-[var(--fs-caption)] text-muted-foreground">
                            已生成 {plan.versions.length} 套版本，可直接查看后选定进入下一阶段。
                        </span>
                    ) : null}
                </div>
            </section>

            {!plan || plan.versions.length === 0 ? (
                <section className="rounded-xl border border-border bg-surface p-4 sm:p-5">
                    <EmptyState
                        icon={Clapperboard}
                        title="还没有脚本方案"
                        description="点击上方「生成脚本方案」，AI 将结合商品信息、对外达人拍摄要求与 Brief 档案输出多套差异化策略、两套脚本与 AI 元素植入规划。"
                    />
                </section>
            ) : (
                <>
                    {hasDigest && digest ? (
                        <section className="space-y-3 rounded-xl border border-border bg-surface p-4 sm:p-5">
                            <h3 className="text-[var(--fs-body)] font-medium text-foreground">商品 Brief 提炼</h3>
                            {digest.brandName || digest.productName || digest.productLink ? (
                                <div className="flex flex-wrap gap-x-4 gap-y-1 text-[var(--fs-caption)] text-muted-foreground">
                                    {digest.brandName ? <span>品牌：{digest.brandName}</span> : null}
                                    {digest.productName ? <span>商品：{digest.productName}</span> : null}
                                    {digest.productLink ? (
                                        <span className="break-all">链接：{digest.productLink}</span>
                                    ) : null}
                                </div>
                            ) : null}
                            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
                                {digest.requiredSellingPoints?.length ? (
                                    <ShootPrepList label="必讲卖点" items={digest.requiredSellingPoints} />
                                ) : null}
                                {digest.optionalSellingPoints?.length ? (
                                    <ShootPrepList label="可选卖点" items={digest.optionalSellingPoints} />
                                ) : null}
                                {digest.mustShootShots?.length ? (
                                    <ShootPrepList label="必拍镜头" items={digest.mustShootShots} />
                                ) : null}
                                {digest.directions?.length ? (
                                    <ShootPrepList label="创作方向" items={digest.directions} />
                                ) : null}
                                {digest.publishNotes?.length ? (
                                    <ShootPrepList label="发布要求" items={digest.publishNotes} />
                                ) : null}
                                {digest.formatSpecs?.length ? (
                                    <ShootPrepList label="格式规格" items={digest.formatSpecs} />
                                ) : null}
                                {digest.complianceRules?.length ? (
                                    <ShootPrepList label="合规要求" items={digest.complianceRules} />
                                ) : null}
                            </div>
                        </section>
                    ) : null}

                    {plan.strategySummary ? (
                        <section className="rounded-xl border border-border bg-surface p-4 sm:p-5">
                            <h3 className="text-[var(--fs-body)] font-medium text-foreground">策略总览</h3>
                            <p className="mt-1.5 whitespace-pre-wrap text-[var(--fs-body)] leading-relaxed text-muted-foreground">
                                {plan.strategySummary}
                            </p>
                        </section>
                    ) : null}

                    {plan.complianceTips.length > 0 ? (
                        <Callout tone="warning" title="投流审核合规避坑提示">
                            <ul className="list-disc space-y-1 pl-4">
                                {plan.complianceTips.map((tip, index) => (
                                    <li key={`${index}-${tip}`}>{tip}</li>
                                ))}
                            </ul>
                        </Callout>
                    ) : null}

                    {prep ? (
                        <section className="rounded-xl border border-border bg-surface p-4 sm:p-5">
                            <button
                                type="button"
                                aria-expanded={prepOpen}
                                onClick={() => setPrepOpen((open) => !open)}
                                className="flex w-full items-center justify-between gap-2 text-left"
                            >
                                <span className="text-[var(--fs-body)] font-medium text-foreground">拍摄前期筹备清单</span>
                                {prepOpen ? <ChevronUp className="size-4 text-muted-foreground" aria-hidden /> : <ChevronDown className="size-4 text-muted-foreground" aria-hidden />}
                            </button>
                            {prepOpen ? (
                                <div className="mt-3 grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-3">
                                    <ShootPrepList label="场景" items={[prep.scene]} />
                                    <ShootPrepList label="穿搭" items={[prep.outfit]} />
                                    <ShootPrepList label="灯光参数" items={[prep.lighting]} />
                                    <ShootPrepList label="手机参数" items={[prep.cameraParams]} />
                                    <ShootPrepList label="收音" items={[prep.audioNote]} />
                                    <ShootPrepList label="道具清单" items={prep.props} />
                                </div>
                            ) : null}
                        </section>
                    ) : null}

                    <section className="space-y-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <div>
                                <h3 className="text-[var(--fs-body)] font-medium text-foreground">多版本文案矩阵</h3>
                                <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                                    共 {plan.versions.length} 套策略方案，每套均含两套脚本；达人可预览后选定其中一套完整执行。
                                </p>
                            </div>
                            <button
                                type="button"
                                onClick={() => setShareOpen(true)}
                                className={COMMERCE_SECONDARY_BUTTON_CLASS}
                            >
                                <Share2 className="size-3.5" aria-hidden />
                                分享方案给达人
                            </button>
                        </div>

                        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 xl:grid-cols-3" role="tablist" aria-label="脚本版本">
                            {plan.versions.map((version) => {
                                const selected = selectedVersion?.id === version.id;
                                const current = project.selectedVersionId === version.id;
                                const stats = planVersionStats(version);
                                return (
                                    <button
                                        key={version.id}
                                        type="button"
                                        role="tab"
                                        aria-selected={selected}
                                        aria-pressed={selected}
                                        disabled={Boolean(busy)}
                                        onClick={() => handleSelectVersionCard(version.id)}
                                        className={cn(
                                            "flex flex-col items-start gap-1 rounded-lg border p-3 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                                            selected ? "border-primary bg-primary/10" : "border-border bg-surface-secondary hover:bg-surface-hover",
                                        )}
                                    >
                                        <span className="flex w-full items-center justify-between gap-2">
                                            <span className="text-[var(--fs-body)] font-medium text-foreground">{version.name || version.id}</span>
                                            {current ? (
                                                <span className="inline-flex items-center gap-0.5 rounded-md bg-primary px-1.5 py-0.5 text-[var(--fs-caption)] font-medium text-primary-foreground">
                                                    <Check className="size-3" aria-hidden />
                                                    已选定
                                                </span>
                                            ) : null}
                                        </span>
                                        <span className="text-[var(--fs-caption)] text-muted-foreground">{version.angle || "综合角度"}</span>
                                        <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                            约 {formatSeconds(stats.durationSec)} · {stats.shots} 镜 · {stats.slots} 槽位 · {stats.ai} 处 AI
                                        </span>
                                        {version.summary ? (
                                            <span className="line-clamp-2 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">{version.summary}</span>
                                        ) : null}
                                    </button>
                                );
                            })}
                        </div>

                        {activeVersion ? (
                            <div className="space-y-3">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <div className="min-w-0">
                                        <h4 className="text-[var(--fs-body)] font-medium text-foreground">
                                            《{activeVersion.name}》脚本编辑
                                        </h4>
                                        <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                                            切角：{activeVersion.angle || "—"} · 预计总时长 {formatSeconds(activeVersion.durationSec)}
                                            {dirty ? (
                                                <span className="ml-2 inline-flex items-center rounded-md border border-status-warning/40 bg-status-warning/10 px-1.5 py-0.5 font-medium text-status-warning">
                                                    有未保存修改
                                                </span>
                                            ) : null}
                                        </p>
                                    </div>
                                    <div className="flex flex-wrap items-center gap-2">
                                        <button
                                            type="button"
                                            onClick={() => void handleSavePlan()}
                                            disabled={Boolean(busy) || !dirty}
                                            className={COMMERCE_PRIMARY_BUTTON_CLASS}
                                        >
                                            {busy === "save-plan" ? (
                                                <Loader2 className="size-3.5 animate-spin" aria-hidden />
                                            ) : (
                                                <Save className="size-3.5" aria-hidden />
                                            )}
                                            {busy === "save-plan" ? "保存中…" : "保存方案修改"}
                                        </button>
                                        <button
                                            type="button"
                                            onClick={() => setPreviewOpen(true)}
                                            className={COMMERCE_SECONDARY_BUTTON_CLASS}
                                        >
                                            <Eye className="size-3.5" aria-hidden />
                                            预览方案
                                        </button>
                                        <button type="button" onClick={() => void handleCopyScript()} className={COMMERCE_SECONDARY_BUTTON_CLASS}>
                                            <Copy className="size-3.5" aria-hidden />
                                            复制打印版脚本
                                        </button>
                                        <button
                                            type="button"
                                            onClick={() => setTeleprompterOpen(true)}
                                            disabled={activeVersion.shots.length === 0}
                                            className={COMMERCE_SECONDARY_BUTTON_CLASS}
                                        >
                                            <MonitorPlay className="size-3.5" aria-hidden />
                                            打开全屏提词器
                                        </button>
                                    </div>
                                </div>

                                <CommercePlanEditor
                                    version={activeVersion}
                                    onChange={handleDraftChange}
                                    disabled={Boolean(busy)}
                                />

                                <div className="flex flex-wrap items-center justify-end gap-2 border-t border-border pt-3">
                                    <button
                                        type="button"
                                        onClick={() => void handleSelectVersion()}
                                        disabled={Boolean(busy) || activeVersion.shots.length === 0}
                                        className={COMMERCE_PRIMARY_BUTTON_CLASS}
                                    >
                                        {busy === "select-version" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}
                                        选定该版本并进入镜头编排
                                    </button>
                                </div>
                            </div>
                        ) : null}
                    </section>
                </>
            )}

            <CommercePlanPreviewModal
                open={previewOpen}
                plan={plan ?? null}
                version={activeVersion}
                onClose={() => setPreviewOpen(false)}
            />

            <CommercePlanShareModal
                open={shareOpen}
                project={project}
                onProjectChange={onProjectChange}
                onClose={() => setShareOpen(false)}
            />

            <CommerceTeleprompterModal
                open={teleprompterOpen}
                title={activeVersion ? `提词器 · ${activeVersion.name}` : "提词器"}
                script={teleprompterScript}
                onClose={() => setTeleprompterOpen(false)}
            />
        </div>
    );
}

export default CommerceStageScript;
