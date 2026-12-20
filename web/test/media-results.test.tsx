import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { MemoryRouter } from "react-router";
import { MediaResults } from "../src/pages/creative/media-results";
import type { MediaReport } from "../src/services/api/creative-media-tools";

function show(action: string, data: Record<string, unknown>, review?: MediaReport["review"]) {
    return renderToStaticMarkup(
        <MemoryRouter>
            <MediaResults report={{ input: { action, resources: ["source"], values: {} }, outputs: { [action]: { data, files: [] } }, review }} job="job" completed />
        </MemoryRouter>,
    );
}

test("交付编号和画质的极值仍能读出", () => {
    expect(show("extract-video-invisible-watermark", { watermark_contents: [{ watermark_content: "9223372036854775807" }] })).toContain("交付编号 · 9223372036854775807");
    expect(show("assess-video-quality", { vq_score: 0 })).toContain("画质得分 0 / 100");
});
test("仅视频转写显示原片核对和拼接入口", () => {
    const data = { duration: 2, subtitles: [{ start_time: 0, end_time: 2, subtitle_text: "测试" }] };
    const video = show("asr-subtitles", data),
        audio = show("asr-subtitles", { ...data, audio_only: true });
    expect(video).toContain("沿用口播核对成片");
    expect(video).toContain("新建项目并拼接所选片段");
    expect(audio).not.toContain("沿用口播核对成片");
    expect(audio).not.toContain("新建项目并拼接所选片段");
    expect(audio).toContain("导出所选字幕");
});
test("核对报告回显人工备注，剧本完成后可继续解说", () => {
    expect(show("review", {}, { revision: 1, values: { price: "10" }, notes: { 0: "已人工核实" } })).toContain("已人工核实");
    expect(show("drama-script", { can_recap: true, document: { dialogues: ["戏剧片段"] } })).toContain("用这个剧本制作解说");
});
