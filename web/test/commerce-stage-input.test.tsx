import { describe, expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { CommerceStageInput } from "../src/pages/creative/commerce-stage-input";
import { makePersistedGoods, makeProject } from "./fixtures/commerce-project";

function renderInput(project: ReturnType<typeof makeProject>) {
    return renderToStaticMarkup(<CommerceStageInput project={project} onProjectChange={() => {}} onNext={() => {}} />);
}

describe("选品与建档", () => {
    test("阶段 1 展示商品解析结果、飞书文档与 Brief 档案字段", () => {
        const project = makeProject({
            goods: makePersistedGoods(),
            briefText: "品牌要求突出 59 元到手价。",
            profile: {
                productName: "手填的商品别名",
                targetAudience: "通勤油皮女生",
                coreSellingPoints: ["12 小时持妆", "不卡粉"],
                promoMechanism: "到手价 59 元",
                creatorPersona: "真实测评姐姐",
                avoidWords: ["最", "根治"],
            },
        });
        const html = renderInput(project);
        expect(html).toContain('value="手填的商品别名"');
        expect(html).toContain("一键解析商品信息");
        expect(html).toContain("一键抓取公开飞书文档");
        expect(html).toContain("轻透控油持妆粉底液 30ml");
        expect(html).toContain("¥59");
        expect(html).toContain("自然色 30ml");
        expect(html).toContain("支持7天无理由");
        expect(html).toContain("部分解析");
        expect(html).toContain("/resources/img-1/file");
        expect(html).toContain("目标人群");
        expect(html).toContain("保存档案");
        expect(html).toContain("下一步：AI 生成脚本矩阵与拍摄指引");
    });

    test("重新打开已解析但未手填档案的项目时恢复分享文案和商品名称", () => {
        const goods = makePersistedGoods();
        const shareText = "抖音商城 https://v.douyin.com/mall-example/";
        const html = renderInput(makeProject({ shareText, goods }));
        expect(html).toContain(shareText);
        expect(html).toContain('value="控油粉底液"');
        const withoutShortTitle = renderInput(makeProject({ goods: { ...goods, shortTitle: "", partial: false } }));
        expect(withoutShortTitle).toContain('value="轻透控油持妆粉底液 30ml"');
    });
});
