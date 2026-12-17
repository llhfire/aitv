import { cn } from "@/lib/utils";
import type { DramaCharacter, DramaScript, DramaSegment } from "@/services/api/creative-oneclick";

const INPUT_CLASS =
    "w-full rounded-lg border border-input bg-background px-3 py-1.5 text-[var(--fs-body)] text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none";

export function DramaScriptEditor({
    script,
    onChange,
    disabled = false,
}: {
    script: DramaScript;
    onChange: (next: DramaScript) => void;
    disabled?: boolean;
}) {
    function updateCharacter(index: number, patch: Partial<DramaCharacter>) {
        const characters = script.characters.map((item, idx) => (idx === index ? { ...item, ...patch } : item));
        onChange({ ...script, characters });
    }

    function updateSegment(index: number, patch: Partial<DramaSegment>) {
        const segments = script.segments.map((item, idx) => (idx === index ? { ...item, ...patch } : item));
        onChange({ ...script, segments });
    }

    function toggleCast(segmentIndex: number, characterKey: string) {
        const current = script.segments[segmentIndex]?.cast ?? [];
        const nextCast = current.includes(characterKey)
            ? current.filter((key) => key !== characterKey)
            : [...current, characterKey];
        updateSegment(segmentIndex, { cast: nextCast });
    }

    return (
        <div className="space-y-5">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                    <label htmlFor="drama-script-title" className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground">
                        短剧标题
                    </label>
                    <input
                        id="drama-script-title"
                        disabled={disabled}
                        value={script.title}
                        onChange={(e) => onChange({ ...script, title: e.target.value })}
                        className={INPUT_CLASS}
                    />
                </div>
                <div>
                    <label htmlFor="drama-script-setting" className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground">
                        故事背景与氛围
                    </label>
                    <input
                        id="drama-script-setting"
                        disabled={disabled}
                        value={script.setting}
                        onChange={(e) => onChange({ ...script, setting: e.target.value })}
                        className={INPUT_CLASS}
                    />
                </div>
            </div>

            <div>
                <label htmlFor="drama-scene-prompt" className="mb-1 block text-[var(--fs-caption)] font-medium text-foreground">
                    主场景全景提示词（用于生成场景底图）
                </label>
                <textarea
                    id="drama-scene-prompt"
                    rows={2}
                    disabled={disabled}
                    value={script.sceneImagePrompt}
                    onChange={(e) => onChange({ ...script, sceneImagePrompt: e.target.value })}
                    className={INPUT_CLASS}
                />
            </div>

            <div className="space-y-2.5">
                <div className="flex items-center justify-between">
                    <h3 className="text-[var(--fs-body)] font-semibold text-foreground">角色设定（{script.characters.length} 人）</h3>
                    <span className="text-[var(--fs-caption)] text-muted-foreground">修改外观后，定妆图将按新描述生成</span>
                </div>
                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                    {script.characters.map((character, index) => (
                        <div key={character.key} className="space-y-2 rounded-xl border border-border bg-surface-secondary/50 p-3.5">
                            <div className="flex items-center justify-between gap-2">
                                <input
                                    aria-label={`角色 ${index + 1} 名称`}
                                    disabled={disabled}
                                    value={character.name}
                                    onChange={(e) => updateCharacter(index, { name: e.target.value })}
                                    className={cn(INPUT_CLASS, "font-medium")}
                                />
                                <span className="shrink-0 rounded bg-surface px-2 py-1 font-mono text-[var(--fs-caption)] text-muted-foreground">
                                    {character.key}
                                </span>
                            </div>
                            <input
                                aria-label={`角色 ${character.name} 人设`}
                                disabled={disabled}
                                value={character.persona}
                                onChange={(e) => updateCharacter(index, { persona: e.target.value })}
                                placeholder="性格与身份设定"
                                className={INPUT_CLASS}
                            />
                            <textarea
                                aria-label={`角色 ${character.name} 外观描述`}
                                rows={2}
                                disabled={disabled}
                                value={character.appearance}
                                onChange={(e) => updateCharacter(index, { appearance: e.target.value })}
                                placeholder="服装、发型、年龄与外貌特征"
                                className={INPUT_CLASS}
                            />
                        </div>
                    ))}
                </div>
            </div>

            <div className="space-y-2.5">
                <div className="flex items-center justify-between">
                    <h3 className="text-[var(--fs-body)] font-semibold text-foreground">分镜脚本（共 {script.segments.length} 镜）</h3>
                    <span className="text-[var(--fs-caption)] text-muted-foreground">支持逐镜调整动作、台词、出场角色与时长</span>
                </div>
                <div className="space-y-3">
                    {script.segments.map((segment, index) => (
                        <div key={index} className="space-y-2.5 rounded-xl border border-border bg-surface-secondary/40 p-3.5">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <span className="text-[var(--fs-body)] font-semibold text-foreground">第 {index + 1} 镜</span>
                                <div className="flex flex-wrap items-center gap-3 text-[var(--fs-caption)]">
                                    <label className="inline-flex items-center gap-1.5 text-muted-foreground">
                                        时长
                                        <input
                                            type="number"
                                            min={4}
                                            max={15}
                                            disabled={disabled}
                                            value={segment.durationSec}
                                            onChange={(e) =>
                                                updateSegment(index, {
                                                    durationSec: Math.min(15, Math.max(4, Number(e.target.value) || 8)),
                                                })
                                            }
                                            className="w-16 rounded border border-input bg-background px-2 py-0.5 text-foreground tabular-nums"
                                        />
                                        秒
                                    </label>
                                    <label className="inline-flex cursor-pointer items-center gap-1.5 text-foreground">
                                        <input
                                            type="checkbox"
                                            disabled={disabled}
                                            checked={segment.product}
                                            onChange={(e) => updateSegment(index, { product: e.target.checked })}
                                        />
                                        带入产品图
                                    </label>
                                </div>
                            </div>

                            {script.characters.length > 0 ? (
                                <div className="flex flex-wrap items-center gap-1.5">
                                    <span className="text-[var(--fs-caption)] text-muted-foreground">出场角色：</span>
                                    {script.characters.map((person) => {
                                        const inCast = segment.cast.includes(person.key);
                                        return (
                                            <button
                                                key={person.key}
                                                type="button"
                                                disabled={disabled}
                                                aria-pressed={inCast}
                                                onClick={() => toggleCast(index, person.key)}
                                                className={cn(
                                                    "rounded-full border px-2.5 py-0.5 text-[var(--fs-caption)] transition-colors",
                                                    inCast
                                                        ? "border-primary bg-primary/12 font-medium text-primary"
                                                        : "border-border bg-surface text-muted-foreground hover:text-foreground",
                                                )}
                                            >
                                                {person.name}
                                            </button>
                                        );
                                    })}
                                </div>
                            ) : null}

                            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                                <div>
                                    <span className="mb-1 block text-[var(--fs-caption)] text-muted-foreground">景别与场景</span>
                                    <textarea
                                        rows={2}
                                        disabled={disabled}
                                        value={segment.scene}
                                        onChange={(e) => updateSegment(index, { scene: e.target.value })}
                                        className={INPUT_CLASS}
                                    />
                                </div>
                                <div>
                                    <span className="mb-1 block text-[var(--fs-caption)] text-muted-foreground">人物动作与运镜</span>
                                    <textarea
                                        rows={2}
                                        disabled={disabled}
                                        value={segment.action}
                                        onChange={(e) => updateSegment(index, { action: e.target.value })}
                                        className={INPUT_CLASS}
                                    />
                                </div>
                            </div>

                            <div>
                                <span className="mb-1 block text-[var(--fs-caption)] text-muted-foreground">台词与音效</span>
                                <input
                                    disabled={disabled}
                                    value={segment.dialogue}
                                    onChange={(e) => updateSegment(index, { dialogue: e.target.value })}
                                    placeholder="无对白可留空"
                                    className={INPUT_CLASS}
                                />
                            </div>
                        </div>
                    ))}
                </div>
            </div>
        </div>
    );
}
