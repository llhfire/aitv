import { ConfigProvider } from "antd";
import { useState } from "react";
import { createRoot } from "react-dom/client";

import { CanvasImageMaskEditor } from "@/components/canvas/canvas-node-mask-edit-dialog";
import { setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";
import { defaultConfig, type AiConfig } from "@/stores/use-config-store";
import { useCreationPreferencesStore } from "@/stores/use-creation-preferences-store";

setWorkspaceCapabilitySnapshot({
    contractVersion: 1,
    profile: "web",
    creativePreview: true,
    capabilities: { localAssets: false, providerCalls: false },
});
useCreationPreferencesStore.setState({ preferences: {} });

const PRIMARY_MODEL = "creative-managed::gptfree-pool/gpt-image-2.6";
const SECONDARY_MODEL = "creative-managed::gptfree-pool/gpt-image-3";
const LEGACY_MODEL = "research-sub2api-image::doubao-seedream-5-0-pro";
const SCALE = 0.65;

function buildLegacyNodeConfig(): AiConfig {
    return {
        ...defaultConfig,
        baseUrl: "",
        model: LEGACY_MODEL,
        imageModel: LEGACY_MODEL,
        imageModels: [PRIMARY_MODEL, SECONDARY_MODEL],
        models: [PRIMARY_MODEL, SECONDARY_MODEL],
        channels: [
            {
                id: "creative-managed",
                name: "平台托管模型",
                baseUrl: "",
                apiKey: "",
                apiFormat: "openai",
                scope: "system",
                enabled: true,
                pinned: true,
                hasApiKey: true,
                models: ["gptfree-pool/gpt-image-2.6", "gptfree-pool/gpt-image-3"],
                modelProfiles: [
                    { model: "gptfree-pool/gpt-image-2.6", displayName: "gptfree-pool/gpt-image-2.6", capability: "image", protocol: "openai-image" },
                    { model: "gptfree-pool/gpt-image-3", displayName: "gptfree-pool/gpt-image-3", capability: "image", protocol: "openai-image" },
                ],
            },
        ],
    };
}

type ConfirmSummary = {
    prompt: string;
    maskPrefix: string;
    maskLength: number;
    model?: string;
};

function Harness() {
    const [rejectNext, setRejectNext] = useState(false);
    const [confirmCount, setConfirmCount] = useState(0);
    const [summaries, setSummaries] = useState<ConfirmSummary[]>([]);

    return (
        <ConfigProvider theme={{ token: { motion: false } }} button={{ autoInsertSpace: false }}>
            <div style={{ padding: 160 }}>
                <div style={{ position: "fixed", top: 16, right: 16, display: "flex", gap: 8 }}>
                    <button type="button" data-testid="reject-next" onClick={() => setRejectNext(true)}>
                        下次提交失败
                    </button>
                    <span data-testid="confirm-count">{confirmCount}</span>
                    <span data-testid="confirm-summaries">{JSON.stringify(summaries)}</span>
                </div>
                <div style={{ position: "relative", width: 320, height: 320, transform: `scale(${SCALE})`, transformOrigin: "top left" }}>
                    <CanvasImageMaskEditor
                        imageDimensions={{ width: 512, height: 512 }}
                        scale={SCALE}
                        config={buildLegacyNodeConfig()}
                        onCancel={() => undefined}
                        onConfirm={async (payload) => {
                            setConfirmCount((count) => count + 1);
                            setSummaries((list) => [
                                ...list,
                                {
                                    prompt: payload.prompt,
                                    maskPrefix: payload.maskDataUrl.slice(0, 22),
                                    maskLength: payload.maskDataUrl.length,
                                    model: payload.generationConfig?.model,
                                },
                            ]);
                            if (rejectNext) {
                                setRejectNext(false);
                                throw new Error("上游模型暂不可用，请稍后重试");
                            }
                        }}
                    />
                </div>
            </div>
        </ConfigProvider>
    );
}

createRoot(document.getElementById("root")!).render(<Harness />);
