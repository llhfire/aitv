import { afterEach, beforeEach, describe, expect, spyOn, test } from "bun:test";

import { resolveAssistantModel } from "@/lib/assistant-model";
import { http } from "@/services/api/request";
import { hydrateLocalModelConfig } from "@/services/local-model-config-hydrator";
import { resetWorkspaceMode, setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";
import {
    channelHasGenerationCredential,
    createModelChannel,
    defaultConfig,
    effectiveConfigForCustomChannels,
    filterModelsByCapability,
    modelOptionsFromChannels,
    normalizeConfigSnapshot,
    useConfigStore,
    type ModelChannel,
} from "@/stores/use-config-store";

const TEXT_FLASH = "creative-managed::workbuddy/deepseek-v4.1-flash";
const TEXT_PRO = "creative-managed::workbuddy/deepseek-v4-pro";
const IMAGE_MODEL = "creative-managed::gptfree-pool/gpt-image-2.6";
const VIDEO_FLASH = "creative-managed::doubao-seedance-2-5-flash";
const VIDEO_MODEL = "creative-managed::doubao-seedance-2-5";
const AUDIO_MODEL = "creative-managed::qwen3-tts-flash";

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
    models: [
        "workbuddy/deepseek-v4.1-flash",
        "workbuddy/deepseek-v4-pro",
        "gptfree-pool/gpt-image-2.6",
        "doubao-seedance-2-5-flash",
        "doubao-seedance-2-5",
        "qwen3-tts-flash",
    ],
    modelProfiles: [
        { model: "workbuddy/deepseek-v4.1-flash", capability: "text", protocol: "chat-completion" },
        { model: "workbuddy/deepseek-v4-pro", capability: "text", protocol: "chat-completion" },
        { model: "gptfree-pool/gpt-image-2.6", capability: "image", protocol: "openai-image" },
        { model: "doubao-seedance-2-5-flash", capability: "video", protocol: "openai-videos" },
        { model: "doubao-seedance-2-5", capability: "video", protocol: "openai-videos" },
        { model: "qwen3-tts-flash", capability: "audio", protocol: "openai-audio" },
    ],
} satisfies ModelChannel;

const webModelConfig = {
    ...defaultConfig,
    baseUrl: "",
    channels: [managedChannel],
    textModel: TEXT_FLASH,
    assistantModel: TEXT_FLASH,
    imageModel: IMAGE_MODEL,
    videoModel: VIDEO_FLASH,
    audioModel: AUDIO_MODEL,
};

const originalWindow = globalThis.window;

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
    useConfigStore.getState().replaceConfig(defaultConfig);
    globalThis.window = {
        localStorage: {
            getItem: () => null,
            setItem: () => undefined,
            removeItem: () => undefined,
        },
    } as unknown as Window & typeof globalThis;
});

afterEach(() => {
    resetWorkspaceMode();
    useConfigStore.getState().replaceConfig(defaultConfig);
    if (originalWindow === undefined) {
        delete (globalThis as { window?: unknown }).window;
    } else {
        globalThis.window = originalWindow;
    }
});

