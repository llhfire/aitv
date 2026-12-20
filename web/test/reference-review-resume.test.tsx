import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { expect, spyOn, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { canResumeReferenceReview, ReferenceReviewResume } from "../src/pages/creative/reference-review-resume";
import { resumeOneClickJob, type OneClickJobDetail } from "../src/services/api/creative-oneclick";
import { http } from "../src/services/api/request";

const job = {
    id: "retry",
    kind: "ad-reference",
    status: "failed",
    stage: "reference-review-02",
    createdAt: "",
    updatedAt: "",
} satisfies OneClickJobDetail["job"];
const merge = { name: "reference-merge", stage: "local_compose", price: 0 };
const resume = { available: true, total: 0, lines: [merge] };

test("仅失败的复核任务且剩余步骤只有零费用合成时允许更换素材", () => {
    expect(canResumeReferenceReview({ job, resume })).toBe(true);
    const blocked: OneClickJobDetail[] = [
        { job },
        { job: { ...job, kind: "ad-skit" }, resume },
        { job: { ...job, stage: "reference-edit-02" }, resume },
        { job: { ...job, status: "running" }, resume },
        { job, resume: { ...resume, available: false } },
        { job, resume: { ...resume, total: 1 } },
        { job, resume: { ...resume, lines: [] } },
        { job, resume: { ...resume, lines: [merge, merge] } },
        { job, resume: { ...resume, lines: [{ ...merge, name: "reference-edit-02" }] } },
        { job, resume: { ...resume, lines: [{ ...merge, price: 1 }] } },
    ];
    for (const item of blocked) expect(canResumeReferenceReview(item)).toBe(false);
});

test("校正入口明确两个必选视频和本次费用", () => {
    const html = renderToStaticMarkup(
        <QueryClientProvider client={new QueryClient()}>
            <ReferenceReviewResume jobId={job.id} busy={false} onResume={() => {}} />
        </QueryClientProvider>,
    );
    expect(html).toContain("更换遮罩与校正视频");
    expect(html).toContain("黑白遮罩视频（必选）");
    expect(html).toContain("校正视频（必选）");
    expect(html).toContain("0 积分");
    expect(html).toContain('type="submit"');
});

test("校正提交两项资源 ID，原有补跑保持无请求体", async () => {
    const request = spyOn(http, "raw").mockResolvedValue({ data: { job } } as never);
    try {
        const assets = { editMask: "mask", editCorrection: "fix" };
        await resumeOneClickJob("a/b", assets);
        await resumeOneClickJob("a/b");
        expect(request.mock.calls[0]?.[0]).toMatchObject({ method: "POST", url: "/oneclick/jobs/a%2Fb/resume", data: assets });
        expect(request.mock.calls[1]?.[0]?.data).toBeUndefined();
    } finally {
        request.mockRestore();
    }
});
