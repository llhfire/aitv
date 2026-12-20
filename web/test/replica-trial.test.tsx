import { expect, spyOn, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { ReplicaPlan, approvalImages } from "../src/components/creative/replica-plan";
import { ImageApproval } from "../src/components/creative/creative-job-status-panel";
import { formatStepName } from "../src/components/creative/creative-studio-constants";
import { ReplicaTrialForm, trialRequest, trialTargets } from "../src/pages/creative/replica-trial";
import { replicaRequest } from "../src/pages/creative/reference-modes";
import { createOneClickQuote, resumeOneClickJob, type ReplicaShot, type TrialSettings } from "../src/services/api/creative-oneclick";
import { http } from "../src/services/api/request";

const shots: ReplicaShot[] = [
    { kind: "still", startFrame: 0, endFrame: 3, index: 1, seconds: 0 },
    ...[2, 4, 7, 8].map((index) => ({ kind: "video" as const, startFrame: index * 60, endFrame: index * 60 + 52, index, seconds: 4 })),
    { kind: "pass", startFrame: 532, endFrame: 690, seconds: 0 },
];
const settings: TrialSettings = { mode: "reference", keyframes: 3, captions: true, note: " 换两只盒子 " };
const trial: ReplicaShot[] = [
    { ...shots[1], ...settings, index: 1, sourceIndex: 2 },
    { ...shots[2], mode: "edit", keyframes: 0, captions: true, index: 2, sourceIndex: 4 },
    { ...shots[3], mode: "reference", keyframes: 2, captions: false, note: "只改印刷", index: 3, sourceIndex: 7 },
];

const images = ["01", "01-k02", "01-k03", "03", "03-k02"].map((n) => ({
    resourceId: "frame-" + n, step: "replica-image-" + n,
}));

test("只允许整片的动态镜头另建试制，整片增强可选，试制不能递归", () => {
    expect(trialTargets(shots).map((shot) => shot.index)).toEqual([2, 4, 7, 8]);
    expect(trialTargets([{ ...shots[1], ...settings }])).toHaveLength(1);
    expect(trialTargets(trial)).toHaveLength(0);
    expect(trialRequest("job", shots, {})).toBeNull();
    expect(trialRequest("job", shots, { 1: settings })).toBeNull();
    expect(trialRequest("job", shots, { 2: settings, 4: settings, 7: settings, 8: settings })).toBeNull();
    expect(renderToStaticMarkup(<ReplicaTrialForm jobId="job" shots={trial} busy={false} request={() => {}}/>)).toBe("");
    expect(replicaRequest(["a"], ["b"], "abc", "", true).input?.replicaEnhanced).toBe(true);
    expect(replicaRequest(["a"], ["b"], "abc", "").input).not.toHaveProperty("replicaEnhanced");
});

test("试制报价只使用原任务和镜头参数，独立字幕可关闭，编辑不发关键帧", async () => {
    const request = spyOn(http, "raw").mockResolvedValue({ data: {} } as never);
    try {
        const input = trialRequest("job", shots, {
            2: settings,
            4: { ...settings, mode: "edit", note: "" },
            7: { ...settings, keyframes: 2, captions: false, note: "只改印刷" },
        });
        await createOneClickQuote("ad-reference", input);
        expect(request.mock.calls[0]?.[0].data).toEqual({
            kind: "ad-reference",
            input: { referenceMode: "replica", replicaTrial: { sourceJobId: "job", shots: [
                { index: 2, mode: "reference", keyframes: 3, captions: true, note: "换两只盒子" },
                { index: 4, mode: "edit", keyframes: 0, captions: true, note: "" },
                { index: 7, mode: "reference", keyframes: 2, captions: false, note: "只改印刷" },
            ] } },
        });
    } finally { request.mockRestore(); }
});

test("预览和历史按原镜头编号展示全部关键帧，审批排除视频，不默认选中", async () => {
    const assets = [...images.slice(0, 3), { step: "replica-video-01", resourceId: "raw", captionedResourceId: "sub" }, ...images.slice(3)];
    const html = renderToStaticMarkup(<ReplicaPlan shots={trial} assets={assets} />);
    expect(html).toContain("原镜头 4 · 编辑对照");
    expect(html).toContain("预览原镜头 2 · 关键帧 3");
    expect(html).toContain("预览字幕回填视频");
    expect(html).toContain("预览原镜头 7 · 关键帧 2");
    expect(html).toContain("只改印刷");
    expect(formatStepName("replica-video-02", trial)).toBe("原镜头 4 · 编辑原视频");
    expect(formatStepName("prior-replica-image-03-k02-abc", trial)).toBe("原镜头 7 · 关键帧 2（历史版本）");
    expect(approvalImages(trial, assets.slice(1))).toHaveLength(0);
    const selected = approvalImages(trial, assets);
    expect(selected).toEqual(images);
    const approved = renderToStaticMarkup(<ImageApproval images={images} shots={trial} busy={false} total={33} onApprove={() => {}} />);
    expect(approved).not.toContain('checked=""');
    expect(approved).toContain('disabled=""');
    expect(approved).toContain("33 积分");
    const request = spyOn(http, "raw").mockResolvedValue({ data: {} } as never);
    try {
        await resumeOneClickJob("trial", { approvedImages: selected.map((asset) => asset.resourceId), maxCredits: 33 });
        expect(request.mock.calls[0]?.[0].data).toEqual({ approvedImages: images.map((asset) => asset.resourceId), maxCredits: 33 });
    } finally { request.mockRestore(); }
});

test("编辑关键帧按系统报价展示并逐张确认，旧单图任务无需审批", () => {
    const edit = [{ ...trial[1], keyframes: 2 as const }];
    const pair = ["02", "02-k02"].map((n) => ({ step: "replica-image-" + n, resourceId: "frame-" + n }));
    const html = renderToStaticMarkup(<ReplicaPlan shots={edit} assets={pair} />);
    expect(html).toContain("商品图 + 2 张");
    expect(html).toContain("预览原镜头 4 · 关键帧 2");
    expect(approvalImages(edit, pair)).toEqual(pair);
    expect(approvalImages(edit, pair.slice(1))).toEqual([]);
    expect(approvalImages([{ ...trial[1], keyframes: undefined }], pair)).toEqual([]);
});
