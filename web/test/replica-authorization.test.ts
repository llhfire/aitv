import { expect, spyOn, test } from "bun:test";
import { canStartReplica } from "../src/components/creative/replica-authorization";
import { confirmOneClickQuote, type OneClickQuoteBundle } from "../src/services/api/creative-oneclick";
import { http } from "../src/services/api/request";

const offer: OneClickQuoteBundle = {
    supportsReplicaLimit: true,
    quote: { id: "offer-1", kind: "ad-reference", status: "offered", total: 20, expiresAt: new Date(2000).toISOString() },
    lines: [{ stage: "video_generate", price: 20 }],
    replicaShots: [{ kind: "video", startFrame: 0, endFrame: 120, index: 1, seconds: 4 }],
};
test("整片新报价可在明确限额内启动，零额度只接受零报价", () => {
    expect(canStartReplica(offer, 20, 1000)).toBe(true);
    expect(canStartReplica(offer, 21, 1000)).toBe(true);
    for (const limit of [0, 19, -1, NaN, Infinity, 20.1, Number.MAX_SAFE_INTEGER + 1]) {
        expect(canStartReplica(offer, limit, 1000)).toBe(false);
    }
    expect(canStartReplica({ ...offer, quote: { ...offer.quote, total: 0 }, lines: [{ stage: "image", price: 0 }] }, 0, 1000)).toBe(true);
});
test("过期、旧服务、试制、缺少计划和报价不一致时禁止自动提交", () => {
    expect(canStartReplica(offer, 20, 2000)).toBe(false);
    const unsafe: Partial<OneClickQuoteBundle>[] = [
        { supportsReplicaLimit: undefined }, { replicaShots: [] }, { lines: [] },
        { replicaShots: [{ ...offer.replicaShots![0], sourceIndex: 2 }] },
        { quote: { ...offer.quote, status: "reserved" } }, { quote: { ...offer.quote, kind: "ad-skit" } },
        { quote: { ...offer.quote, total: 10 } }, { quote: { ...offer.quote, expiresAt: "invalid" } },
    ];
    for (const bad of unsafe) expect(canStartReplica({ ...offer, ...bad }, 20, 1000)).toBe(false);
});
test("限额确认与手动确认使用独立接口，未知响应不降级重发", async () => {
    const request = spyOn(http, "raw").mockResolvedValue({ data: {} } as never);
    try {
        await confirmOneClickQuote("abc", 0);
        await confirmOneClickQuote("abc");
        request.mockRejectedValueOnce(new Error("结果未知"));
        await expect(confirmOneClickQuote("abc", 20)).rejects.toThrow("结果未知");
        expect(request.mock.calls.map(([c]) => [c.url, c.data])).toEqual([
            ["/oneclick/jobs/quotes/abc/confirm-limited", { maxCredits: 0 }],
            ["/oneclick/jobs/quotes/abc/confirm", undefined],
            ["/oneclick/jobs/quotes/abc/confirm-limited", { maxCredits: 20 }],
        ]);
    } finally {
        request.mockRestore();
    }
});
