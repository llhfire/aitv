import { useId } from "react";
import { cn } from "@/lib/utils";
import { formatJobMode } from "@/components/creative/creative-job-meta";

const modes = {
    replica: "只需一条原片和一张商品图。自动拆镜、替换包装、逐镜复核，全部通过后合成原声整片。",
    reference: "参考多条视频的运镜和节奏生成新片，可自选画幅与时长。",
    edit: "按指令修改人物、物体或场景，可添加参考音频、遮罩与校正视频。",
};

export type ReferenceMode = keyof typeof modes;

export function restoreMode(mode?: string): ReferenceMode {
    return mode === "edit" || mode === "replica" ? mode : "reference";
}

export function ReferenceModes({ mode, disabled, onChange }: {
    mode: ReferenceMode;
    disabled: boolean;
    onChange: (value: ReferenceMode) => void;
}) {
    const id = useId();
    return (
        <fieldset className="min-w-0" disabled={disabled}>
            <legend className="mb-3 text-[var(--fs-body-lg)] font-semibold text-foreground">选择创作模式</legend>
            <div className="grid gap-2">
                {(Object.keys(modes) as ReferenceMode[]).map((value) => (
                    <div key={value} className={cn(
                        "flex items-baseline gap-3 rounded-lg border px-3",
                        mode === value ? "border-primary bg-primary/8" : "border-border bg-surface hover:bg-surface-hover",
                    )}>
                        <input
                            type="radio" name="referenceMode" id={id + value} value={value}
                            checked={mode === value} onChange={() => onChange(value)}
                            className="accent-primary"
                        />
                        <label className="flex-1 cursor-pointer py-3 text-[var(--fs-body)] font-medium text-foreground" htmlFor={id + value}>
                            {formatJobMode("ad-reference", value)}
                            <span className="mt-1 block text-[var(--fs-caption)] font-normal text-muted-foreground">{modes[value]}</span>
                        </label>
                    </div>
                ))}
            </div>
        </fieldset>
    );
}

export function replicaRequest(video: string[], products: string[], productNote: string, extraNote: string, enhanced = false) {
    if (video.length !== 1 || !video[0]) return { error: "请选择一条要复刻的原片。" } as const;
    if (products.length !== 1 || !products[0]) return { error: "请选择一张新包装商品图。" } as const;
    return {
        input: {
            referenceMode: "replica", referenceVideo: video[0], productRefs: products,
            ...(enhanced ? { replicaEnhanced: true } : {}),
            productNote: productNote.trim(), extraNote: extraNote.trim(),
        },
    } as const;
}
