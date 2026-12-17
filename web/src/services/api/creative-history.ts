import { http } from "@/services/api/request";

export type CanvasHistoryLog = { id: string; level: string; message: string; createdAt: string };
export type CanvasHistoryDetail = { error: string; errorCode?: string; logs: CanvasHistoryLog[] };

export function getCanvasHistoryDetail(id: string, signal: AbortSignal) {
    return http.get<CanvasHistoryDetail>(`/creative-history/tasks/${encodeURIComponent(id)}/detail`, { signal });
}
