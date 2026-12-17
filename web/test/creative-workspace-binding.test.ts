import { afterEach, expect, test } from "bun:test";
import { ApiError, apiClient, configureApiRuntime, configureCreativeWorkspaceBinding, http } from "@/services/api/request";
import { isCanvasRevisionConflict } from "@/services/canvas-revision-conflict";
import { creativeWorkspaceIdentity, type WorkspaceBootstrapPayload } from "@/services/api/workspace";
import { resetWorkspaceMode, setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";

const originalWindow = globalThis.window;
const originalAdapter = apiClient.defaults.adapter;

afterEach(() => {
    configureCreativeWorkspaceBinding(null);
    configureApiRuntime("/api");
    apiClient.defaults.adapter = originalAdapter;
    globalThis.window = originalWindow;
    resetWorkspaceMode();
});

test("preview does not read, write or delete browser-wide media caches", async () => {
    setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "web", creativePreview: true, capabilities: { localAssets: false, providerCalls: false } });
    const images = await import("@/services/image-storage");
    const media = await import("@/services/local-media-repository");
    expect(await images.getImageBlob("image:other-user:personal:sample")).toBeNull();
    await expect(images.setImageBlob("image:other-user:personal:sample", new Blob(["x"]))).rejects.toThrow("尚未接入素材存储");
    await expect(images.resolveImageUrl("image:other-user:personal:sample")).rejects.toThrow();
    expect(await media.getLocalMediaBlob("video:other-user:personal:sample")).toBeNull();
    expect(await media.resolveLocalMediaUrl("video:other-user:personal:sample")).toBe("");
    await expect(media.saveLocalMedia("video:other-user:personal:sample", new Blob(["x"]))).rejects.toThrow("尚未接入素材存储");
    await expect(media.deleteLocalMedia(["video:other-user:personal:sample"])).resolves.toBeUndefined();
});

test("preview never persists media to the origin-wide web cache", async () => {
    setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "web", creativePreview: true, capabilities: { localAssets: false, providerCalls: false } });
    const previous = globalThis.caches;
    let opened = false;
    Object.assign(globalThis, { caches: { open: async () => { opened = true; throw new Error("cache must not open"); } } });
    try {
        const cache = await import("@/services/web-media-cache");
        await cache.putWebMediaCacheBlob("resource:foreign", new Blob(["fixture"]));
        expect(await cache.getWebMediaCachedBlob("resource:foreign")).toBeNull();
        expect(opened).toBe(false);
    } finally {
        globalThis.caches = previous;
    }
});

test("preview does not request unavailable cloud thumbnail endpoints", async () => {
    setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "web", creativePreview: true, capabilities: { localAssets: false, providerCalls: false } });
    const { canUseSameOriginResourceAsset } = await import("@/services/media-asset-url");
    expect(canUseSameOriginResourceAsset()).toBe(false);
});

test("preview rejects media over 50 MB before starting a network upload", async () => {
    setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "web", creativePreview: true, capabilities: { localAssets: false, providerCalls: false } });
    const { uploadResourceFile } = await import("@/services/api/resources");
    const oversized = new Blob([new Uint8Array((50 << 20) + 1)], { type: "video/mp4" });
    await expect(uploadResourceFile(oversized, "video")).rejects.toThrow("文件超过 50 MB");
});

test("preview uploads multipart to its own authenticated API", async () => {
    setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "web", creativePreview: true, capabilities: { localAssets: false, providerCalls: false } });
    Object.assign(globalThis, { window: { location: new URL("http://localhost:8894/canvas") } });
    configureCreativeWorkspaceBinding("account-one");
    apiClient.defaults.adapter = async (config) => {
        expect(config.url).toBe("/resources");
        expect(config.headers.get("X-Creative-Workspace-Id")).toBe("account-one");
        expect(config.headers.get("X-Idempotency-Key")).toBe("fixture-key");
        expect(config.data).toBeInstanceOf(FormData);
        return { data: { code: 0, data: { resource: { id: "resource-one", userId: "account-one" } } }, status: 200, statusText: "OK", headers: {}, config };
    };
    const { uploadResourceFile } = await import("@/services/api/resources");
    const resource = await uploadResourceFile(new Blob(["image"], { type: "image/png" }), "image", { idempotencyKey: "fixture-key" });
    expect(resource.id).toBe("resource-one");
});

test("binds workspace calls to the tab account and rejects account switches and external URLs", async () => {
    Object.assign(globalThis, { window: { location: new URL("http://127.0.0.1:8894/canvas") } });
    configureApiRuntime("/api");
    const sent: Array<{ url?: string; binding: unknown }> = [];
    apiClient.defaults.adapter = async (config) => {
        sent.push({ url: config.url, binding: config.headers.get("X-Creative-Workspace-Id") });
        return { data: { code: 0, data: {} }, status: 200, statusText: "OK", headers: {}, config };
    };
    configureCreativeWorkspaceBinding("account-one");
    await http.get("/canvas-projects");
    await http.get("/workspace/bootstrap");
    expect(sent[0]?.binding).toBe("account-one");
    expect(sent[1]?.binding).toBeUndefined();
    expect(() => configureCreativeWorkspaceBinding("account-two")).toThrow("账号已切换");
    await expect(http.raw({ url: "https://untrusted.example/api/canvas-projects" })).rejects.toThrow("工作区请求地址无效");
    expect(sent).toHaveLength(2);
    await http.get("/canvas-projects");
    expect(sent[2]?.binding).toBe("account-one");
    expect(isCanvasRevisionConflict(new ApiError("账号会话已变化", { status: 409, reason: "workspace_session_changed" }))).toBe(false);
});

test("rejects a preview bootstrap that names another user's workspace", () => {
    const payload = {
        contractVersion: 1, profile: "web", creativePreview: true, authenticated: true,
        capabilities: { localAssets: false, providerCalls: false }, storageMode: "cloud",
        user: { id: "user-a", username: "user-a", displayName: "A", role: "user", status: "active" },
        workspace: { id: "user-a", name: "工作区", owner: "user-a", storage: "cloud" },
    } satisfies WorkspaceBootstrapPayload;
    expect(creativeWorkspaceIdentity(payload)).toBe("user-a");
    expect(() => creativeWorkspaceIdentity({ ...payload, workspace: { ...payload.workspace, id: "user-b" } })).toThrow("工作区身份");
    expect(() => creativeWorkspaceIdentity({ ...payload, authenticated: false })).toThrow("工作区身份");
    expect(creativeWorkspaceIdentity({ ...payload, creativePreview: false })).toBeNull();
});
