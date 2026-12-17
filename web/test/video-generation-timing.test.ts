import { describe, expect, test } from "bun:test";

import { formatVideoGenerationElapsed, videoGenerationTiming } from "../src/lib/canvas/video-generation-timing";
import type { GenerationTask } from "../src/services/api/task-center";

const completed = {
    id: "task-1",
    type: "canvas_video",
    status: "succeeded",
    attempts: 1,
    prompt: "",
    createdAt: "2026-12-16T00:22:07.42664-08:00",
    completedAt: "2026-12-16T00:24:45.750313-08:00",
    updatedAt: "2026-12-16T00:24:45.750313-08:00",
    outputs: [{ outputIndex: 0, mediaType: "video", resourceId: "result-1" }],
} as GenerationTask;

describe("video generation timing", () => {
    test("measures the whole task from submission to durable completion", async () => {
        const timing = await videoGenerationTiming(completed, "result-1");
        expect(timing?.elapsed).toBe("2分钟38.3秒");
        expect(timing?.submittedAt).toBe(completed.createdAt);
        expect(timing?.completedAt).toBe(completed.completedAt);
    });

    test("does not attribute another output or an unfinished task to the displayed video", async () => {
        expect(await videoGenerationTiming(completed, "another-video")).toBeNull();
        expect(await videoGenerationTiming({ ...completed, status: "running" }, "result-1")).toBeNull();
        expect(await videoGenerationTiming({ ...completed, outputs: [] }, "result-1")).toBeNull();
    });

    test("handles offsets and rejects invalid or reversed timestamps", async () => {
        expect(await formatVideoGenerationElapsed("2026-12-16T00:00:00-08:00", "2026-12-16T08:00:01.200Z")).toBe("1.2秒");
        expect(await formatVideoGenerationElapsed("bad", completed.completedAt!)).toBeNull();
        expect(await formatVideoGenerationElapsed(completed.completedAt!, completed.createdAt)).toBeNull();
    });
});