describe("creativePreview 平台托管模型配置水合", () => {
    test("将 GET /api/web/model-config 的 creative-managed 渠道写入全局配置并保留四类模型", async () => {
        enterCreativePreviewMode();
        const getSpy = spyOn(http, "get").mockImplementation(async () => ({
            config: webModelConfig,
            revision: 3,
            health: "ready",
            source: "creative-preview",
        }) as never);

        try {
            await hydrateLocalModelConfig();

            expect(getSpy).toHaveBeenCalledTimes(1);
            expect(getSpy.mock.calls[0]?.[0]).toBe("/web/model-config");

            const state = useConfigStore.getState().config;
            expect(state.channels.map((channel) => channel.id)).toEqual(["creative-managed"]);
            const channel = state.channels[0]!;
            expect(channel.baseUrl).toBe("");
            expect(channel.scope).toBe("system");
            expect(channel.enabled).toBe(true);
            expect(channel.pinned).toBe(true);
            expect(channel.hasApiKey).toBe(true);
            expect(channel.models).toEqual(managedChannel.models);
            expect(channel.modelProfiles?.map((profile) => profile.model)).toEqual(
                managedChannel.modelProfiles.map((profile) => profile.model),
            );

            expect(state.textModel).toBe(TEXT_FLASH);
            expect(state.assistantModel).toBe(TEXT_FLASH);
            expect(state.imageModel).toBe(IMAGE_MODEL);
            expect(state.videoModel).toBe(VIDEO_FLASH);
            expect(state.audioModel).toBe(AUDIO_MODEL);

            const isAiConfigReady = useConfigStore.getState().isAiConfigReady;
            expect(isAiConfigReady(state, state.textModel)).toBe(true);
            expect(isAiConfigReady(state, state.imageModel)).toBe(true);
            expect(isAiConfigReady(state, state.videoModel)).toBe(true);
            expect(isAiConfigReady(state, state.audioModel)).toBe(true);
            expect(channelHasGenerationCredential(channel)).toBe(true);

            const options = modelOptionsFromChannels(state.channels);
            expect(options).toEqual(expect.arrayContaining([
                TEXT_FLASH,
                TEXT_PRO,
                IMAGE_MODEL,
                VIDEO_FLASH,
                VIDEO_MODEL,
                AUDIO_MODEL,
            ]));
            expect(filterModelsByCapability(options, "text", state.channels)).toEqual([TEXT_FLASH, TEXT_PRO]);
            expect(filterModelsByCapability(options, "image", state.channels)).toEqual([IMAGE_MODEL]);
            expect(filterModelsByCapability(options, "video", state.channels)).toEqual([VIDEO_FLASH, VIDEO_MODEL]);
            expect(filterModelsByCapability(options, "audio", state.channels)).toEqual([AUDIO_MODEL]);
            expect(resolveAssistantModel(state)).toBe(TEXT_FLASH);

            const effective = effectiveConfigForCustomChannels(state, false);
            expect(effective.channels.map((item) => item.id)).toEqual(["creative-managed"]);
            expect(effective.channels[0]?.baseUrl).toBe("");
            expect(effective.textModel).toBe(TEXT_FLASH);
            expect(effective.assistantModel).toBe(TEXT_FLASH);
            expect(effective.imageModel).toBe(IMAGE_MODEL);
            expect(effective.videoModel).toBe(VIDEO_FLASH);
            expect(effective.audioModel).toBe(AUDIO_MODEL);
            expect(effective.models).toContain(VIDEO_MODEL);
            expect(effective.textModels).toEqual([TEXT_FLASH, TEXT_PRO]);
            expect(effective.imageModels).toEqual([IMAGE_MODEL]);
            expect(effective.videoModels).toEqual([VIDEO_FLASH, VIDEO_MODEL]);
            expect(effective.audioModels).toEqual([AUDIO_MODEL]);
        } finally {
            getSpy.mockRestore();
        }
    });

    test("托管渠道缺少模型档案时仍能按模型名识别四类模型与助手模型", () => {
        enterCreativePreviewMode();
        const { modelProfiles: _profiles, ...profilelessChannel } = managedChannel;
        const state = normalizeConfigSnapshot({
            config: { ...webModelConfig, channels: [profilelessChannel] },
        }).config;

        expect(state.channels.map((channel) => channel.id)).toEqual(["creative-managed"]);
        expect(state.channels[0]?.baseUrl).toBe("");
        expect(state.textModel).toBe(TEXT_FLASH);
        expect(state.imageModel).toBe(IMAGE_MODEL);
        expect(state.videoModel).toBe(VIDEO_FLASH);
        expect(state.audioModel).toBe(AUDIO_MODEL);
        expect(state.textModels).toEqual([TEXT_FLASH, TEXT_PRO]);
        expect(state.imageModels).toEqual([IMAGE_MODEL]);
        expect(state.videoModels).toEqual([VIDEO_FLASH, VIDEO_MODEL]);
        expect(state.audioModels).toEqual([AUDIO_MODEL]);
        expect(resolveAssistantModel(state)).toBe(TEXT_FLASH);
    });

    test("平台配置请求失败时记录告警且不阻断工作区继续使用缓存", async () => {
        enterCreativePreviewMode();
        const cached = normalizeConfigSnapshot({
            config: {
                ...defaultConfig,
                channels: [createModelChannel({
                    id: "cached",
                    scope: "user",
                    baseUrl: "https://cached.example",
                    apiKey: "cached-key",
                    models: ["cached-chat"],
                })],
                textModel: "cached::cached-chat",
            },
        }).config;
        useConfigStore.getState().replaceConfig(cached);
        const getSpy = spyOn(http, "get").mockImplementation(async () => {
            throw new Error("network unavailable");
        });
        const warnSpy = spyOn(console, "warn").mockImplementation(() => undefined);

        try {
            await expect(hydrateLocalModelConfig()).resolves.toBeUndefined();
            expect(warnSpy).toHaveBeenCalledTimes(1);
            const state = useConfigStore.getState().config;
            expect(state.channels.map((channel) => channel.id)).toEqual(["cached"]);
            expect(state.textModel).toBe("cached::cached-chat");
        } finally {
            getSpy.mockRestore();
            warnSpy.mockRestore();
        }
    });
});
