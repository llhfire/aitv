import { expect, spyOn, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { ReplicaPlan, revisionRequest } from "../src/components/creative/replica-plan";
import { formatStepName } from "../src/components/creative/creative-studio-constants";
import { ReferenceModes, replicaRequest, restoreMode } from "../src/pages/creative/reference-modes";
import { canResumeReferenceReview } from "../src/pages/creative/reference-review-resume";
import { resumeOneClickJob, type ReplicaAsset, type ReplicaShot } from "../src/services/api/creative-oneclick";
import { http } from "../src/services/api/request";

const asset: ReplicaAsset = {
    step: "replica-video-02",
    resourceId: "latest",
    versions: ["v1", "v2"],
    redoTotal: 99,
    restoreTotal: 0,
};

const shots: ReplicaShot[] = [
    { kind: "still", startFrame: 0, endFrame: 3, seconds: 0, index: 1 },
    { kind: "pass", startFrame: 3, endFrame: 365, seconds: 0 },
    { kind: "video", startFrame: 365, endFrame: 405, seconds: 4, index: 2 },
];

test("复刻模式独立恢复，报价只传原片、商品图和编辑文字", () => {
    const html = renderToStaticMarkup(<ReferenceModes mode={restoreMode("replica")} disabled={false} onChange={() => {}} />);
    expect(html).toContain("原片复刻（C 方案）");
    expect(html.match(/type="radio"/g)).toHaveLength(3);
    expect(html.match(/checked=""/g)).toHaveLength(1);
    expect(restoreMode("edit")).toBe("edit");
    expect(restoreMode("reference")).toBe("reference");
    expect(replicaRequest(["src"], ["pack"], " 修改印刷 ", " 保留红绳 ")).toEqual({
        input: { referenceMode: "replica", referenceVideo: "src", productRefs: ["pack"], productNote: "修改印刷", extraNote: "保留红绳" },
    });
    expect(replicaRequest([], ["pack"], "修改", "").error).toBeTruthy();
    expect(replicaRequest(["src"], ["a","b"], "修改", "").error).toBeTruthy();
    expect(replicaRequest(["src"], ["a"], "", " ", true).input).toEqual({
        referenceMode: "replica", referenceVideo: "src", productRefs: ["a"], replicaEnhanced: true,
        productNote: "", extraNote: "",
    });
});

test("镜头计划按服务端时间窗展示，视频按提供的补帧秒数报价，直通镜头不提交", () => {
    const html = renderToStaticMarkup(<ReplicaPlan shots={shots} />);
    expect(html).toContain("定帧替换");
    expect(html).toContain("0.000–0.100 秒");
    expect(html).toContain("362 帧 · 不提交生成");
    expect(html).toContain("40 帧 · 生成 4 秒");
    expect(html).not.toContain("重做");
    expect(formatStepName("replica-video-02")).toContain("镜头 2");
});

test("分镜复核不显示遮罩选项，当前片段与历史版本按服务端权限分别展示", () => {
    const job = { id: "id", kind: "ad-reference", mode: "replica", status: "failed", stage: "reference-review-02", createdAt: "", updatedAt: "" } as const;
    const resume = { available: true, total: 0, lines: [{ name: "reference-merge", stage: "local_compose", price: 0 }] };
    expect(canResumeReferenceReview({ job, resume })).toBe(false);
    const history = { events: [{ id: "r", stage: "reference-review-02", createdAt: "", status: "review_blocked", message: "下层礼盒旧字残留" }] };
    const html = renderToStaticMarkup(<ReplicaPlan shots={shots} assets={[asset]} history={history} onRevise={() => {}} />);
    expect(html).toContain("下层礼盒旧字残留");
    expect(html).toContain("2 个历史版本");
    expect(html).toContain("最多 99 积分");
    const hidden = renderToStaticMarkup(<ReplicaPlan shots={shots} assets={[{...asset, redoTotal: undefined}]} onRevise={() => {}} />);
    expect(hidden).not.toContain("重做此视频");
    expect(renderToStaticMarkup(<ReplicaPlan shots={shots} assets={[asset]} />)).not.toContain("重做此视频");
});

test("重做失败后仍可恢复历史片段，缺少当前资源时不显示直接重做", () => {
    const empty = { ...asset, resourceId: "" };
    expect(revisionRequest(empty)).toBeNull();
    expect(revisionRequest(empty, "v1")).toEqual({
        replicaStep: empty.step, expectedResourceId: "", version: "v1", maxCredits: 0,
    });
    const html = renderToStaticMarkup(<ReplicaPlan shots={shots} assets={[empty]} onRevise={() => {}} />);
    expect(html).toContain("采用此版本");
    expect(html).toContain("历史版本 1");
    expect(html).not.toContain("当前版本");
    expect(html).not.toContain("重做此视频");
    expect(formatStepName("prior-replica-video-02-abc")).toContain("镜头 2");
    for (const assets of [null, [], [{ ...empty, versions: [] }]]) {
        expect(renderToStaticMarkup(<ReplicaPlan shots={shots} assets={assets} />)).not.toContain("预览视频片段");
    }
});

test("重做、恢复和补跑都携带确认过的费用上限，版本不可用时不创建请求", async () => {
    const request = spyOn(http, "raw").mockResolvedValue({ data: {} } as never);
    try {
        const redo = revisionRequest(asset);
        const restore = revisionRequest(asset, "v1");
        if (!redo || !restore) throw Error("操作丢失");
        await resumeOneClickJob("job", redo);
        await resumeOneClickJob("job", restore);
        await resumeOneClickJob("job", { maxCredits: 8 });
        expect(request.mock.calls.map(([config]) => config.data)).toEqual([
            { replicaStep: "replica-video-02", expectedResourceId: "latest", maxCredits: 99 },
            { replicaStep: "replica-video-02", expectedResourceId: "latest", version: "v1", maxCredits: 0 },
            { maxCredits: 8 },
        ]);
        expect(revisionRequest(asset, "foreign")).toBeNull();
        expect(revisionRequest({...asset, restoreTotal: undefined}, "v1")).toBeNull();
        expect(revisionRequest({...asset, redoTotal: -1})).toBeNull();
    } finally {
        request.mockRestore();
    }
});
