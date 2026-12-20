import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";

import { CreativeJobGeneratingStatus } from "../src/components/creative/creative-job-generating-status";
import { CreativeJobStatusPanel } from "../src/components/creative/creative-job-status-panel";
import type { OneClickJob, OneClickJobDetail, OneClickJobHistory } from "../src/services/api/creative-oneclick";

const job: OneClickJob = {
    id: "job-attention",
    kind: "ad-reference",
    status: "needs_attention",
    stage: "reference-edit",
    createdAt: "2026-12-18T15:30:46Z",
    updatedAt: "2026-12-18T15:30:51Z",
    error: "结果待核对，请勿重复提交",
};

function renderPanel(history: OneClickJobHistory) {
    const detail: OneClickJobDetail = { job };
    const noop = () => {};
    return renderToStaticMarkup(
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
        />,
    );
}

test("unconfirmed submission explains what must be reconciled and hides unusable recovery", () => {
    const html = renderPanel({
        steps: [{ name: "reference-edit", status: "submitting", startedAt: "2026-12-18T15:30:46Z" }],
    });
    expect(html).toContain("结果待核对，请勿重复提交");
    expect(html).toContain("上游是否已受理本次请求、生成成片或产生扣费");
    expect(html).toContain("不是检查你填写的素材或参数");
    expect(html).toContain("没有可自动恢复的上游任务号");
    expect(html).not.toContain("尝试取回并继续");
});

test("recorded upstream submission keeps recovery available", () => {
    const html = renderPanel({
        steps: [{
            name: "reference-edit",
            status: "submitted",
            startedAt: "2026-12-18T15:30:46Z",
            submissionRecordedAt: "2026-12-18T15:30:48Z",
        }],
    });
    expect(html).toContain("尝试取回并继续");
    expect(html).toContain("只恢复原任务进度");
    expect(html).not.toContain("没有可自动恢复的上游任务号");
});

test("active job shows illustrative generation phase and 30-second health check copy", () => {
    const activeJob: OneClickJob = { ...job, id: "job-active", status: "running", error: "" };
    const detail: OneClickJobDetail = { job: activeJob };
    const noop = () => {};
    const html = renderToStaticMarkup(
        <CreativeJobStatusPanel
            jobs={[activeJob]}
            selectedJobId={activeJob.id}
            detail={detail}
            history={null}
            showHidden={false}
            busy={false}
            onSelectJob={noop}
            onRefresh={noop}
            onToggleHidden={noop}
            onRecover={noop}
            onHide={noop}
            onRestore={noop}
        />,
    );
    expect(html).toContain("任务正在后台生成");
    expect(html).toContain("正在分析素材与创作需求");
    expect(html).toContain("生成阶段为等待示意");
    expect(html).toContain("每 30 秒自动检查一次任务状态");
    expect(html).not.toContain("每 3 秒");
});

test("voice-only generating status uses audio waiting phases and compact mode is decorative", () => {
    const audioHtml = renderToStaticMarkup(<CreativeJobGeneratingStatus kind="voice-only" />);
    expect(audioHtml).toContain("正在分析文案与配音要求");
    expect(audioHtml).toContain("配音任务正在生成中");

    const compactHtml = renderToStaticMarkup(<CreativeJobGeneratingStatus kind="ad-reference" compact />);
    expect(compactHtml).toContain("正在分析素材与创作需求");
    expect(compactHtml).toContain('aria-hidden="true"');
    expect(compactHtml).not.toContain('role="status"');
});
