import { describe, expect, it } from "bun:test";

import { resourceDownloadUrl, resourceFileUrl, resourceThumbnailUrl } from "../src/services/api/resources";

describe("creative library media URLs", () => {
    it("separates thumbnail, inline playback, and explicit original download endpoints", () => {
        const id = "res_demo_123";
        expect(resourceThumbnailUrl(id)).toBe("/api/resources/res_demo_123/thumbnail");
        expect(resourceFileUrl(id)).toBe("/api/resources/res_demo_123/file");
        expect(resourceDownloadUrl(id)).toBe("/api/resources/res_demo_123/file?download=1");
    });
});
