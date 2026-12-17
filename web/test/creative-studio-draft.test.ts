import { afterEach, beforeEach, describe, expect, it } from "bun:test";

import {
    clearStudioDraft,
    loadStudioDraft,
    saveStudioDraft,
    studioDraftKey,
    STUDIO_DRAFT_MAX_BYTES,
} from "../src/lib/creative-studio-draft";

function createMemoryStorage() {
    const store = new Map<string, string>();
    const calls = { get: 0, set: 0, remove: 0 };
    const storage: Storage = {
        get length() {
            return store.size;
        },
        clear() {
            store.clear();
        },
        getItem(key: string) {
            calls.get += 1;
            return store.get(key) ?? null;
        },
        key(index: number) {
            return Array.from(store.keys())[index] ?? null;
        },
        removeItem(key: string) {
            calls.remove += 1;
            store.delete(key);
        },
        setItem(key: string, value: string) {
            calls.set += 1;
            store.set(key, String(value));
        },
    };
    return { storage, calls, store };
}

describe("creative-studio-draft", () => {
    const originalWindow = (globalThis as Record<string, unknown>).window;
    let memory: ReturnType<typeof createMemoryStorage>;

    beforeEach(() => {
        memory = createMemoryStorage();
        Object.assign(globalThis, { window: { localStorage: memory.storage } });
    });

    afterEach(() => {
        if (originalWindow === undefined) {
            delete (globalThis as Record<string, unknown>).window;
        } else {
            (globalThis as Record<string, unknown>).window = originalWindow;
        }
    });

    it("derives namespaced keys and rejects empty owners", () => {
        expect(studioDraftKey("", "drama-studio")).toBe("");
        expect(studioDraftKey("   ", "drama-studio")).toBe("");
        expect(studioDraftKey("owner-a", "drama-studio")).not.toBe("");
        expect(studioDraftKey("owner-a", "drama-studio")).not.toBe(studioDraftKey("owner-b", "drama-studio"));
        expect(studioDraftKey("owner-a", "drama-studio")).not.toBe(studioDraftKey("owner-a", "ad-skit"));
    });

    it("saves, loads and clears a draft for the same owner", () => {
        const draft = {
            step: 2,
            topic: "雨夜便利店反转短剧",
            script: { title: "夜班", characters: [{ key: "lin", name: "林晓" }], segments: [{ scene: "门口" }] },
            assets: { characters: { lin: "res-char-1" }, scene: "res-scene-1", shots: ["res-shot-1"] },
        };

        expect(loadStudioDraft("owner-a", "drama-studio")).toBeNull();
        expect(saveStudioDraft("owner-a", "drama-studio", draft)).toBe(true);
        expect(memory.storage.getItem(studioDraftKey("owner-a", "drama-studio"))).not.toBeNull();
        expect(loadStudioDraft("owner-a", "drama-studio")).toEqual(draft);

        clearStudioDraft("owner-a", "drama-studio");
        expect(loadStudioDraft("owner-a", "drama-studio")).toBeNull();
        expect(memory.storage.getItem(studioDraftKey("owner-a", "drama-studio"))).toBeNull();
    });

    it("isolates drafts between owners and between studios", () => {
        const draftA = { topic: "A 的草稿", productRefs: ["res-a"] };
        const draftB = { topic: "B 的草稿", productRefs: ["res-b"] };
        const skitA = { topic: "A 的小剧场草稿", plan: { idea: "猫咪反转" } };

        saveStudioDraft("owner-a", "marketing-studio", draftA);
        saveStudioDraft("owner-a", "ad-skit", skitA);
        expect(loadStudioDraft("owner-b", "marketing-studio")).toBeNull();
        expect(loadStudioDraft("owner-a", "ad-skit")).toEqual(skitA);

        saveStudioDraft("owner-b", "marketing-studio", draftB);
        expect(loadStudioDraft("owner-a", "marketing-studio")).toEqual(draftA);
        expect(loadStudioDraft("owner-b", "marketing-studio")).toEqual(draftB);

        clearStudioDraft("owner-a", "marketing-studio");
        expect(loadStudioDraft("owner-a", "marketing-studio")).toBeNull();
        expect(loadStudioDraft("owner-b", "marketing-studio")).toEqual(draftB);
        expect(loadStudioDraft("owner-a", "ad-skit")).toEqual(skitA);
    });

    it("never reads or writes storage when owner is empty", () => {
        expect(saveStudioDraft("", "drama-studio", { topic: "不会保存" })).toBe(false);
        expect(loadStudioDraft("", "drama-studio")).toBeNull();
        clearStudioDraft("", "drama-studio");
        expect(memory.calls).toEqual({ get: 0, set: 0, remove: 0 });
        expect(memory.storage.length).toBe(0);
    });

    it("returns null for corrupted or non-object JSON without throwing", () => {
        const key = studioDraftKey("owner-a", "ad-reference");
        memory.storage.setItem(key, "{broken json");
        expect(loadStudioDraft("owner-a", "ad-reference")).toBeNull();

        memory.storage.setItem(key, "null");
        expect(loadStudioDraft("owner-a", "ad-reference")).toBeNull();

        memory.storage.setItem(key, '"just a string"');
        expect(loadStudioDraft("owner-a", "ad-reference")).toBeNull();
    });

    it("silently rejects oversized drafts and keeps the existing draft intact", () => {
        const valid = { topic: "已保存草稿" };
        expect(saveStudioDraft("owner-a", "ad-skit", valid)).toBe(true);

        const oversized = { topic: "x".repeat(STUDIO_DRAFT_MAX_BYTES) };
        expect(saveStudioDraft("owner-a", "ad-skit", oversized)).toBe(false);
        expect(loadStudioDraft("owner-a", "ad-skit")).toEqual(valid);

        const oversizedRaw = JSON.stringify({ topic: "y".repeat(STUDIO_DRAFT_MAX_BYTES) });
        memory.storage.setItem(studioDraftKey("owner-b", "ad-skit"), oversizedRaw);
        expect(loadStudioDraft("owner-b", "ad-skit")).toBeNull();
    });

    it("tolerates unserializable drafts and throwing storage", () => {
        const circular: Record<string, unknown> = {};
        circular.self = circular;
        expect(saveStudioDraft("owner-a", "drama-studio", circular)).toBe(false);

        Object.assign(globalThis, {
            window: {
                localStorage: {
                    getItem() {
                        throw new Error("storage blocked");
                    },
                    setItem() {
                        throw new Error("quota exceeded");
                    },
                    removeItem() {
                        throw new Error("storage blocked");
                    },
                },
            },
        });
        expect(loadStudioDraft("owner-a", "drama-studio")).toBeNull();
        expect(saveStudioDraft("owner-a", "drama-studio", { topic: "x" })).toBe(false);
        expect(() => clearStudioDraft("owner-a", "drama-studio")).not.toThrow();
    });
});
