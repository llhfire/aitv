import { useCallback, useEffect, useState } from "react";
import { MediaToolsPanel } from "./media-tools-panel";
import { Link, useSearchParams } from "react-router";

import type { CreativeMediaResource } from "@/components/creative/creative-media-picker";
import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";
import { listCreativeLibrary } from "@/services/api/creative-library";
import { errorMessageOf } from "@/services/api/creative-oneclick";
import { getCreativeToolsCapabilities, type CreativeToolsCapabilities } from "@/services/api/creative-tools";
import { KeyframeExtractPanel, ScriptBreakdownAndASRPanel, VideoReframePanel } from "./toolbox-media-panels";
import { PromptPlazaPanel } from "./toolbox-prompt-plaza";

type ToolboxTab = "keyframes" | "reframe" | "script" | "prompts" | "media";

const TOOLBOX_TABS: Array<{ value: ToolboxTab; label: string }> = [
    { value: "media", label: "视频处理" },
    { value: "keyframes", label: "视频抽帧" },
    { value: "reframe", label: "横转竖改比例" },
    { value: "script", label: "字幕与剧本拆解" },
    { value: "prompts", label: "爆款提示词广场" },
];

export default function CreativeToolboxPage() {
    const [params, setParams] = useSearchParams();
    const tab = params.has("media") ? "media" : (TOOLBOX_TABS.find((t) => t.value === params.get("tab"))?.value ?? "keyframes");
    function setTab(value: ToolboxTab) {
        setParams(value === "media" ? { media: "review" } : { tab: value });
    }
    const [capabilities, setCapabilities] = useState<CreativeToolsCapabilities | null>(null);
    const [resources, setResources] = useState<CreativeMediaResource[]>([]);
    const [resourcePage, setResourcePage] = useState(1);
    const [hasNextResources, setHasNextResources] = useState(false);
    const [notice, setNotice] = useState("");

    const loadResources = useCallback(async (page: number, signal?: AbortSignal) => {
        const data = await listCreativeLibrary(page, signal);
        setResources((data.resources ?? []) as CreativeMediaResource[]);
        setResourcePage(page);
        setHasNextResources(data.hasNext === true);
    }, []);

    useEffect(() => {
        const controller = new AbortController();
        void (async () => {
            const [capabilitiesResult, resourcesResult] = await Promise.allSettled([getCreativeToolsCapabilities(controller.signal), loadResources(1, controller.signal)]);
            if (controller.signal.aborted) return;
            if (capabilitiesResult.status === "fulfilled") {
                setCapabilities(capabilitiesResult.value);
            } else {
                setNotice("本地工具能力读取失败，部分工具可能暂不可用。");
            }
            if (resourcesResult.status === "rejected") {
                setNotice((previous) => previous || "素材列表读取失败，请稍后重试。");
            }
        })();
        return () => controller.abort();
    }, [loadResources]);

    const refreshResources = useCallback(async () => {
        try {
            await loadResources(1);
        } catch (error) {
            setNotice(errorMessageOf(error, "素材列表刷新失败，请稍后重试。"));
        }
    }, [loadResources]);

    const changeResourcePage = useCallback(
        (page: number) => {
            void loadResources(page).catch((error) => setNotice(errorMessageOf(error, "素材列表读取失败，请稍后重试。")));
        },
        [loadResources],
    );

    const sharedPanelProps = {
        resources,
        capabilities,
        onRefreshResources: refreshResources,
        resourcePage,
        hasNextResources,
        onResourcePageChange: changeResourcePage,
    };

    return (
        <WorkspacePage>
            <PageHeader
                title="创作工具箱"
                description="核对成片、拆解参考片、处理字幕与画质，或从剧集制作预告。"
                actions={
                    <Link to="/library" className="inline-flex items-center rounded-lg border border-border bg-surface px-3 py-1.5 text-[var(--fs-caption)] font-medium text-foreground transition-colors hover:bg-surface-hover">
                        前往素材库
                    </Link>
                }
            />

            <div className="mt-4 space-y-4">
                {notice ? (
                    <Callout tone="info" onClose={() => setNotice("")}>
                        <span role="status" aria-live="polite">
                            {notice}
                        </span>
                    </Callout>
                ) : null}

                <SegmentedControl<ToolboxTab> value={tab} onChange={setTab} ariaLabel="创作工具箱功能" options={TOOLBOX_TABS} />

                {tab === "media" && <MediaToolsPanel key={params.toString()} {...sharedPanelProps} />}
                <div hidden={tab !== "keyframes"}>
                    <KeyframeExtractPanel {...sharedPanelProps} />
                </div>
                <div hidden={tab !== "reframe"}>
                    <VideoReframePanel {...sharedPanelProps} />
                </div>
                <div hidden={tab !== "script"}>
                    <ScriptBreakdownAndASRPanel {...sharedPanelProps} />
                </div>
                <div hidden={tab !== "prompts"}>
                    <PromptPlazaPanel />
                </div>
            </div>
        </WorkspacePage>
    );
}
