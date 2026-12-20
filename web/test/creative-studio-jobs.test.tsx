import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";

import { CreativeJobStatusPanel } from "../src/components/creative/creative-job-status-panel";
import { formatJobMode, formatJobSpec, hasCopyableSummary, inputSummaryRows } from "../src/components/creative/creative-job-meta";
import { formatStepName } from "../src/components/creative/creative-studio-constants";
import type { OneClickJob, OneClickJobDetail, OneClickJobHistory } from "../src/services/api/creative-oneclick";

describe("creative studio job display helpers", () => {
    test("formats segmented long video step names", () => {
        expect(formatStepName("reference-new")).toBe("参考生成新片");
        expect(formatStepName("reference-new-01")).toBe("参考生成新片（第 1 段）");
        expect(formatStepName("reference-edit-12")).toBe("编辑原视频（第 12 段）");
        expect(formatStepName("reference-merge")).toBe("合并成片");
        expect(formatStepName("reference-new-01")).not.toBe("reference-new-01");
    });

    test("derives mode labels and summary rows without raw media ids", () => {
        expect(formatJobMode("ad-reference", "edit")).toBe("编辑原视频");
        expect(formatJobMode("ad-reference", "reference")).toBe("参考生成新片");
        expect(formatJobMode("drama-studio", "character")).toBe("角色定妆");
        expect(formatJobSpec({ durationSec: 31, ratio: "9:16" })).toBe("31 秒 · 9:16");
        const rows = inputSummaryRows("ad-reference", {
            mode: "edit",
            productNote: "只替换桌上的杯子",
            extraNote: "保持镜头不变",
            hasEditVideo: true,
            editImageCount: 1,
        });
        expect(rows).toContainEqual({ label: "创作模式", value: "编辑原视频" });
        expect(rows).toContainEqual({ label: "创作要求", value: "只替换桌上的杯子" });
        expect(rows).toContainEqual({ label: "使用素材", value: "1 个原视频、1 张参考图" });
        expect(JSON.stringify(rows)).not.toContain("resource-");
        expect(hasCopyableSummary({ productNote: "x" })).toBe(true);
        expect(hasCopyableSummary({ hasEditVideo: true })).toBe(false);
    });
});

describe("creative job status panel resume affordance", () => {
    test("renders unfinished steps and total for a failed long video job", () => {
        const job: OneClickJob = {
            id: "job-long",
            kind: "ad-reference",
            status: "failed",
            title: "编辑原片 · 替换产品",
            mode: "edit",
            createdAt: "2026-12-18T15:30:46Z",
            updatedAt: "2026-12-18T15:30:51Z",
            error: "第 2 段编辑失败",
        };
        const detail: OneClickJobDetail = {
            job,
            resume: {
                available: true,
                total: 50,
                lines: [
                    { name: "reference-edit-02", stage: "video_edit", price: 40 },
                    { name: "reference-merge", stage: "local_compose", price: 10 },
                ],
            },
        };
        const history: OneClickJobHistory = { steps: [{ name: "reference-edit-02", status: "failed", startedAt: "2026-12-18T15:30:46Z" }] };
        const noop = () => {};
        const html = renderToStaticMarkup(
            <CreativeJobStatusPanel
                jobs={[job]}
                selectedJobId={job.id}
                detail={detail}
                history={history}
                showHidden={false}
                busy={false}
                onSelectJob={noop}
                onRefresh={noop}
                onToggleHidden={noop}
                onRecover={noop}
                onHide={noop}
                onRestore={noop}
                onResume={noop}
            />,
        );
        expect(html).toContain("可按未完成步骤补跑");
        expect(html).toContain("编辑原视频（第 2 段）");
        expect(html).toContain("合并成片");
        expect(html).toContain("本次预计最多补扣 50 积分");
        expect(html).toContain("补跑未完成步骤");
    });
});
