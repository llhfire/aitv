import { describe, expect, it } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";

import { CanvasHistoryDetailContent } from "../src/pages/creative/canvas-history-detail";

describe("canvas history detail", () => {
    it("shows the returned error and ordered log messages as text", () => {
        const markup = renderToStaticMarkup(<CanvasHistoryDetailContent data={{ error: "处理失败 <script>", logs: [
            { id: "first", level: "info", message: "第一条", createdAt: "2026-01-01T00:00:00Z" },
            { id: "second", level: "error", message: "第二条 <img src=x onerror=alert(1)>", createdAt: "2026-01-01T00:01:00Z" },
        ] }} />);
        expect(markup).toContain("处理失败 &lt;script&gt;");
        expect(markup).toContain("第二条 &lt;img src=x onerror=alert(1)&gt;");
        expect(markup).not.toContain("<script>");
        expect(markup).not.toContain("<img");
        expect(markup.indexOf("第一条")).toBeLessThan(markup.indexOf("第二条"));
    });
});
