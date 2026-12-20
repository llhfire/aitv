import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { CommerceCapabilityNotices } from "../src/pages/creative/commerce-capability-notices";

function renderNotice(justoneConfigured: boolean, tikhubConfigured: boolean) {
    return renderToStaticMarkup(
        <CommerceCapabilityNotices
            capabilities={{
                justoneConfigured,
                tikhubConfigured,
                asrConfigured: true,
                asrModel: "",
                ffmpeg: true,
                visionConfigured: true,
                videoModelConfigured: true,
                imageModelConfigured: true,
            }}
        />,
    );
}

test("仅配置 JustOneAPI 时可以查询商城商品，只有视频挂车需要额外配置", () => {
    const html = renderNotice(true, false);
    expect(html).toContain("可直接粘贴抖音商城商品链接或商品 ID");
    expect(html).toContain("配置 TikHub");
    expect(html).not.toContain("尚未配置");
    expect(html).toContain('href="/admin/models"');
    expect(renderNotice(true, true)).toBe("");
});

test("未配置 JustOneAPI 时提示可手填，并仅列出缺失的配置", () => {
    const html = renderNotice(false, true);
    expect(html).toContain("可直接填写商品资料");
    expect(html).toContain("配置 JustOneAPI");
    expect(html).not.toContain("TikHub");
    expect(renderNotice(false, false)).toContain("还需配置 TikHub");
});
