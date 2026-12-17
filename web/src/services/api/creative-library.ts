import { http } from "@/services/api/request";
import type { RemoteResource } from "@/services/api/resources";

export type CreativeLibraryPageResult = { resources: RemoteResource[]; hasNext: boolean };

export function listCreativeLibrary(page: number, signal?: AbortSignal) {
    return http.get<CreativeLibraryPageResult>("/resources", { params: { page }, signal });
}

export type MediaLineage = {
    versions: { resourceId: string; sequence: number }[] | null;
    lineage: {
        versions: { title: string; resourceId: string; version: number }[] | null;
        current: { canvasId: string; canvasTitle: string }[] | null;
        history: { canvasId: string; canvasTitle: string; snapshotId: string; revision: number }[] | null;
        projects: { projectId: string; projectName: string }[] | null;
    };
};

const path = (id: string) => encodeURIComponent(id);
export const creativeMediaDetails = {
    tags: (id: string) => http.get<{ tags: string[] }>(`/materials/tags/${path(id)}`),
    updateTag: (id: string, action: "add" | "remove", tag: string) => http.post(`/materials/tags/${path(id)}`, { action, tag }),
    lineage: (id: string) => http.get<MediaLineage>(`/materials/lineage/${path(id)}`, { timeout: 30000 }),
    addVersion: (id: string, resourceId: string) => http.post(`/materials/lineage/${path(id)}`, { resourceId }),
};
