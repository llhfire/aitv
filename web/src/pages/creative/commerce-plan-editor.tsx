import { FileText, Plus, Sparkles, Trash2 } from "lucide-react";
import type { ReactNode } from "react";

import { Callout } from "@/components/ui/product/callout";
import { cn } from "@/lib/utils";
import type { CommerceMediaKind, CommerceScriptShot, CommerceScriptVersion } from "@/services/api/creative-commerce";
import { CommercePlanTimeline } from "./commerce-plan-timeline";
import {
    addVersionShot,
    removeVersionShot,
    updateVersionAIInsertion,
    updateVersionMeta,
    updateVersionOralScript,
    updateVersionShot,
    updateVersionSlot,
    versionValidationError,
} from "./commerce-plan-editing";
import {
    COMMERCE_AI_POSITION_OPTIONS,
    COMMERCE_AI_STYLE_OPTIONS,
    COMMERCE_SECTIONS,
    COMMERCE_SLOT_TYPE_OPTIONS,
    commerceSectionMeta,
    formatSeconds,
    normalizeMediaKindValue,
    normalizeScriptSectionValue,
    versionAIInsertions,
    versionOralScript,
    versionVideoSlots,
} from "./commerce-workbench-shared";

const FIELD_CLASS =
    "w-full rounded-md border border-input bg-background px-2 py-1 text-[var(--fs-caption)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none disabled:opacity-60";
const TEXTAREA_CLASS = `${FIELD_CLASS} resize-y leading-relaxed`;

const MEDIA_KIND_OPTIONS: Array<{ value: CommerceMediaKind; label: string }> = [
    { value: "video", label: "AI 视频" },
    { value: "image", label: "AI 图片" },
];

export type CommercePlanEditorProps = {
    version: CommerceScriptVersion;
    onChange: (next: CommerceScriptVersion) => void;
    disabled?: boolean;
};

function FieldLabel({ htmlFor, children }: { htmlFor?: string; children: ReactNode }) {
    return (
        <label htmlFor={htmlFor} className="block text-[var(--fs-caption)] font-medium text-muted-foreground">
            {children}
        </label>
    );
}

