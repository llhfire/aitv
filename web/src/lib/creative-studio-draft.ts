/**
 * Lightweight per-account, per-studio form draft persistence backed by
 * localStorage. Drafts stay namespaced by owner so switching accounts never
 * restores another account's in-progress form. Storage failures, corrupted
 * JSON and oversized payloads are tolerated silently.
 */

const STUDIO_DRAFT_KEY_PREFIX = "infinite-canvas:creative-studio-draft";

/** Hard cap per draft entry (UTF-8 bytes); oversized drafts are rejected without throwing. */
export const STUDIO_DRAFT_MAX_BYTES = 64 * 1024;

export function studioDraftKey(owner: string, studio: string): string {
    const normalizedOwner = (owner ?? "").trim();
    const normalizedStudio = (studio ?? "").trim();
    if (!normalizedOwner || !normalizedStudio) return "";
    return `${STUDIO_DRAFT_KEY_PREFIX}:${encodeURIComponent(normalizedOwner)}:${encodeURIComponent(normalizedStudio)}`;
}

function draftStorage(): Storage | null {
    if (typeof window === "undefined") return null;
    try {
        return window.localStorage ?? null;
    } catch {
        return null;
    }
}

function utf8ByteLength(value: string): number {
    return new TextEncoder().encode(value).byteLength;
}

export function loadStudioDraft<T>(owner: string, studio: string): T | null {
    const key = studioDraftKey(owner, studio);
    if (!key) return null;
    const storage = draftStorage();
    if (!storage) return null;
    try {
        const raw = storage.getItem(key);
        if (!raw) return null;
        if (utf8ByteLength(raw) > STUDIO_DRAFT_MAX_BYTES) return null;
        const parsed: unknown = JSON.parse(raw);
        if (!parsed || typeof parsed !== "object") return null;
        return parsed as T;
    } catch {
        return null;
    }
}

export function saveStudioDraft<T>(owner: string, studio: string, draft: T): boolean {
    const key = studioDraftKey(owner, studio);
    if (!key) return false;
    const storage = draftStorage();
    if (!storage) return false;
    try {
        const serialized = JSON.stringify(draft);
        if (typeof serialized !== "string") return false;
        if (utf8ByteLength(serialized) > STUDIO_DRAFT_MAX_BYTES) return false;
        storage.setItem(key, serialized);
        return true;
    } catch {
        return false;
    }
}

export function clearStudioDraft(owner: string, studio: string): void {
    const key = studioDraftKey(owner, studio);
    if (!key) return;
    const storage = draftStorage();
    if (!storage) return;
    try {
        storage.removeItem(key);
    } catch {
        // Best-effort cleanup when browser storage is unavailable.
    }
}

/** Keeps only string entries from a persisted JSON array. */
export function draftStringList(value: unknown): string[] {
    return Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : [];
}
