import { expect, test } from "bun:test";

import { resolveCanvasAssetHandoffPlan } from "@/pages/canvas/canvas-resource-handoff-plan";
import { buildCanvasAssetPayloadNodes } from "@/pages/canvas/canvas-upload-asset-payload";
import { commitOwnedCanvasAssetHandoff } from "@/pages/canvas/canvas-resource-handoff-commit";
import { captureCanvasOwnerEpoch } from "@/pages/canvas/canvas-owner-epoch";
import type { RemoteResource } from "@/services/api/resources";
import type { CanvasNodeData } from "@/types/canvas";
import { videoResourceCanvasHandoffPath } from "@/lib/canvas/canvas-asset-handoff";
import { resetInterruptedGeneration } from "@/lib/canvas/canvas-project-generation";
import { CanvasNodeType } from "@/types/canvas";
import { captureHandoffGeometry, preserveHandoffGeometry, protectHandoffMediaUpdate, type HandoffGeometryGuard } from "@/pages/canvas/canvas-handoff-geometry";

test("video handoff targets either a validated existing canvas or a new canvas", () => {
    expect(videoResourceCanvasHandoffPath("video-1", "canvas-a")).toBe("/canvas/canvas-a?mode=handoff&resource=video-1");
    expect(videoResourceCanvasHandoffPath("video-1")).toBe("/canvas?mode=handoff&resource=video-1");
    expect(videoResourceCanvasHandoffPath("video-1", "../foreign")).toBeUndefined();
    expect(videoResourceCanvasHandoffPath("../video", "canvas-a")).toBeUndefined();
});

test("video resource handoff builds and commits a node without replacing existing content", async () => {
    const params = new URLSearchParams({ mode: "handoff", resource: "video-1" });
    const resource = { id: "video-1", kind: "video", status: "ready", size: 100, width: 720, height: 1280, mimeType: "video/mp4" } as RemoteResource;
    const plan = resolveCanvasAssetHandoffPlan({ projectLoaded: true, assetsHydrated: false, mode: "handoff", projectId: "canvas-a", assets: [], searchParams: params, currentKey: "", nodes: [], resource });
    expect(plan.kind).toBe("commit");
    if (plan.kind !== "commit") return;
    const created = await buildCanvasAssetPayloadNodes(plan.payloads, { x: 100, y: 100 });
    expect(created).toHaveLength(1);
    expect(created[0]).toMatchObject({ type: "video", metadata: { content: "/api/resources/video-1/file", storageKey: "resource:video-1" } });
    const existing = { id: "existing" } as CanvasNodeData;
    let saved: CanvasNodeData[] = [];
    let remaining = params;
    const result = await commitOwnedCanvasAssetHandoff({
        owner: captureCanvasOwnerEpoch("canvas-a", "user-a"), getLiveCanvasId: () => "canvas-a", getLiveUserScope: () => "user-a", searchParams: params,
        createdNodes: created, readLiveNodes: () => [existing], persist: async (nodes) => { saved = nodes; },
        consumeUrl: (next) => { remaining = next; }, applyCreated: () => {}, resetAttempt: () => {},
    });
    expect(result).toBe("committed");
    expect(saved.map((node) => node.id)).toEqual(["existing", created[0]!.id]);
    expect(remaining.has("resource")).toBe(false);
});

test("opening a saved rounded placeholder and adding video does not rewrite the existing node", async () => {
    const existing: CanvasNodeData = {
        id: "saved-image", type: CanvasNodeType.Image, title: "原占位图",
        position: { x: 209, y: 43.5 }, width: 720, height: 405,
        metadata: { status: "idle", size: "1824x1024" },
    };
    const original = structuredClone(existing);
    const reopened = preserveHandoffGeometry([existing], resetInterruptedGeneration([existing]));
    expect(reopened[0]).toEqual(original);
    const created = { id: "new-video" } as CanvasNodeData;
    let saved: CanvasNodeData[] = [];
    const result = await commitOwnedCanvasAssetHandoff({
        owner: captureCanvasOwnerEpoch("canvas-a", "user-a"), getLiveCanvasId: () => "canvas-a", getLiveUserScope: () => "user-a",
        searchParams: new URLSearchParams({ mode: "handoff", resource: "video-1" }), createdNodes: [created], readLiveNodes: () => reopened,
        persist: async (nodes) => { saved = nodes; }, consumeUrl: () => {}, applyCreated: () => {}, resetAttempt: () => {},
    });
    expect(result).toBe("committed");
    expect(saved).toEqual([original, created]);
});

test("opening a manually sized placeholder preserves its full saved geometry", () => {
    const existing: CanvasNodeData = {
        id: "manual-image", type: CanvasNodeType.Image, title: "手动占位图",
        position: { x: 41, y: 63 }, width: 600, height: 400,
        metadata: { status: "idle", size: "9:16", manualSize: true },
    };
    const original = structuredClone(existing);
    expect(preserveHandoffGeometry([existing], resetInterruptedGeneration([existing]))[0]).toEqual(original);
});

