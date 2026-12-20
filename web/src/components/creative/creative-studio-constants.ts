import type { CoreStudioKind, OneClickKind, ReplicaShot } from "@/services/api/creative-oneclick";

/** 进行中任务向服务端校验状态的最短轮询间隔。 */
export const ONECLICK_ACTIVE_POLL_INTERVAL_MS = 30_000;

export const ONECLICK_KIND_NAMES: Record<OneClickKind, string> = {
    "marketing-studio": "产品口播广告",
    "drama-studio": "短剧创作",
    "ad-reference": "参考广告创作",
    "ad-skit": "搞笑带货小剧场",
    "voice-only": "生成配音",
    mediakit: "视频处理",
};

export const ONECLICK_STATUS_LABELS: Record<string, string> = {
    queued: "等待处理",
    running: "正在处理",
    completed: "已完成",
    ready: "已完成",
    image_approved: "关键帧已人工批准",
    review_passed: "复核通过",
    review_blocked: "待返工",
    failed: "失败",
    needs_attention: "结果待核对",
    submitted: "已记录提交结果",
    upstream_failed: "上游失败，待核对",
    recovery_requested: "已请求取回",
    submitting: "准备提交",
};

export const ONECLICK_STAGE_LABELS: Record<string, string> = {
    image_generate: "生成图片",
    image_edit: "编辑图片",
    video_generate: "生成视频",
    video_edit: "编辑视频",
    general_text: "撰写文本",
    voice_generate: "生成配音",
    lip_sync: "对口型",
    local_compose: "合成视频",
    drama_draft: "编写短剧初稿",
    drama_review: "审核短剧剧本",
    drama_rewrite: "修订短剧终稿",
    skit_draft: "构思小剧场脚本",
    skit_review: "润色小剧场脚本",
};

export type StudioRouteMeta = {
    kind: CoreStudioKind;
    navId: string;
    path: string;
    title: string;
    shortTitle: string;
    description: string;
};

export const CORE_STUDIOS: StudioRouteMeta[] = [
    {
        kind: "marketing-studio",
        navId: "studio-marketing",
        path: "/studio/marketing",
        title: "产品口播广告",
        shortTitle: "产品口播广告",
        description: "上传产品与出镜人物素材，选择自动出首帧或复用已有首帧，直接生成口播带货视频。",
    },
    {
        kind: "drama-studio",
        navId: "studio-drama",
        path: "/studio/drama",
        title: "短剧创作",
        shortTitle: "短剧创作",
        description: "按策划剧本 → 角色与分镜编辑 → 定妆场景 → 分镜成片拼接四步推进，支持分步精控或一键全自动。",
    },
    {
        kind: "ad-skit",
        navId: "studio-skit",
        path: "/studio/skit",
        title: "搞笑带货小剧场",
        shortTitle: "搞笑带货小剧场",
        description: "输入卖点与搞笑风格，确认并微调反转脚本后一键生成 15 秒强钩子带货短片。",
    },
    {
        kind: "ad-reference",
        navId: "studio-reference",
        path: "/studio/reference",
        title: "参考广告创作",
        shortTitle: "参考广告创作",
        description: "按原片逐镜头替换商品包装，或参考生成新片、局部编辑原视频。",
    },
];

export const MARKETING_RATIOS = ["9:16", "16:9", "1:1", "3:4", "4:3"] as const;
export const DRAMA_RATIOS = ["9:16", "16:9", "1:1"] as const;
export const REFERENCE_RATIOS = [
    { value: "9:16", label: "9:16 竖屏" },
    { value: "16:9", label: "16:9 横屏" },
    { value: "1:1", label: "1:1 方屏" },
    { value: "adaptive", label: "自动适配" },
    { value: "3:4", label: "3:4 竖图" },
    { value: "4:3", label: "4:3 横图" },
    { value: "21:9", label: "21:9 电影" },
] as const;

