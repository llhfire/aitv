import { Callout } from "@/components/ui/product/callout";
import type { CommerceCapabilities } from "@/services/api/creative-commerce";

const CONFIG_LINK_CLASS = "mx-1 font-medium text-primary underline underline-offset-2";

export function CommerceCapabilityNotices({ capabilities }: { capabilities: CommerceCapabilities | null }) {
    if (!capabilities) return null;
    const goodsMissing = !capabilities.tikhubConfigured && !capabilities.justoneConfigured;
    const asrMissing = capabilities.asrConfigured === false;
    const mediaModelsMissing =
        capabilities.visionConfigured === false ||
        capabilities.imageModelConfigured === false ||
        capabilities.videoModelConfigured === false;

    if (!goodsMissing && !asrMissing && !mediaModelsMissing && capabilities.ffmpeg !== false) return null;

    return (
        <div className="mt-3 space-y-2">
            {goodsMissing ? (
                <Callout tone="warning" title="抖音商品解析服务尚未配置">
                    阶段 1 的「一键解析商品信息」暂不可用，仍可手动填写 Brief 档案并继续后续流程。请前往
                    <a href="/admin/models" className={CONFIG_LINK_CLASS}>
                        模型配置（/admin/models）
                    </a>
                    配置 TikHub 或 JustOneAPI。
                </Callout>
            ) : null}
            {asrMissing ? (
                <Callout tone="warning" title="语音转写模型尚未配置">
                    阶段 4 的「AI 去气口对齐编排」依赖语音转写能力识别口播内容。请前往
                    <a href="/admin/models" className={CONFIG_LINK_CLASS}>
                        模型配置（/admin/models）
                    </a>
                    配置并验证「语音转写」模型。
                </Callout>
            ) : null}
            {mediaModelsMissing ? (
                <Callout tone="info" title="部分 AI 生成模型尚未配置">
                    脚本规划或 AI 钩子素材生成可能受限，请前往
                    <a href="/admin/models" className={CONFIG_LINK_CLASS}>
                        模型配置（/admin/models）
                    </a>
                    检查视觉理解、图片生成与视频生成模型。
                </Callout>
            ) : null}
            {capabilities.ffmpeg === false ? (
                <Callout tone="warning" title="本地 ffmpeg 不可用">
                    阶段 4 的视频分析与成片渲染可能失败，请确认运行环境已安装可用的 ffmpeg。
                </Callout>
            ) : null}
        </div>
    );
}

export default CommerceCapabilityNotices;
