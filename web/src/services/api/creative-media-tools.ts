import { http } from "./request";

export type MediaField = {
    key: string;
    label: string;
    kind: "select" | "number" | "text" | "checkbox";
    default: string;
    options?: string[];
    min?: number;
    max?: number;
    required?: boolean;
};
export type MediaTool = { id: string; label: string; hint: string; max: number; group: string; fields: MediaField[] | null; steps: string[] };
export type MediaCatalog = { tools: MediaTool[]; prices: Record<string, number>; online: boolean; configured: boolean };
export type MediaToolInput = { action: string; resources: string[]; values: Record<string, string>; transcriptJob?: string; scriptJob?: string; project?: string };
export type MediaOutput = { data: Record<string, unknown>; files: { id: string; kind: "video" | "image" }[] };
export type MediaReview = { revision: number; values: Record<string, string>; notes: Record<number, string> };
export async function saveMediaReview(job: string, data: MediaReview) {
    const response = await http.raw<MediaReview>({ method: "POST", url: "/oneclick/jobs/" + encodeURIComponent(job) + "/review", data });
    return response.data;
}
export type MediaReport = { review?: MediaReview | null; input: MediaToolInput; outputs: Record<string, MediaOutput> };
export async function getMediaCatalog(signal: AbortSignal) {
    const response = await http.raw<MediaCatalog>({ method: "GET", url: "/oneclick/jobs/media-tools", signal });
    return response.data;
}
