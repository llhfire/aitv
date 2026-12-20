import { expect, test } from "bun:test";
import { collectCues, checkVideo, cutList, planFromText } from "../src/pages/creative/media-analysis";
import { exportEDLAsSRT } from "../src/pages/creative/commerce-timeline-bridge";
import type { MediaReport } from "../src/services/api/creative-media-tools";

function sample(action: string, data: Record<string, unknown>, resources = ["A"]): MediaReport {
    return { input: { action, resources, values: {} }, outputs: { [action]: { data, files: [] } } };
}
test("对照价签、赠品、必提词和禁用词，保留原片像素框", () => {
    const r = sample("video-ocr", {
        subtitles: [
            { start_time: 6, end_time: 9, subtitle_text: "到手99元", text_location: { top_left_x: 0, top_left_y: 10, bottom_right_x: 60, bottom_right_y: 90 } },
            { start_time: 14, end_time: 17, subtitle_text: "买一赠一" },
            { start_time: 22, end_time: 24, subtitle_text: "全网最低" },
        ],
    });
    r.input.action = "review";
    r.outputs["asr-subtitles"] = {
        files: [],
        data: {
            subtitles: [
                { start_time: 6.25, end_time: 10, subtitle_text: "到手八十九" },
                { start_time: 13, end_time: 16, subtitle_text: "买一赠二" },
            ],
        },
    };
    const cues = collectCues(r);
    expect(cues[0].box).toEqual([0, 10, 60, 90]);
    expect(cues[1].start).toBe(6250);
    const issues = checkVideo(cues, { price: "89", gift: "2", avoid: "全网最低", spoken: "截止时间", visible: "买一" });
    expect(issues.filter((i) => i.other).map((i) => i.message)).toEqual(["价格不一致，画面 99，口播 89", "赠品数量不一致，画面 1，口播 2"]);
    expect(issues.some((i) => i.message.includes("截止时间"))).toBe(true);
    expect(issues.find((i) => i.message.includes("全网最低"))?.cue?.start).toBe(22000);
    expect(issues).toHaveLength(6);
    expect(
        checkVideo(
            [
                { ...cues[0], text: "原价99元" },
                { ...cues[1], text: "到手0元" },
            ],
            { price: "0" },
        ),
    ).toHaveLength(0);
    expect(checkVideo([cues[0], { ...cues[1], start: 9000 }], {})).toHaveLength(0);
    expect(checkVideo([], { gift: "2" })).toHaveLength(3);
});
test("多集按所选顺序使用源区间，不误用混剪时间或猜测来源", () => {
    const cues = collectCues(
        sample(
            "generate-highlights-microdrama",
            {
                mixvideo_info: [
                    {
                        clips: [
                            { source_video_index: 1, source_start_time: 20, source_end_time: 22, cut_start_time: 0, cut_end_time: 2, score: 4 },
                            { source_video_index: 0, source_start_time: 2, source_end_time: 7 },
                            { source_start_time: 3, source_end_time: 4 },
                        ],
                    },
                ],
            },
            ["A", "B"],
        ),
    );
    expect(cues).toHaveLength(2);
    expect(cues[0]).toMatchObject({ source: "B", start: 20000, end: 22000, score: 4, variant: 1 });
    expect(cutList(cues.reverse()).items.map((i) => i.sourceResourceId)).toEqual(["A", "B"]);
});
test("导出保留原字幕时间，拼接时压缩间隔，语义切片毫秒不再放大", () => {
    const cues = collectCues(
        sample("asr-subtitles", {
            subtitles: [
                { start_time: 0, end_time: 1, subtitle_text: "开头" },
                { start_time: 5.25, end_time: 7, subtitle_text: "结尾" },
            ],
        }),
    );
    expect(exportEDLAsSRT(cutList(cues, true, 9000))).toContain("00:00:05,250 --> 00:00:07,000");
    expect(cutList(cues).subtitles[1]).toMatchObject({ startMs: 1000, endMs: 2750 });
    expect(collectCues(sample("semantic-segment", { document: { segments: [{ start_ms: 25, end_ms: 1000 }] } }))[0].start).toBe(25);
});
test("拍摄稿转镜头时分离台词、动作和花字，保留无法拆列的手写行", () => {
    const version = planFromText("开场｜你好｜近景｜举起杯子｜实测\n\n手写一行").versions[0];
    expect(version.shots[0]).toMatchObject({ spokenText: "你好", camera: "近景", action: "开场 · 举起杯子", overlayHint: "实测" });
    expect(version.shots[1].spokenText).toBe("手写一行");
    expect(version.durationSec).toBe(10);
});
