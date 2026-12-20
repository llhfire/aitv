import { expect, test } from "bun:test";
import { changeEditVideos, restoreEditVideos } from "../src/pages/creative/ad-reference-studio";

test("原片草稿只恢复一个原视频、遮罩和校正视频", () => {
    const draft = restoreEditVideos({ editVideo: ["source", "other"], editMask: ["mask", "other"], editCorrection: ["fix", "other"] });
    expect(draft).toEqual({ editVideo: ["source"], editMask: ["mask"], editCorrection: ["fix"] });
    expect(restoreEditVideos({ editVideo: ["source"], editCorrection: ["fix"] }).editCorrection).toEqual([]);
    expect(restoreEditVideos({ editMask: ["mask"], editCorrection: ["fix"] })).toEqual(restoreEditVideos());
});

test("切换原片清除遮罩和校正，更换遮罩清除旧校正", () => {
    const source = changeEditVideos(restoreEditVideos(), "editVideo", ["source"]);
    const mask = changeEditVideos(source, "editMask", ["mask"]);
    const full = changeEditVideos(mask, "editCorrection", ["fix"]);
    expect(full.editCorrection).toEqual(["fix"]);
    expect(changeEditVideos(full, "editMask", ["other"])).toEqual({ ...source, editMask: ["other"] });
    expect(changeEditVideos(full, "editMask", [])).toEqual(source);
    expect(changeEditVideos(full, "editVideo", ["other"])).toEqual({ ...restoreEditVideos(), editVideo: ["other"] });
    expect(changeEditVideos(full, "editVideo", [])).toEqual(restoreEditVideos());
});
