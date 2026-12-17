import { http } from "@/services/api/request";

export type ArchiveMedia = { id: string; name: string };
export type ArchiveWork = { title: string; type: string; status: string; files: ArchiveMedia[] | null };
export type CreativeArchive = { works: ArchiveWork[] | null; media: ArchiveMedia[] | null; canvases: number };

export function getCreativeArchive(signal?: AbortSignal) {
    return http.get<CreativeArchive>("/creative-legacy", { signal });
}
