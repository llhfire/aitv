import { afterEach, beforeEach, describe, expect, test } from "bun:test";

import { initialMaskEditConfig, modelCompatibilityError, resolveMaskEditModel } from "@/lib/model-selection";
import { resetWorkspaceMode, setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";
import {
    defaultConfig,
    modelDisplayName,
    normalizeConfigSnapshot,
    useConfigStore,
    type AiConfig,
    type ModelChannel,
} from "@/stores/use-config-store";

const IMAGE_MODEL = "creative-managed::gptfree-pool/gpt-image-2.6";
const LEGACY_MODEL = "research-sub2api-image::doubao-seedream-5-0-pro";

const managedChannel = {
    id: "creative-managed",
    name: "平台托管模型",
    baseUrl: "",
    apiKey: "",
    apiFormat: "openai",
    scope: "system",
    enabled: true,
    pinned: true,
    hasApiKey: true,
    models: ["gptfree-pool/gpt-image-2.6"],
    modelProfiles: [
        {
            model: "gptfree-pool/gpt-image-2.6",
            displayName: "gptfree-pool/gpt-image-2.6",
            capability: "image",
            protocol: "openai-image",
        },
    ],
} satisfies ModelChannel;

const editRequirements = {
    capability: "image" as const,
    input: { textCount: 0, imageCount: 1, videoCount: 0, audioCount: 0, characterCount: 0 },
};

function creativePreviewConfig(): AiConfig {
    return normalizeConfigSnapshot({
        config: {
            ...defaultConfig,
            baseUrl: "",
            channels: [managedChannel],
            model: IMAGE_MODEL,
            imageModel: IMAGE_MODEL,
        },
    }).config;
}

function enterCreativePreviewMode() {
    setWorkspaceCapabilitySnapshot({
        contractVersion: 1,
        profile: "web",
        creativePreview: true,
        capabilities: { localAssets: false, providerCalls: false },
    });
}

beforeEach(() => {
    resetWorkspaceMode();
    setWorkspaceCapabilitySnapshot({
        contractVersion: 1,
        profile: "local",
        capabilities: { localAssets: true, providerCalls: true },
    });
});

afterEach(() => {
    resetWorkspaceMode();
});

describe("creative preview mask edit model resolution", () => {
    test("legacy node model from a removed channel falls back to the active creative-managed image model", () => {
        enterCreativePreviewMode();
        const effectiveConfig = creativePreviewConfig();
        expect(effectiveConfig.imageModel).toBe(IMAGE_MODEL);
        expect(effectiveConfig.imageModels).toEqual([IMAGE_MODEL]);

        // Mirrors canvas-project-stage building maskEditConfig from legacy node metadata.
        const legacyNodeConfig: AiConfig = {
            ...effectiveConfig,
            model: LEGACY_MODEL,
            imageModel: LEGACY_MODEL,
        };

        expect(resolveMaskEditModel(legacyNodeConfig, LEGACY_MODEL)).toBe(IMAGE_MODEL);
        expect(resolveMaskEditModel(legacyNodeConfig)).toBe(IMAGE_MODEL);
        const initialized = initialMaskEditConfig(legacyNodeConfig);
        expect(initialized.model).toBe(IMAGE_MODEL);
        expect(initialized.imageModel).toBe(IMAGE_MODEL);
    });

    test("legacy imageModels list containing only removed models still resolves to the active model", () => {
        enterCreativePreviewMode();
        const effectiveConfig = creativePreviewConfig();
        const legacyNodeConfig: AiConfig = {
            ...effectiveConfig,
            model: LEGACY_MODEL,
            imageModel: LEGACY_MODEL,
            imageModels: [LEGACY_MODEL],
            models: [LEGACY_MODEL],
        };

        expect(resolveMaskEditModel(legacyNodeConfig, LEGACY_MODEL)).toBe(IMAGE_MODEL);
        expect(initialMaskEditConfig(legacyNodeConfig).imageModel).toBe(IMAGE_MODEL);
    });

    test("creative-managed image model displays its public name, is compatible, and is ready", () => {
        enterCreativePreviewMode();
        const config = creativePreviewConfig();

        expect(modelDisplayName(config, IMAGE_MODEL)).toBe("gptfree-pool/gpt-image-2.6");
        expect(modelDisplayName(config, IMAGE_MODEL)).not.toBe("系统模型");
        expect(modelCompatibilityError(config, IMAGE_MODEL, editRequirements)).toBe("");
        expect(useConfigStore.getState().isAiConfigReady(config, IMAGE_MODEL)).toBe(true);
    });
});
