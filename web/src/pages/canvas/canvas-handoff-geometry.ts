import type { CanvasNodeData } from "@/types/canvas";

export type HandoffGeometryGuard = { projectId: string; active: boolean; captured: boolean; ids: Set<string> };

export function captureHandoffGeometry(guard: HandoffGeometryGuard | undefined, projectId: string, nodes: readonly CanvasNodeData[]) {
    if (!guard?.active || guard.captured || guard.projectId !== projectId) return;
    guard.ids = new Set(nodes.map((node) => node.id));
    guard.captured = true;
}

// Restore geometry from the same incoming version, not a previously read
// snapshot. Existing recovery metadata stays intact and three-way merging can
// still incorporate edits made while the document was loading.
export function preserveHandoffGeometry(original: readonly CanvasNodeData[], normalized: CanvasNodeData[], ids?: ReadonlySet<string>): CanvasNodeData[] {
    const byId = new Map(original.filter((node) => !ids || ids.has(node.id)).map((node) => [node.id, node]));
    let changed = false;
    const result = normalized.map((node) => {
        const previous = byId.get(node.id);
        if (!previous || (node.width === previous.width && node.height === previous.height && node.position.x === previous.position.x && node.position.y === previous.position.y)) return node;
        changed = true;
        return { ...node, position: previous.position, width: previous.width, height: previous.height };
    });
    return changed ? result : normalized;
}

export function protectHandoffMediaUpdate(current: CanvasNodeData[], updated: CanvasNodeData[], guard: HandoffGeometryGuard | undefined, projectId: string) {
    if (!guard?.active) return updated;
    // Fail closed while the target has not been captured: never silently let a
    // media decode rewrite existing geometry during a handoff load.
    if (!guard.captured || guard.projectId !== projectId) return preserveHandoffGeometry(current, updated);
    return preserveHandoffGeometry(current, updated, guard.ids);
}
