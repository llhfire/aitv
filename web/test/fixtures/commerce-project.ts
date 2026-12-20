import type { CommerceProject } from "../../src/services/api/creative-commerce";

export function makeProject(overrides: Partial<CommerceProject> = {}): CommerceProject {
    return {
        id: "proj-1",
        title: "粉底液带货",
        status: "draft",
        shareText: "",
        productId: "goods-1",
        goods: null,
        feishuUrl: "",
        briefText: "",
        profile: null,
        scriptPlan: null,
        selectedVersionId: "",
        storyboard: [],
        rawVideoIds: [],
        edl: null,
        outputs: [],
        createdAt: "2026-12-17T08:00:00Z",
        updatedAt: "2026-12-17T08:30:00Z",
        ...overrides,
    };
}

export function makePersistedGoods() {
    return {
        productId: "goods-1",
        promotionId: "promo-1",
        shopId: "shop-1",
        title: "轻透控油持妆粉底液 30ml",
        shortTitle: "控油粉底液",
        category: "美妆护肤",
        price: 59,
        originalPrice: 129,
        sold: 23500,
        anchorSuffix: "官方旗舰店",
        shopName: "轻妆官方旗舰店",
        shopScore: 4.9,
        commentCount: 1280,
        commentTags: ["持妆久", "不卡粉"],
        services: ["支持7天无理由", "正品保障"],
        logistics: ["48小时内发货"],
        attributes: { 色号: ["自然色", "象牙白"], 备案号: ["粤G妆网备字"] },
        skus: [
            { skuId: "sku-1", name: "自然色 30ml", price: 129, dealPrice: 59 },
            { skuId: "sku-2", name: "象牙白 30ml", price: 129, dealPrice: 59 },
        ],
        images: ["https://img.example/remote.jpg"],
        detailImages: [],
        importedImageResourceIds: ["img-1", "img-2"],
        videoDesc: "上脸即哑光，通勤一整天不脱妆。",
        authorName: "小雅测评",
        partial: true,
        notice: "仅解析到部分字段，评价标签可能不完整",
    };
}
