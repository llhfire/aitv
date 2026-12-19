import { http } from "@/services/api/request";

export type PromoterAssignment = {
    id: string;
    promoterUserId: string;
    productId: string;
    productTitle: string;
    shortTitle: string;
    category: string;
    shopName: string;
    coverUrl: string;
    salePrice: number;
    note: string;
    assignedBy: string;
    createdAt: string;
    updatedAt: string;
    relatedProjectCount: number;
    relatedVideoCount: number;
};

export type PromoterStats = {
    assignedProductCount: number;
    relatedProjectCount: number;
    relatedVideoCount: number;
    leadCount: number;
    orderCount: number;
    gmvFen: number;
    attributionStatus: "pending_integration" | string;
};

export type PromoterAssignmentsResult = {
    assignments: PromoterAssignment[];
    total: number;
};

export function getPromoterAssignments(signal?: AbortSignal) {
    return http.get<PromoterAssignmentsResult>("/promoter/assignments", { signal });
}

export function getPromoterStats(signal?: AbortSignal) {
    return http.get<PromoterStats>("/promoter/stats", { signal });
}
