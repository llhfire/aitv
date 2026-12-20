import type { OneClickQuoteBundle } from "@/services/api/creative-oneclick";

// A limit belongs only to the new full-length quote produced by this submit.
// Restored quotes, trials and retries always require an explicit decision.
export function canStartReplica(offer: OneClickQuoteBundle, limit: number, now = Date.now()): boolean {
    const { quote, replicaShots, lines } = offer;
    if (offer.supportsReplicaLimit !== true || !Number.isSafeInteger(limit) || limit < 0 || quote?.kind !== "ad-reference" ||
        quote.status !== "offered" || !quote.id || !/^[\w-]+$/.test(quote.id) ||
        !(Date.parse(quote.expiresAt) > now) || !Number.isSafeInteger(quote.total) ||
        quote.total < 0 || quote.total > limit) return false;
    if (!Array.isArray(replicaShots) || !replicaShots.some((s) => s.kind === "video" || s.kind === "still") ||
        replicaShots.some((s) => s.sourceIndex !== undefined)) return false;
    return Array.isArray(lines) && lines.length > 0 &&
        lines.every((line) => Number.isSafeInteger(line.price) && line.price >= 0) &&
        lines.reduce((sum, line) => sum + line.price, 0) === quote.total;
}