test("handoff keeps large-difference saved geometry while appending onto the latest concurrent edits", async () => {
    const saved: CanvasNodeData = {
        id: "placeholder", type: CanvasNodeType.Image, title: "原占位图",
        position: { x: 17, y: 83 }, width: 600, height: 400,
        metadata: { status: "idle", size: "9:16" },
    };
    const ordinary = resetInterruptedGeneration([saved]);
    expect(ordinary[0]!.height).not.toBe(saved.height);
    const opened = preserveHandoffGeometry([saved], ordinary);
    expect(opened[0]).toEqual(saved);
    const concurrentlyEdited = { ...saved, position: { x: 91, y: 126 }, title: "并发更新" };
    const latest = preserveHandoffGeometry([concurrentlyEdited], resetInterruptedGeneration([concurrentlyEdited]));
    const external = { id: "concurrent-node" } as CanvasNodeData;
    const created = { id: "new-video" } as CanvasNodeData;
    let persisted: CanvasNodeData[] = [];
    const result = await commitOwnedCanvasAssetHandoff({
        owner: captureCanvasOwnerEpoch("canvas-a", "user-a"), getLiveCanvasId: () => "canvas-a", getLiveUserScope: () => "user-a",
        searchParams: new URLSearchParams({ mode: "handoff", resource: "video-1" }), createdNodes: [created],
        readLiveNodes: () => [...latest, external], persist: async (nodes) => { persisted = nodes; },
        consumeUrl: () => {}, applyCreated: () => {}, resetAttempt: () => {},
    });
    expect(result).toBe("committed");
    expect(persisted).toEqual([concurrentlyEdited, external, created]);
});

test("handoff geometry protection keeps interrupted task recovery metadata", () => {
    const saved: CanvasNodeData = {
        id: "loading-image", type: CanvasNodeType.Image, title: "生成中",
        position: { x: 3, y: 7 }, width: 600, height: 400,
        metadata: { status: "loading", size: "9:16", taskId: "task-1" },
    };
    const recovered = resetInterruptedGeneration([saved]);
    const protectedNodes = preserveHandoffGeometry([saved], recovered);
    expect(protectedNodes[0]!.position).toEqual(saved.position);
    expect(protectedNodes[0]!.width).toBe(saved.width);
    expect(protectedNodes[0]!.height).toBe(saved.height);
    expect(protectedNodes[0]!.metadata).toBe(recovered[0]!.metadata);
    expect(protectedNodes[0]!.metadata?.taskId).toBe("task-1");
});

for (const route of ["first project load", "handoff on already open canvas"]) {
    test(`${route}: protect only captured nodes against delayed media normalization`, () => {
        const guard: HandoffGeometryGuard = { projectId: "canvas-a", active: true, captured: false, ids: new Set() };
        const old = { id: "existing", position: { x: 1, y: 2 }, width: 600, height: 400 } as CanvasNodeData;
        captureHandoffGeometry(guard, "another-canvas", [old]);
        expect(guard.captured).toBe(false);
        captureHandoffGeometry(guard, "canvas-a", [old]);
        expect(guard.captured).toBe(true);
        const edited = { ...old, position: { x: 30, y: 40 }, width: 620, title: "用户并发编辑" };
        const created = { id: "new-video", position: { x: 5, y: 7 }, width: 200, height: 150 } as CanvasNodeData;
        // A later load must not expand the captured set to include new video.
        captureHandoffGeometry(guard, "canvas-a", [edited, created]);
        expect(guard.ids.has(created.id)).toBe(false);
        const updated = [
            { ...edited, position: { x: 2, y: 3 }, width: 300, height: 500, metadata: { naturalWidth: 720 } },
            { ...created, width: 300 },
        ];
        const next = protectHandoffMediaUpdate([edited, created], updated, guard, "canvas-a");
        expect(next[0]).toMatchObject({ id: edited.id, title: edited.title, position: edited.position, width: edited.width, height: edited.height, metadata: { naturalWidth: 720 } });
        expect(next[1]!.width).toBe(300);
        expect(protectHandoffMediaUpdate([edited, created], updated, guard, "canvas-b")[0]!.width).toBe(edited.width);
        expect(protectHandoffMediaUpdate([edited, created], updated, undefined, "canvas-a")).toBe(updated);
    });
}

test("handoff media geometry fails closed before the target nodes are captured", () => {
    const guard: HandoffGeometryGuard = { projectId: "canvas-a", active: true, captured: false, ids: new Set() };
    const current = [{ id: "existing", position: { x: 7, y: 9 }, width: 500, height: 300 } as CanvasNodeData];
    const updated = [{ ...current[0]!, width: 720, height: 405 }];
    expect(protectHandoffMediaUpdate(current, updated, guard, "canvas-a")).toEqual(current);
});
