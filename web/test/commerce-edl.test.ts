import { expect, test } from "bun:test";
import fixture from "../../fixtures/editing/source-cues.json";
import { assembleEDL, buildMediaCutList, updateEDLItem } from "../src/pages/creative/commerce-edl";
import { buildTimelineExportDraft, exportEDLAsSRT } from "../src/pages/creative/commerce-timeline-bridge";
import type { CommerceEDL, CommerceProject } from "../src/services/api/creative-commerce";

test("预览、时间线与 SRT 按同一份原片字幕裁剪和变速", () => {
    const edl = fixture as unknown as CommerceEDL;
    const result = assembleEDL(edl);
    expect(result.subtitles).toEqual(fixture.expected);
    expect(result.durationMs).toBe(4500);
    const draft = buildTimelineExportDraft({ edl, id: "sample" } as CommerceProject);
    expect(draft.durationMs).toBe(4500);
    expect(draft.clips.map((i) => i.startMs)).toEqual([0, 1000, 2500]);
    expect(exportEDLAsSRT(edl)).toContain("00:00:02,500 --> 00:00:04,500");
    const disabled = updateEDLItem(edl, "a", { enabled: false });
    expect(disabled.subtitles).toEqual([{ ...fixture.expected[2], startMs: 1000, endMs: 3000 }]);
    expect(updateEDLItem(disabled, "a", { enabled: true }).subtitles).toEqual(fixture.expected);
    expect(edl.items[1].enabled).toBe(true);
});

test("识别结果按选择顺序重排，片段描述不烧进画面", () => {
    const edl = buildMediaCutList([
        { source: "B", channel: "口播", start: 5000, end: 7000, text: " 甲 " },
        { source: "A", channel: "片段", start: 0, end: 500, text: "精彩片段" },
        { source: "A", channel: "画面", start: 0, end: 1000, text: "乙" },
    ]);
    const faster = updateEDLItem(edl, "clip-0", { speed: 2 });
    expect(faster.subtitles.map((s) => [s.text, s.startMs, s.endMs])).toEqual([
        ["甲", 0, 1000],
        ["乙", 1500, 2500],
    ]);
    expect(edl.items[0].sourceSubtitles?.[0].startMs).toBe(5000);
});

test("整片字幕保留原片时间，手写全局字幕保持独立", () => {
    const edl = buildMediaCutList(
        [
            { source: "A", channel: "口播", start: 5000, end: 7000, text: "乙" },
            { source: "A", channel: "口播", start: 500, end: 1500, text: "甲" },
        ],
        true,
        9000,
    );
    expect(edl.items).toHaveLength(1);
    expect(edl.subtitles.map((s) => s.startMs)).toEqual([500, 5000]);
    expect(updateEDLItem(edl, "clip-0", { sourceSubtitles: undefined, speed: 2 }).subtitles).toEqual(edl.subtitles);
});
