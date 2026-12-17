import { Button } from "antd";
import { Clapperboard, Film, Image as ImageIcon, Layers, RefreshCw, Sparkles } from "lucide-react";

import { Callout } from "@/components/ui/product/callout";
import type { DramaOperation, DramaScript } from "@/services/api/creative-oneclick";
import { resourceFileUrl } from "@/services/api/resources";

export type DramaAssetState = {
    characters: Record<string, string>;
    scene: string;
    shots: string[];
};

export function DramaAssetsStep({
    script,
    assets,
    serviceReady,
    busy,
    onRunOperation,
    onClearCharacter,
    onClearScene,
    onNextStep,
}: {
    script: DramaScript;
    assets: DramaAssetState;
    serviceReady: boolean;
    busy: boolean;
    onRunOperation: (operation: DramaOperation, target?: string) => void;
    onClearCharacter: (key: string) => void;
    onClearScene: () => void;
    onNextStep: () => void;
}) {
    const missingChars = script.characters.filter((c) => !assets.characters[c.key]).length;
    const assetsComplete = missingChars === 0 && Boolean(assets.scene);

    return (
        <section className="space-y-5 rounded-xl border border-border bg-surface p-5">
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">角色定妆与主场景底图</h2>
                    <p className="mt-1 text-[var(--fs-caption)] text-muted-foreground">
                        先确认人物和主场景画风一致，再生成分镜视频；不满意的单张定妆或场景可单独重绘，不会重复扣费已有资产。
                    </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                    <Button
                        type={assetsComplete ? "default" : "primary"}
                        disabled={!serviceReady || busy || assetsComplete}
                        icon={<ImageIcon className="size-4" />}
                        onClick={() => onRunOperation("assets")}
                    >
                        {assetsComplete ? "定妆与场景已齐全" : "生成缺失定妆与场景"}
                    </Button>
                    <Button
                        type="primary"
                        disabled={!serviceReady || busy}
                        icon={<Sparkles className="size-4" />}
                        onClick={() => onRunOperation("all")}
                    >
                        一键全自动出片
                    </Button>
                </div>
            </div>

            {assetsComplete ? (
                <Callout
                    tone="success"
                    title="所有角色定妆图与主场景图已就绪"
                    action={
                        <Button size="small" type="primary" onClick={onNextStep}>
                            进入步骤 4：分镜与拼接
                        </Button>
                    }
                >
                    你可以检查下方定妆与场景图，若满意可直接前往分镜视频生成，也可对任意单张点“重绘”。
                </Callout>
            ) : null}

            <div className="space-y-2.5">
                <h3 className="text-[var(--fs-body)] font-semibold text-foreground">主场景全景图</h3>
                <div className="grid grid-cols-1 gap-4 rounded-xl border border-border bg-surface-secondary/40 p-4 sm:grid-cols-[200px_minmax(0,1fr)]">
                    <div className="flex h-36 items-center justify-center overflow-hidden rounded-lg border border-border bg-background">
                        {assets.scene ? (
                            <img src={resourceFileUrl(assets.scene)} alt="主场景图" className="h-full w-full object-cover" />
                        ) : (
                            <span className="text-[var(--fs-caption)] text-muted-foreground">尚未生成主场景图</span>
                        )}
                    </div>
                    <div className="flex flex-col justify-between gap-3">
                        <p className="text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                            {script.sceneImagePrompt || script.setting || "将按短剧设定自动生成无人物场景全景底图。"}
                        </p>
                        <div className="flex flex-wrap gap-2">
                            <Button
                                size="small"
                                disabled={!serviceReady || busy}
                                icon={<RefreshCw className="size-3.5" />}
                                onClick={() => onRunOperation("scene")}
                            >
                                {assets.scene ? "重绘主场景" : "单独生成主场景"}
                            </Button>
                            {assets.scene ? (
                                <Button size="small" disabled={busy} onClick={onClearScene}>
                                    移除绑定
                                </Button>
                            ) : null}
                        </div>
                    </div>
                </div>
            </div>

            <div className="space-y-2.5">
                <h3 className="text-[var(--fs-body)] font-semibold text-foreground">角色定妆图（{script.characters.length} 人）</h3>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
                    {script.characters.map((person) => {
                        const resourceId = assets.characters[person.key] || "";
                        return (
                            <div key={person.key} className="flex flex-col overflow-hidden rounded-xl border border-border bg-surface-secondary/40">
                                <div className="flex h-48 items-center justify-center overflow-hidden bg-background">
                                    {resourceId ? (
                                        <img src={resourceFileUrl(resourceId)} alt={person.name} className="h-full w-full object-cover" />
                                    ) : (
                                        <span className="px-3 text-center text-[var(--fs-caption)] text-muted-foreground">
                                            待生成角色定妆
                                        </span>
                                    )}
                                </div>
                                <div className="flex flex-1 flex-col justify-between gap-2.5 p-3">
                                    <div>
                                        <p className="text-[var(--fs-body)] font-semibold text-foreground">{person.name}</p>
                                        <p className="mt-0.5 line-clamp-2 text-[var(--fs-caption)] text-muted-foreground">
                                            {person.appearance || person.persona}
                                        </p>
                                    </div>
                                    <div className="flex flex-wrap gap-1.5">
                                        <Button
                                            size="small"
                                            disabled={!serviceReady || busy}
                                            icon={<RefreshCw className="size-3.5" />}
                                            onClick={() => onRunOperation("character", person.key)}
                                        >
                                            {resourceId ? "重绘" : "生成定妆"}
                                        </Button>
                                        {resourceId ? (
                                            <Button size="small" disabled={busy} onClick={() => onClearCharacter(person.key)}>
                                                清除
                                            </Button>
                                        ) : null}
                                    </div>
                                </div>
                            </div>
                        );
                    })}
                </div>
            </div>
        </section>
    );
}

