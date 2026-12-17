import type { CreativeScriptBreakdownResult } from "@/services/api/creative-tools";

/** 将 AI 剧本拆解结果整理为可一键复制的结构化文本。 */
export function formatScriptBreakdownText(result: CreativeScriptBreakdownResult): string {
    const lines: string[] = [`《${result.title || "未命名剧本"}》`];
    if (result.summary) lines.push("", `简介：${result.summary}`);
    if (result.hook) lines.push("", `开场钩子：${result.hook}`);
    if (result.characters.length > 0) {
        lines.push("", "角色：");
        for (const character of result.characters) {
            lines.push(`- ${character.name || "未命名角色"}${character.description ? `：${character.description}` : ""}`);
        }
    }
    if (result.scenes.length > 0) {
        lines.push("", "分镜：");
        result.scenes.forEach((scene, index) => {
            const range = scene.timeRange ? `（${scene.timeRange}）` : "";
            lines.push(`${index + 1}. ${scene.visual}${range}`);
            if (scene.dialogue) lines.push(`   台词：${scene.dialogue}`);
            if (scene.camera) lines.push(`   运镜：${scene.camera}`);
        });
    }
    if (result.transcript) lines.push("", "原文：", result.transcript);
    return lines.join("\n");
}

/** 展示当前生效的语音转写模型名称；未配置模型时返回空字符串。 */
export function formatCreativeASRModelLabel(model?: string): string {
    const name = model?.trim();
    return name ? `当前语音转写模型：${name}` : "";
}
