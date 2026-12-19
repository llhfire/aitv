import { compactApiParams, http } from "@/services/api/request";

export type CreditLedgerEntry = {
    id: string;
    delta: number;
    balanceAfter: number;
    reason: string;
    createdAt: string;
};

export type CreditLedgerPage = {
    entries: CreditLedgerEntry[];
    total: number;
    page: number;
    pageSize: number;
    balance: number;
};

export function getMyCreditLedger(page = 1, pageSize = 20, signal?: AbortSignal) {
    return http.get<CreditLedgerPage>("/credits/ledger", {
        params: compactApiParams({ page, pageSize }),
        signal,
    });
}
