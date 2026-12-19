import { afterEach, expect, spyOn, test } from "bun:test";

import * as imageUtils from "@/lib/image-utils";
import { apiClient, configureApiRuntime, configureCreativeWorkspaceBinding } from "@/services/api/request";
import { uploadImage } from "@/services/image-storage";
import { resetWorkspaceMode, setWorkspaceCapabilitySnapshot } from "@/services/workspace-mode";

const originalAdapter = apiClient.defaults.adapter;
const originalWindow = globalThis.window;

afterEach(() => {
    apiClient.defaults.adapter = originalAdapter;
    configureCreativeWorkspaceBinding(null);
    configureApiRuntime("/api");
    globalThis.window = originalWindow;
    resetWorkspaceMode();
});

test("uploads a base64 mask without fetching its data URL", async () => {
    setWorkspaceCapabilitySnapshot({ contractVersion: 1, profile: "web", creativePreview: true, capabilities: { localAssets: false, providerCalls: false } });
    Object.assign(globalThis, { window: { location: new URL("http://localhost:8894/canvas") } });
    configureCreativeWorkspaceBinding("account-one");
    const fetcher = spyOn(globalThis, "fetch").mockRejectedValue(new TypeError("blocked by connect-src"));
    const metadata = spyOn(imageUtils, "readImageMeta").mockResolvedValue({ width: 1, height: 1, mimeType: "image/png" });
    const sourceBytes = new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]);
    let uploadedBytes = new Uint8Array();
    apiClient.defaults.adapter = async (config) => {
        expect(config.url).toBe("/resources");
        const file = (config.data as FormData).get("file");
        expect(file).toBeInstanceOf(Blob);
        uploadedBytes = new Uint8Array(await (file as Blob).arrayBuffer());
        return {
            data: { code: 0, data: { resource: { id: "mask-resource", kind: "image", status: "ready", width: 1, height: 1, size: sourceBytes.length, mimeType: "image/png" } } },
            status: 200, statusText: "OK", headers: {}, config,
        };
    };
    try {
        const encoded = btoa(String.fromCharCode(...sourceBytes));
        const result = await uploadImage(`data:image/png;base64,${encoded}`);
        expect(uploadedBytes).toEqual(sourceBytes);
        expect(result.storageKey).toBe("resource:mask-resource");
        expect(fetcher).not.toHaveBeenCalled();
    } finally {
        fetcher.mockRestore();
        metadata.mockRestore();
    }
});