export const VIDEO_RESOLUTIONS = [
    { value: "480p", label: "480p 流畅" },
    { value: "720p", label: "720p 高清（推荐）" },
    { value: "1080p", label: "1080p 超清" },
] as const;

export const MARKETING_DURATIONS = [4, 5, 6, 8, 10, 12, 15] as const;

export const DRAMA_STYLE_PRESETS = [
    { value: "反转爽剧", label: "反转爽剧" },
    { value: "都市职场", label: "都市职场" },
    { value: "情感共鸣", label: "情感共鸣" },
    { value: "古风悬疑", label: "古风悬疑" },
    { value: "喜剧带货", label: "喜剧带货" },
] as const;

export const SKIT_STYLE_PRESETS = [
    { value: "反差反转搞笑", label: "反差反转" },
    { value: "夸张吐槽种草", label: "夸张吐槽" },
    { value: "生活尴尬痛点", label: "生活痛点" },
    { value: "职场神转折", label: "职场转折" },
] as const;

export function formatStudioTime(value?: string): string {
    if (!value) return "—";
    const parsed = Date.parse(value);
    if (Number.isNaN(parsed)) return "—";
    return new Date(parsed).toLocaleString("zh-CN");
}

export function formatStepName(name: string, shots?: ReplicaShot[] | null): string {
    if (name === "first-frame") return "生成首帧";
    if (name === "product-image") return "生成产品图";
    if (name === "video") return "生成视频";
    if (name === "voice") return "生成配音";
    if (name === "scene") return "生成场景图";
    if (name === "compose") return "拼接成片";
    if (name === "script-draft") return "撰写初稿";
    if (name === "script-review") return "剧本审核";
    if (name === "script-rewrite") return "剧本修订";
    if (name === "reference-new") return "参考生成新片";
    if (name === "reference-edit") return "编辑原视频";
    if (name === "reference-merge") return "合并成片";
    if (name.startsWith("reference-new-")) {
        const index = Number(name.slice("reference-new-".length));
        return Number.isInteger(index) && index > 0 ? `参考生成新片（第 ${index} 段）` : name;
    }
    if (name.startsWith("reference-edit-")) {
        const index = Number(name.slice("reference-edit-".length));
        return Number.isInteger(index) && index > 0 ? `编辑原视频（第 ${index} 段）` : name;
    }
    const prior = /^prior-(replica-(?:image|video)-\d+(?:-k\d+)?)-/.exec(name);
    if (prior) return `${formatStepName(prior[1], shots)}（历史版本）`;
    const shot = /^(replica-prompt|replica-image|replica-video|replica-review|reference-review)-(\d+)(?:-k(\d+))?$/.exec(name);
    if (shot) {
        const label: Record<string, string> = {
            "replica-prompt": "编写制作指令",
            "replica-image": "生成同场景图",
            "replica-video": "生成参考视频",
            "replica-review": "复核同场景图",
            "reference-review": "复核画面",
        };
        const index = Number(shot[2]);
        const plan = shots?.find((item) => item.index === index);
        const title = plan?.sourceIndex ? `原镜头 ${plan.sourceIndex}` : `镜头 ${index}`;
        if (shot[1] === "replica-image" && (shot[3] || plan?.keyframes)) return `${title} · 关键帧 ${Number(shot[3] ?? 1)}`;
        if (shot[1] === "replica-video" && plan?.mode === "edit") return `${title} · 编辑原视频`;
        return `${title} · ${label[shot[1]]}`;
    }
    if (name === "reference-script") return "撰写口播词";
    if (name === "reference-voice") return "生成新配音";
    if (name === "reference-lipsync") return "口型对齐";
    if (name.startsWith("character-")) return `角色定妆（${name.slice("character-".length)}）`;
    if (name.startsWith("shot-")) {
        const index = Number(name.slice("shot-".length));
        return Number.isInteger(index) ? `分镜 ${index + 1}` : name;
    }
    return ONECLICK_STAGE_LABELS[name] || name;
}
