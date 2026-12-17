import { http } from "@/services/api/request";

export type Stage = { Stage: string; Label: string; Model: string; Endpoint: string; Verified: boolean; HasKey: boolean };
export type Price = { Stage: string; Label: string; Amount: number; Configured: boolean };
export type Account = { ID: string; Username: string; Role: string; Disabled: boolean; Credits: number };
export type OperationRecord = { ID: string; Owner: string; Actor: string; Kind: string; Status: string; Amount: number; CreatedAt: string };
const prefix = "/creative-operations";
export const creativeOperations = {
    models: () => http.get<{ models: Stage[]; prices: Price[] }>(`${prefix}/models`),
    accounts: (page: number) => http.get<{ accounts: Account[]; total: number; page: number }>(`${prefix}/accounts`, { params: { page } }),
    data: (category: string, owner: string, status: string, page: number) => http.get<{ rows: OperationRecord[]; total: number; page: number }>(`${prefix}/data`, { params: { category, owner, status, page } }),
    saveModel: (data: { stage: string; model: string; endpoint: string; key: string }) => http.post(`${prefix}/models/save`, data),
    verifyModel: (stage: string) => http.post(`${prefix}/models/verify`, { stage }, { timeout: 30000 }),
    savePrice: (stage: string, amount: number) => http.post(`${prefix}/models/price`, { stage, amount }),
    createAccount: (username: string, secret: string) => http.post(`${prefix}/accounts/create`, { username, secret }),
    grant: (data: { accountId: string; operationId: string; reason: string; amount: number }) => http.post(`${prefix}/accounts/grant`, data),
};
