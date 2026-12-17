import { MEDIA_FILES_STORE_NAME, localForageInstance } from "@/lib/localforage-storage";
import { bumpMediaReferenceEpoch, withMediaKeyLock } from "@/lib/media-gc-epoch";
import { getActiveUserScope } from "@/lib/user-scope";
import { isCreativePreviewMode } from "@/services/workspace-mode";

const store = localForageInstance(MEDIA_FILES_STORE_NAME);
const objectUrls = new Map<string, string>();

/** Local-only media persistence. This module never calls a network or resource API. */
export async function saveLocalMedia(storageKey: string, blob: Blob, previewUrl?: string) {
    if (isCreativePreviewMode()) throw new Error("当前预览尚未接入素材存储");
    bumpMediaReferenceEpoch();
    await withMediaKeyLock(storageKey, () => store.setItem(storageKey, blob));
    const url = previewUrl || URL.createObjectURL(blob);
    objectUrls.set(storageKey, url);
    return url;
}

export async function resolveLocalMediaUrl(storageKey: string, fallback = "") {
    if (isCreativePreviewMode()) return fallback;
    const cached = objectUrls.get(storageKey);
    if (cached) return cached;
    const blob = await store.getItem<Blob>(storageKey);
    if (!blob) return fallback;
    const url = URL.createObjectURL(blob);
    objectUrls.set(storageKey, url);
    return url;
}

export function getLocalMediaBlob(storageKey: string) {
    if (isCreativePreviewMode()) return Promise.resolve(null);
    return store.getItem<Blob>(storageKey);
}

export async function setLocalMediaBlob(storageKey: string, blob: Blob) {
    return saveLocalMedia(storageKey, blob);
}

export async function deleteLocalMedia(keys: Iterable<string>) {
    if (isCreativePreviewMode()) return;
    await Promise.all(
        Array.from(new Set(keys)).map(async (key) => {
            const url = objectUrls.get(key);
            if (url) URL.revokeObjectURL(url);
            objectUrls.delete(key);
            await store.removeItem(key);
        }),
    );
}

export async function cleanupLocalMedia(
    usedKeys: Set<string>,
    scope = getActiveUserScope(),
    options?: { shouldAbort?: () => boolean },
): Promise<boolean> {
    if (isCreativePreviewMode()) return true;
    const unused: string[] = [];
    await store.iterate((_value, key) => {
        const parts = key.split(":");
        if (parts.length >= 3 && parts[1] === scope && !usedKeys.has(key)) unused.push(key);
    });
    for (const key of unused) {
        if (options?.shouldAbort?.()) return false;
        const deleted = await withMediaKeyLock(key, async () => {
            if (options?.shouldAbort?.()) return false;
            const url = objectUrls.get(key);
            if (url) URL.revokeObjectURL(url);
            objectUrls.delete(key);
            await store.removeItem(key);
            return true;
        });
        if (!deleted) return false;
    }
    return true;
}