export function CommercePlanEditor({ version, onChange, disabled = false }: CommercePlanEditorProps) {
    const slots = versionVideoSlots(version);
    const insertions = versionAIInsertions(version);
    const oralScript = versionOralScript(version);
    const validationError = versionValidationError(version);

    function handleShotChange(index: number, patch: Partial<CommerceScriptShot>) {
        onChange(updateVersionShot(version, index, patch));
    }

    return (
        <div className="space-y-4">
            <section className="space-y-2 rounded-lg border border-border bg-surface-secondary p-3">
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                    <div className="space-y-1">
                        <FieldLabel htmlFor={`plan-name-${version.id}`}>方案名称</FieldLabel>
                        <input
                            id={`plan-name-${version.id}`}
                            type="text"
                            value={version.name}
                            disabled={disabled}
                            onChange={(event) => onChange(updateVersionMeta(version, { name: event.target.value }))}
                            className={FIELD_CLASS}
                            placeholder="例如：通勤油皮反差实测版"
                        />
                    </div>
                    <div className="space-y-1">
                        <FieldLabel htmlFor={`plan-angle-${version.id}`}>切入角度</FieldLabel>
                        <input
                            id={`plan-angle-${version.id}`}
                            type="text"
                            value={version.angle}
                            disabled={disabled}
                            onChange={(event) => onChange(updateVersionMeta(version, { angle: event.target.value }))}
                            className={FIELD_CLASS}
                            placeholder="例如：强反差开场 + 实测证明"
                        />
                    </div>
                </div>
                <div className="space-y-1">
                    <FieldLabel htmlFor={`plan-summary-${version.id}`}>版本摘要</FieldLabel>
                    <textarea
                        id={`plan-summary-${version.id}`}
                        rows={2}
                        value={version.summary}
                        disabled={disabled}
                        onChange={(event) => onChange(updateVersionMeta(version, { summary: event.target.value }))}
                        className={TEXTAREA_CLASS}
                        placeholder="这套方案的差异化策略与适合的达人风格"
                    />
                </div>
            </section>

            {validationError ? (
                <Callout tone="warning" title="方案待完善">
                    {validationError}
                </Callout>
            ) : null}

            <section className="space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h4 className="flex items-center gap-1.5 text-[var(--fs-body)] font-medium text-foreground">
                        <FileText className="size-4 text-primary" aria-hidden />
                        脚本一 · 达人口播文案脚本
                    </h4>
                    <span className="text-[var(--fs-caption)] text-muted-foreground">可直接照着念的口播成稿</span>
                </div>
                <textarea
                    id={`plan-oral-script-${version.id}`}
                    aria-label="达人口播文案脚本"
                    rows={8}
                    value={oralScript}
                    disabled={disabled}
                    onChange={(event) => onChange(updateVersionOralScript(version, event.target.value))}
                    className={TEXTAREA_CLASS}
                    placeholder="输入或修改完整口播文案，可用括号标注画面提示。"
                />
            </section>

            <section className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <h4 className="text-[var(--fs-body)] font-medium text-foreground">脚本二 · 达人拍摄视频执行脚本</h4>
                    <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                        {version.shots.length} 个分镜 · {slots.length} 个视频槽位 · 总时长 {formatSeconds(version.durationSec)}
                    </span>
                </div>

                <div className="space-y-2">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <h5 className="text-[var(--fs-caption)] font-medium text-muted-foreground">分镜安排</h5>
                        <button
                            type="button"
                            onClick={() => onChange(addVersionShot(version))}
                            disabled={disabled}
                            className="inline-flex items-center gap-1 rounded-md border border-border bg-surface px-2.5 py-1 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover disabled:opacity-50"
                        >
                            <Plus className="size-3.5" aria-hidden />
                            添加分镜
                        </button>
                    </div>
                    <div className="overflow-x-auto rounded-lg border border-border">
                        <table className="w-full min-w-[960px] border-collapse text-left text-[var(--fs-caption)]">
                            <thead className="bg-surface-secondary text-muted-foreground">
                                <tr>
                                    <th scope="col" className="whitespace-nowrap px-2 py-2 font-medium">镜号</th>
                                    <th scope="col" className="whitespace-nowrap px-2 py-2 font-medium">段落</th>
                                    <th scope="col" className="whitespace-nowrap px-2 py-2 font-medium">时长(秒)</th>
                                    <th scope="col" className="whitespace-nowrap px-2 py-2 font-medium">槽位类型</th>
                                    <th scope="col" className="min-w-36 px-2 py-2 font-medium">景别运镜</th>
                                    <th scope="col" className="min-w-44 px-2 py-2 font-medium">画面动作</th>
                                    <th scope="col" className="min-w-44 px-2 py-2 font-medium">台词</th>
                                    <th scope="col" className="min-w-32 px-2 py-2 font-medium">花字 / 音效 / 证书</th>
                                    <th scope="col" className="w-12 px-2 py-2 font-medium">
                                        <span className="sr-only">操作</span>
                                    </th>
                                </tr>
                            </thead>
                            <tbody className="divide-y divide-border bg-surface">
                                {version.shots.map((shot, index) => {
                                    const section = normalizeScriptSectionValue(shot.section, index, version.shots.length);
                                    const slot = slots.find((item) => item.shotNo === shot.shotNo) ?? slots[index];
                                    return (
                                        <tr key={`${version.id}-shot-${index}`} className="align-top">
                                            <td className="px-2 py-2">
                                                <input
                                                    aria-label={`镜号 ${index + 1}`}
                                                    type="text"
                                                    value={shot.shotNo}
                                                    disabled={disabled}
                                                    onChange={(event) => handleShotChange(index, { shotNo: event.target.value })}
                                                    className={`${FIELD_CLASS} w-16 tabular-nums`}
                                                />
                                                <div className="mt-1 whitespace-nowrap text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                                    {slot?.timeRange || "—"}
                                                </div>
                                            </td>
                                            <td className="px-2 py-2">
                                                <select
                                                    aria-label={`第 ${index + 1} 镜段落`}
                                                    value={section}
                                                    disabled={disabled}
                                                    onChange={(event) =>
                                                        handleShotChange(index, {
                                                            section: event.target.value as CommerceScriptShot["section"],
                                                        })
                                                    }
                                                    className={FIELD_CLASS}
                                                >
                                                    {COMMERCE_SECTIONS.map((item) => (
                                                        <option key={item.section} value={item.section}>
                                                            {item.shortLabel}
                                                        </option>
                                                    ))}
                                                </select>
                                            </td>
                                            <td className="px-2 py-2">
                                                <input
                                                    aria-label={`第 ${index + 1} 镜时长`}
                                                    type="number"
                                                    min={1}
                                                    max={180}
                                                    step={1}
                                                    value={shot.durationSec}
                                                    disabled={disabled}
                                                    onChange={(event) =>
                                                        handleShotChange(index, {
                                                            durationSec: Number(event.target.value) || 1,
                                                        })
                                                    }
                                                    className={`${FIELD_CLASS} w-20 tabular-nums`}
                                                />
                                            </td>
                                            <td className="px-2 py-2">
                                                <select
                                                    aria-label={`第 ${index + 1} 镜槽位类型`}
                                                    value={shot.slotType || slot?.slotType || "live_action"}
                                                    disabled={disabled}
                                                    onChange={(event) =>
                                                        handleShotChange(index, {
                                                            slotType: event.target.value as CommerceScriptShot["slotType"],
                                                        })
                                                    }
                                                    className={FIELD_CLASS}
                                                >
                                                    {COMMERCE_SLOT_TYPE_OPTIONS.map((option) => (
                                                        <option key={option.value} value={option.value}>
                                                            {option.label}
                                                        </option>
                                                    ))}
                                                </select>
                                            </td>
                                            <td className="px-2 py-2">
                                                <textarea
                                                    aria-label={`第 ${index + 1} 镜景别运镜`}
                                                    rows={2}
                                                    value={shot.camera}
                                                    disabled={disabled}
                                                    onChange={(event) => handleShotChange(index, { camera: event.target.value })}
                                                    className={TEXTAREA_CLASS}
                                                />
                                            </td>
                                            <td className="px-2 py-2">
                                                <textarea
                                                    aria-label={`第 ${index + 1} 镜画面动作`}
                                                    rows={2}
                                                    value={shot.action}
                                                    disabled={disabled}
                                                    onChange={(event) => handleShotChange(index, { action: event.target.value })}
                                                    className={TEXTAREA_CLASS}
                                                />
                                            </td>
                                            <td className="px-2 py-2">
                                                <textarea
                                                    aria-label={`第 ${index + 1} 镜台词`}
                                                    rows={2}
                                                    value={shot.spokenText}
                                                    disabled={disabled}
                                                    onChange={(event) => handleShotChange(index, { spokenText: event.target.value })}
                                                    className={TEXTAREA_CLASS}
                                                />
                                            </td>
                                            <td className="px-2 py-2">
                                                <input
                                                    aria-label={`第 ${index + 1} 镜花字音效`}
                                                    type="text"
                                                    value={shot.overlayHint}
                                                    disabled={disabled}
                                                    onChange={(event) => handleShotChange(index, { overlayHint: event.target.value })}
                                                    className={FIELD_CLASS}
                                                />
                                                <input
                                                    aria-label={`第 ${index + 1} 镜音效`}
                                                    type="text"
                                                    value={shot.soundEffect ?? ""}
                                                    disabled={disabled}
                                                    onChange={(event) => handleShotChange(index, { soundEffect: event.target.value })}
                                                    placeholder="音效（可选）"
                                                    className={`${FIELD_CLASS} mt-1`}
                                                />
                                                <input
                                                    aria-label={`第 ${index + 1} 镜证书位置`}
                                                    type="text"
                                                    value={shot.certificateNote ?? ""}
                                                    disabled={disabled}
                                                    onChange={(event) => handleShotChange(index, { certificateNote: event.target.value })}
                                                    placeholder="证书/检测报告位置（可选）"
                                                    className={`${FIELD_CLASS} mt-1`}
                                                />
                                            </td>
                                            <td className="px-2 py-2">
                                                <button
                                                    type="button"
                                                    aria-label={`删除第 ${index + 1} 镜`}
                                                    title={version.shots.length <= 1 ? "至少保留一个分镜" : "删除分镜"}
                                                    disabled={disabled || version.shots.length <= 1}
                                                    onClick={() => onChange(removeVersionShot(version, index))}
                                                    className="inline-flex size-7 items-center justify-center rounded-md border border-border bg-surface text-muted-foreground transition-colors hover:bg-surface-hover hover:text-foreground disabled:cursor-not-allowed disabled:opacity-40"
                                                >
                                                    <Trash2 className="size-3.5" aria-hidden />
                                                </button>
                                            </td>
                                        </tr>
                                    );
                                })}
                            </tbody>
                        </table>
                    </div>
                </div>

                <div className="space-y-2">
                    <h5 className="text-[var(--fs-caption)] font-medium text-muted-foreground">槽位规划（时间轴）</h5>
                    <CommercePlanTimeline version={version} />
                    <div className="grid grid-cols-1 gap-2 lg:grid-cols-2">
                        {slots.map((slot) => {
                            const meta = commerceSectionMeta(slot.section);
                            const slotTypeLabel =
                                COMMERCE_SLOT_TYPE_OPTIONS.find((option) => option.value === slot.slotType)?.label ??
                                "真人实拍";
                            return (
                                <div key={slot.id} className="space-y-2 rounded-lg border border-border bg-surface-secondary p-3">
                                    <div className="flex flex-wrap items-center gap-2">
                                        <span className="rounded-md border border-border bg-surface px-1.5 py-0.5 text-[var(--fs-caption)] font-medium tabular-nums text-foreground">
                                            {slot.timeRange}
                                        </span>
                                        <span className="text-[var(--fs-caption)] font-medium tabular-nums text-muted-foreground">
                                            槽位 {slot.order} · 镜号 {slot.shotNo}
                                        </span>
                                        <span className={cn("inline-flex rounded-md border px-1.5 py-0.5 text-[var(--fs-caption)] font-medium", meta.badgeClass)}>
                                            {meta.shortLabel}
                                        </span>
                                        <span className="inline-flex items-center gap-1 rounded-md border border-border bg-surface px-1.5 py-0.5 text-[var(--fs-caption)] font-medium text-foreground">
                                            {slot.slotType === "ai_generated" ? <Sparkles className="size-3 text-status-warning" aria-hidden /> : null}
                                            {slotTypeLabel}
                                        </span>
                                        <span className="ml-auto text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                                            {formatSeconds(slot.durationSec)}
                                        </span>
                                    </div>
                                    <div className="space-y-1">
                                        <FieldLabel htmlFor={`slot-title-${slot.id}`}>这一段放什么视频</FieldLabel>
                                        <input
                                            id={`slot-title-${slot.id}`}
                                            type="text"
                                            value={slot.title}
                                            disabled={disabled}
                                            onChange={(event) =>
                                                onChange(updateVersionSlot(version, slot.id, { title: event.target.value }))
                                            }
                                            className={FIELD_CLASS}
                                            placeholder="例如：达人素颜吐槽开场"
                                        />
                                    </div>
                                    <div className="space-y-1">
                                        <FieldLabel htmlFor={`slot-desc-${slot.id}`}>画面 / 拍摄说明</FieldLabel>
                                        <textarea
                                            id={`slot-desc-${slot.id}`}
                                            rows={2}
                                            value={slot.description}
                                            disabled={disabled}
                                            onChange={(event) =>
                                                onChange(updateVersionSlot(version, slot.id, { description: event.target.value }))
                                            }
                                            className={TEXTAREA_CLASS}
                                            placeholder="这一段时间轴的画面内容、动作或素材要求"
                                        />
                                    </div>
                                    {slot.slotType === "ai_generated" ? (
                                        <p className="rounded-md border border-status-warning/30 bg-surface p-2 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                            该槽位为 AI 生成槽位，AI 风格、媒体类型与提示词请在下方「AI 元素植入」中编辑。
                                        </p>
                                    ) : null}
                                </div>
                            );
                        })}
                    </div>
                </div>

                <div className="space-y-2">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <h5 className="flex items-center gap-1.5 text-[var(--fs-caption)] font-medium text-muted-foreground">
                            <Sparkles className="size-3.5 text-status-warning" aria-hidden />
                            AI 元素植入
                        </h5>
                        <span className="text-[var(--fs-caption)] text-muted-foreground">
                            共 {insertions.length} 处 AI 元素，将自动进入阶段 3 分镜槽位
                        </span>
                    </div>
                    {insertions.length === 0 ? (
                        <div className="rounded-lg border border-dashed border-border p-3 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                            尚未配置 AI 元素植入。请在「分镜安排」中把某个镜头的槽位类型改为「AI 风格化生成」，即可在开头钩子、卖点证明或促销钩子等位置插入 AI 画面。
                        </div>
                    ) : (
                        <div className="space-y-2">
                            {insertions.map((insertion) => {
                                const slot = slots.find(
                                    (item) => item.id === insertion.slotId || item.shotNo === insertion.shotNo,
                                );
                                const positionOptions = COMMERCE_AI_POSITION_OPTIONS.some(
                                    (option) => option.value === insertion.position,
                                )
                                    ? COMMERCE_AI_POSITION_OPTIONS
                                    : [
                                          ...COMMERCE_AI_POSITION_OPTIONS,
                                          { value: insertion.position, label: insertion.positionLabel || insertion.position },
                                      ];
                                const styleOptions = COMMERCE_AI_STYLE_OPTIONS.some(
                                    (option) => option.value === insertion.style,
                                )
                                    ? COMMERCE_AI_STYLE_OPTIONS
                                    : [
                                          ...COMMERCE_AI_STYLE_OPTIONS,
                                          { value: insertion.style, label: insertion.styleLabel || insertion.style },
                                      ];
                                const mediaKind = normalizeMediaKindValue(insertion.mediaKind) || "video";
                                return (
                                    <div
                                        key={insertion.id}
                                        className="space-y-2 rounded-lg border border-status-warning/35 bg-status-warning/5 p-3"
                                    >
                                        <div className="flex flex-wrap items-center gap-2 text-[var(--fs-caption)] text-muted-foreground">
                                            <span className="font-medium text-foreground">AI 元素 #{insertion.shotNo || slot?.shotNo || "—"}</span>
                                            {slot ? (
                                                <span className="tabular-nums">
                                                    对应槽位 {slot.order} · {slot.timeRange}
                                                </span>
                                            ) : null}
                                            <span className="ml-auto tabular-nums">约 {formatSeconds(insertion.durationSec)}</span>
                                        </div>
                                        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                                            <div className="space-y-1">
                                                <FieldLabel htmlFor={`ai-position-${insertion.id}`}>植入位置</FieldLabel>
                                                <select
                                                    id={`ai-position-${insertion.id}`}
                                                    value={insertion.position}
                                                    disabled={disabled}
                                                    onChange={(event) =>
                                                        onChange(
                                                            updateVersionAIInsertion(version, insertion.id, {
                                                                position: event.target.value,
                                                            }),
                                                        )
                                                    }
                                                    className={FIELD_CLASS}
                                                >
                                                    {positionOptions.map((option) => (
                                                        <option key={option.value} value={option.value}>
                                                            {option.label}
                                                        </option>
                                                    ))}
                                                </select>
                                            </div>
                                            <div className="space-y-1">
                                                <FieldLabel htmlFor={`ai-style-${insertion.id}`}>AI 画面风格</FieldLabel>
                                                <select
                                                    id={`ai-style-${insertion.id}`}
                                                    value={insertion.style}
                                                    disabled={disabled}
                                                    onChange={(event) =>
                                                        onChange(
                                                            updateVersionAIInsertion(version, insertion.id, {
                                                                style: event.target.value,
                                                            }),
                                                        )
                                                    }
                                                    className={FIELD_CLASS}
                                                >
                                                    {styleOptions.map((option) => (
                                                        <option key={option.value} value={option.value}>
                                                            {option.label}
                                                        </option>
                                                    ))}
                                                </select>
                                            </div>
                                            <div className="space-y-1">
                                                <FieldLabel htmlFor={`ai-media-${insertion.id}`}>媒体类型</FieldLabel>
                                                <select
                                                    id={`ai-media-${insertion.id}`}
                                                    value={mediaKind}
                                                    disabled={disabled}
                                                    onChange={(event) =>
                                                        onChange(
                                                            updateVersionAIInsertion(version, insertion.id, {
                                                                mediaKind: event.target.value as CommerceMediaKind,
                                                            }),
                                                        )
                                                    }
                                                    className={FIELD_CLASS}
                                                >
                                                    {MEDIA_KIND_OPTIONS.map((option) => (
                                                        <option key={option.value} value={option.value}>
                                                            {option.label}
                                                        </option>
                                                    ))}
                                                </select>
                                            </div>
                                            <div className="space-y-1">
                                                <FieldLabel htmlFor={`ai-duration-${insertion.id}`}>AI 片段时长(秒)</FieldLabel>
                                                <input
                                                    id={`ai-duration-${insertion.id}`}
                                                    type="number"
                                                    min={1}
                                                    max={180}
                                                    step={1}
                                                    value={insertion.durationSec}
                                                    disabled={disabled}
                                                    onChange={(event) =>
                                                        onChange(
                                                            updateVersionAIInsertion(version, insertion.id, {
                                                                durationSec: Number(event.target.value) || 1,
                                                            }),
                                                        )
                                                    }
                                                    className={`${FIELD_CLASS} tabular-nums`}
                                                />
                                            </div>
                                        </div>
                                        <div className="space-y-1">
                                            <FieldLabel htmlFor={`ai-title-${insertion.id}`}>AI 元素标题</FieldLabel>
                                            <input
                                                id={`ai-title-${insertion.id}`}
                                                type="text"
                                                value={insertion.title}
                                                disabled={disabled}
                                                onChange={(event) =>
                                                    onChange(
                                                        updateVersionAIInsertion(version, insertion.id, {
                                                            title: event.target.value,
                                                        }),
                                                    )
                                                }
                                                className={FIELD_CLASS}
                                                placeholder="例如：开头反差 AI 钩子"
                                            />
                                        </div>
                                        <div className="space-y-1">
                                            <FieldLabel htmlFor={`ai-reason-${insertion.id}`}>为什么放这里</FieldLabel>
                                            <textarea
                                                id={`ai-reason-${insertion.id}`}
                                                rows={2}
                                                value={insertion.reason}
                                                disabled={disabled}
                                                onChange={(event) =>
                                                    onChange(
                                                        updateVersionAIInsertion(version, insertion.id, {
                                                            reason: event.target.value,
                                                        }),
                                                    )
                                                }
                                                className={TEXTAREA_CLASS}
                                                placeholder="说明该位置插入 AI 画面的目的，如强化开头停留、促销钩子转化等"
                                            />
                                        </div>
                                        <div className="space-y-1">
                                            <FieldLabel htmlFor={`ai-prompt-${insertion.id}`}>AI 画面提示词</FieldLabel>
                                            <textarea
                                                id={`ai-prompt-${insertion.id}`}
                                                rows={3}
                                                value={insertion.prompt}
                                                disabled={disabled}
                                                onChange={(event) =>
                                                    onChange(
                                                        updateVersionAIInsertion(version, insertion.id, {
                                                            prompt: event.target.value,
                                                        }),
                                                    )
                                                }
                                                className={TEXTAREA_CLASS}
                                                placeholder="描述 AI 生成的画面主体、场景、镜头运动与风格"
                                            />
                                        </div>
                                    </div>
                                );
                            })}
                        </div>
                    )}
                </div>
            </section>
        </div>
    );
}

export default CommercePlanEditor;