export function DramaShotsAndComposeStep({
    script,
    assets,
    serviceReady,
    busy,
    onRunOperation,
    onBackToAssets,
}: {
    script: DramaScript;
    assets: DramaAssetState;
    serviceReady: boolean;
    busy: boolean;
    onRunOperation: (operation: DramaOperation, target?: string) => void;
    onBackToAssets: () => void;
}) {
    const missingChars = script.characters.filter((c) => !assets.characters[c.key]).length;
    const assetsReady = missingChars === 0 && Boolean(assets.scene);
    const completedShots = script.segments.filter((_, idx) => Boolean(assets.shots[idx])).length;
    const allShotsReady = script.segments.length > 0 && completedShots === script.segments.length;
    const charNameByKey = new Map(script.characters.map((c) => [c.key, c.name]));

    return (
        <section className="space-y-5 rounded-xl border border-border bg-surface p-5">
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <h2 className="text-[var(--fs-body-lg)] font-semibold text-foreground">
                        分镜视频与成片拼接（已就绪 {completedShots} / {script.segments.length} 镜）
                    </h2>
                    <p className="mt-1 text-[var(--fs-caption)] text-muted-foreground">
                        支持单镜独立生成/返工，或直接补齐全部缺失分镜并自动通过 FFmpeg 拼接为完整短剧。
                    </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                    <Button
                        type={allShotsReady ? "primary" : "default"}
                        disabled={!serviceReady || busy || !allShotsReady}
                        icon={<Layers className="size-4" />}
                        onClick={() => onRunOperation("compose")}
                    >
                        拼接完整短剧成片
                    </Button>
                    <Button
                        type={allShotsReady ? "default" : "primary"}
                        disabled={!serviceReady || busy}
                        icon={<Clapperboard className="size-4" />}
                        onClick={() => onRunOperation("all")}
                    >
                        {allShotsReady ? "全量重跑并拼接" : "补齐全部缺失镜头并拼接"}
                    </Button>
                </div>
            </div>

            {!assetsReady ? (
                <Callout
                    tone="warning"
                    title="角色定妆图或主场景图尚未齐全"
                    action={
                        <Button size="small" onClick={onBackToAssets}>
                            返回步骤 3 生成定妆
                        </Button>
                    }
                >
                    单镜生成前需要先备齐主场景图和出场角色定妆图；或直接点击上方「补齐全部缺失镜头并拼接」由后台自动按序完成。
                </Callout>
            ) : null}

            <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
                {script.segments.map((segment, index) => {
                    const shotId = assets.shots[index] || "";
                    const castReady = Boolean(assets.scene) && segment.cast.every((key) => Boolean(assets.characters[key]));
                    return (
                        <div key={index} className="flex flex-col overflow-hidden rounded-xl border border-border bg-surface-secondary/40">
                            <div className="flex h-48 items-center justify-center overflow-hidden bg-background">
                                {shotId ? (
                                    <video
                                        key={shotId}
                                        src={resourceFileUrl(shotId)}
                                        controls
                                        playsInline
                                        preload="metadata"
                                        className="h-full w-full object-contain"
                                    />
                                ) : (
                                    <div className="flex flex-col items-center gap-1.5 text-[var(--fs-caption)] text-muted-foreground">
                                        <Film className="size-5" />
                                        <span>第 {index + 1} 镜待生成</span>
                                    </div>
                                )}
                            </div>
                            <div className="flex flex-1 flex-col justify-between gap-3 p-3.5">
                                <div className="space-y-1">
                                    <div className="flex items-center justify-between gap-2">
                                        <span className="text-[var(--fs-body)] font-semibold text-foreground">
                                            第 {index + 1} 镜 · {segment.durationSec}s
                                        </span>
                                        {segment.cast.length > 0 ? (
                                            <span className="truncate text-[var(--fs-caption)] text-muted-foreground">
                                                {segment.cast.map((k) => charNameByKey.get(k) || k).join(" / ")}
                                            </span>
                                        ) : null}
                                    </div>
                                    <p className="line-clamp-2 text-[var(--fs-caption)] text-muted-foreground">
                                        {segment.scene} {segment.action}
                                    </p>
                                    {segment.dialogue ? (
                                        <p className="line-clamp-2 text-[var(--fs-caption)] text-foreground">“{segment.dialogue}”</p>
                                    ) : null}
                                </div>
                                <div className="flex items-center justify-between gap-2">
                                    <Button
                                        size="small"
                                        disabled={!serviceReady || busy || !castReady}
                                        icon={<RefreshCw className="size-3.5" />}
                                        onClick={() => onRunOperation("shot", String(index))}
                                    >
                                        {shotId ? "重生成此镜" : "单独生成此镜"}
                                    </Button>
                                    {!castReady ? (
                                        <span className="text-[var(--fs-caption)] text-muted-foreground">需先生成场景与出场角色定妆</span>
                                    ) : null}
                                </div>
                            </div>
                        </div>
                    );
                })}
            </div>
        </section>
    );
}
