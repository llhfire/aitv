import type { CoreStudioKind, OneClickInputSummary, OneClickKind } from "@/services/api/creative-oneclick";

const DRAMA_OPERATION_LABELS: Record<string, string> = {
    all: "一键全流程",
    assets: "角色与场景素材",
    character: "角色定妆",
    scene: "场景图生成",
    shot: "分镜画面",
    compose: "分镜拼接成片",
};

export function jobStatusTone(status: string): "neutral" | "success" | "warning" | "error" | "loading" {
    if (status === "completed" || status === "ready") return "success";
    if (status === "queued" || status === "running" || status === "submitting" || status === "recovery_requested") return "loading";
    if (status === "needs_attention" || status === "upstream_failed") return "warning";
    if (status === "failed") return "error";
    return "neutral";
}

export function studioPathForKind(kind: OneClickKind): string {
    switch (kind) {
        case "marketing-studio":
            return "/studio/marketing";
        case "drama-studio":
            return "/studio/drama";
        case "ad-skit":
            return "/studio/skit";
        case "ad-reference":
            return "/studio/reference";
        default:
            return "/tasks";
    }
}

export function coreStudioPath(kind: CoreStudioKind): string {
    return studioPathForKind(kind);
}

export function formatJobMode(kind: OneClickKind, mode?: string): string {
    if (!mode) return "";
    if (kind === "ad-reference") {
        if (mode === "replica") return "原片复刻（C 方案）";
        if (mode === "edit") return "编辑原视频";
        if (mode === "reference") return "参考生成新片";
    }
    if (kind === "marketing-studio") {
        if (mode === "existing-first-frame") return "已有首帧";
        if (mode === "auto-first-frame") return "自动生成首帧";
    }
    if (kind === "drama-studio") {
        if (mode === "script") return "脚本策划";
        return DRAMA_OPERATION_LABELS[mode] || mode;
    }
    if (kind === "ad-skit") {
        if (mode === "script") return "脚本策划";
        return "一键成片";
    }
    if (kind === "voice-only") return "语音合成";
    return mode;
}

export function formatJobSpec(job: { durationSec?: number; ratio?: string; resolution?: string }): string {
    const parts: string[] = [];
    if (job.durationSec && job.durationSec > 0) parts.push(`${job.durationSec} 秒`);
    if (job.ratio) parts.push(job.ratio);
    if (job.resolution) parts.push(job.resolution);
    return parts.join(" · ");
}

export function inputSummaryRows(kind: OneClickKind, summary?: OneClickInputSummary | null): Array<{ label: string; value: string }> {
    if (!summary) return [];
    const rows: Array<{ label: string; value: string }> = [];
    const mode = formatJobMode(kind, summary.mode || summary.operation);
    if (mode) rows.push({ label: "创作模式", value: mode });
    if (summary.ratio) rows.push({ label: "画幅", value: summary.ratio });
    if (summary.duration && summary.duration > 0) rows.push({ label: "期望时长", value: `${summary.duration} 秒` });
    if (summary.resolution) rows.push({ label: "清晰度", value: summary.resolution });
    if (summary.productNote) rows.push({ label: "创作要求", value: summary.productNote });
    if (summary.extraNote) rows.push({ label: "补充约束", value: summary.extraNote });
    if (summary.videoPrompt) rows.push({ label: "视频内容 / 口播", value: summary.videoPrompt });
    if (summary.promptOverride) rows.push({ label: "首帧画面要求", value: summary.promptOverride });
    if (summary.planIdea) rows.push({ label: "创意想法", value: summary.planIdea });
    if (summary.productImagePrompt) rows.push({ label: "产品图提示词", value: summary.productImagePrompt });
    if (summary.text) rows.push({ label: "原始文案 / 脚本输入", value: summary.text });
    if (summary.style) rows.push({ label: "风格", value: summary.style });
    if (summary.scriptTitle) rows.push({ label: "剧本标题", value: summary.scriptTitle });
    if (summary.voiceText) rows.push({ label: "新口播词", value: summary.voiceText });
    if (summary.newVoice) rows.push({ label: "新配音", value: "已开启" });
    const assets: string[] = [];
    if (summary.hasEditVideo) assets.push("1 个原视频");
    if (summary.referenceVideoCount) assets.push(`${summary.referenceVideoCount} 个参考视频`);
    if (summary.avatarRefCount) assets.push(`${summary.avatarRefCount} 张人物图`);
    if (summary.productRefCount) assets.push(`${summary.productRefCount} 张产品图`);
    if (summary.editImageCount) assets.push(`${summary.editImageCount} 张参考图`);
    if (summary.audioRefCount) assets.push(`${summary.audioRefCount} 段参考音频`);
    if (assets.length > 0) rows.push({ label: "使用素材", value: assets.join("、") });
    return rows;
}

export function hasCopyableSummary(summary?: OneClickInputSummary | null): boolean {
    if (!summary) return false;
    return Boolean(
        summary.productNote ||
            summary.extraNote ||
            summary.videoPrompt ||
            summary.promptOverride ||
            summary.planIdea ||
            summary.productImagePrompt ||
            summary.text ||
            summary.style ||
            summary.voiceText ||
            summary.scriptTitle,
    );
}
