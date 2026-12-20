import type { AgentLifecycleEvent } from "@/services/api/agent-assistant";

/** 工具名是内部标识，用户只该看到「做了什么」。 */
export function assistantActionLabel(tool: string | undefined): string {
    const name = (tool || "").trim();
    if (name === "asset.organize" || name === "asset_organize") return "整理素材库";
    if (name.startsWith("asset.")) return "读取素材";
    if (name.startsWith("mcp__cua_driver__")) {
        const sub = name.slice("mcp__cua_driver__".length);
        switch (sub) {
            case "list_apps":
                return "查看本机软件";
            case "list_windows":
                return "查找外部软件窗口";
            case "get_window_state":
            case "zoom":
                return "查看外部软件画面";
            case "get_desktop_state":
                return "查看桌面画面";
            case "get_browser_state":
                return "查看浏览器页面";
            case "verify_state":
                return "复核软件窗口状态";
            case "check_permissions":
            case "health_report":
                return "检查本机操控权限";
            case "launch_app":
                return "后台打开外部软件";
            case "run_steps":
            case "run_script":
                return "执行外部软件操作步骤";
            case "click":
            case "double_click":
            case "right_click":
            case "drag":
            case "scroll":
            case "type_text":
            case "set_value":
            case "press_key":
            case "hotkey":
            case "invoke_menu":
            case "set_window_frame":
                return "操作外部软件界面";
            default:
                return "调用本机软件操控";
        }
    }
    if (name.startsWith("mcp__")) return "调用外部工具";
    switch (name) {
        case "media.video_plan":
        case "media_video_plan":
            return "准备视频处理方案";
        case "media.overview":
        case "media_overview":
            return "浏览素材";
        case "media.inspect":
        case "media_inspect":
            return "查看和听取素材";
        case "media.check":
        case "media_check":
            return "检查媒体文件";
        case "canvas.nodes.create":
            return "新建节点";
        case "canvas.node.update":
            return "修改节点";
        case "canvas.timeline.update":
            return "修改时间线";
        case "canvas.edge.create":
            return "连线";
        case "canvas.get":
        case "canvas.search":
            return "读取画布";
        case "canvas.generation.propose":
            return "准备生成";
        case "canvas.generation.submit":
            return "生成素材";
        case "canvas.generation.regenerate":
            return "原地重做素材";
        case "canvas.create":
            return "新建画布";
        case "task.cancel":
            return "取消任务";
        case "task.video_history":
            return "读取视频历史";
        case "file.read":
        case "file_read":
            return "读取文件";
        case "file.export":
        case "file_export":
            return "导出交付文件";
        case "project.bible.get":
        case "project_bible_get":
            return "读取创作设定集";
        case "project.bible.update":
        case "project_bible_update":
            return "更新创作设定集";
        case "project.drama.upsert":
        case "project_drama_upsert":
            return "创建或更新短剧集";
        case "project.unit.shots_upsert":
        case "project_unit_shots_upsert":
            return "写入短剧分镜表";
        case "project.character.lock":
        case "project_character_lock":
            return "锁定短剧角色定妆与音色";
        case "project.delivery.precheck":
        case "project_delivery_precheck":
            return "核对短剧过审预检";
        case "business.list":
        case "business_list":
        case "business.call":
        case "business_call":
            return "调用工作区接口";
        case "canvas.video.split_shots":
        case "canvas_video_split_shots":
            return "自动拆解视频分镜";
        case "media.quota":
        case "media_quota":
            return "查询云端媒体处理额度";
        case "canvas.project.export":
        case "canvas_project_export":
            return "导出工程或时间线素材包";
        case "skill.script.run":
        case "skill_script_run":
            return "运行技能脚本";
        case "workspace.settings.get":
        case "workspace_settings_get":
            return "读取工作区设置";
        case "workspace.settings.update":
        case "workspace_settings_update":
            return "修改工作区设置";
        case "workspace.diagnose":
        case "workspace_diagnose":
            return "诊断工作区环境与报错";
        case "workspace.storage.inspect":
        case "workspace_storage_inspect":
            return "扫描工作区存储";
        case "workspace.storage.cleanup":
        case "workspace_storage_cleanup":
            return "清理工作区存储";
        case "workspace.cloud_sync.status":
        case "workspace_cloud_sync_status":
            return "查看云同步状态";
        case "workspace.cloud_sync.list":
        case "workspace_cloud_sync_list":
            return "查看云同步画布列表";
        case "workspace.cloud_sync.push":
        case "workspace_cloud_sync_push":
            return "上传画布到云端";
        case "workspace.cloud_sync.pull":
        case "workspace_cloud_sync_pull":
            return "从云端拉取画布";
        case "workspace.cloud_sync.revisions":
        case "workspace_cloud_sync_revisions":
            return "查看云端历史版本";
        case "workspace.cloud_sync.restore":
        case "workspace_cloud_sync_restore":
            return "恢复云端历史版本";
        case "workspace.cloud_sync.remove":
        case "workspace_cloud_sync_remove":
            return "将画布移出云端";
        case "workspace.cloud_sync.purge_trash":
        case "workspace_cloud_sync_purge_trash":
            return "清空云端回收站";
        case "workspace.cloud_sync.preferences":
        case "workspace_cloud_sync_preferences":
            return "同步个人偏好与助手指令";
        case "workspace.cloud_sync.set_space":
        case "workspace_cloud_sync_set_space":
            return "切换工作空间与算力余额池";
        case "director.stage.create":
        case "director_stage_create":
            return "创建或重建 3D 导演片场";
        case "director.cast.block":
        case "director_cast_block":
            return "安排片场角色与道具走位";
        case "director.camera.direct":
        case "director_camera_direct":
            return "调整片场机位与运镜";
        case "director.stage.inspect":
        case "director_stage_inspect":
            return "检查 3D 片场构图与俯视图";
        case "director.export.pack":
        case "director_export_pack":
            return "导出片场首帧与成片草稿";
        case "director.prop.generate_3d":
        case "director_prop_generate_3d":
            return "用混元 3D 生成片场道具";
        default:
            return "改动画布";
    }
}

const ASSISTANT_TOOL_ACTIVITY: Record<string, [string, string]> = {
    media_video_plan: ["正在准备视频处理方案。", "已准备视频处理方案"],
    media_overview: ["正在读取素材概要。", "已读取素材概要"],
    media_inspect: ["正在检查选定素材。", "已读取选定素材"],
    media_check: ["正在检查黑屏、音轨和文件信息。", "已检查媒体文件信息"],
    canvas_get: ["正在读取画布。", "已读取画布"],
    model_catalog: ["正在查看可用模型和报价。", "已读取模型目录"],
    asset_list: ["正在查看素材库与主体卡。", "已查看素材库"],
    asset_get: ["正在读取素材详情。", "已读取素材"],
    asset_entity_upsert: ["正在创建或更新主体卡。", "已更新主体卡"],
    project_bible_get: ["正在读取项目创作设定集。", "已读取创作设定集"],
    project_bible_update: ["正在更新项目创作设定集。", "已更新创作设定集"],
    project_canvas_search: ["正在查找同项目画布。", "已查找同项目画布"],
    project_media_search: ["正在查找同项目素材。", "已查找同项目素材"],
    canvas_nodes_create: ["正在创建画布节点。", "已创建画布节点"],
    canvas_nodes_configure: ["正在配置生成参数。", "已配置生成参数"],
    canvas_node_configure: ["正在配置生成参数。", "已配置生成参数"],
    canvas_node_update: ["正在更新画布内容。", "已更新画布内容"],
    canvas_edge_create: ["正在连接参考素材。", "已连接参考素材"],
    canvas_script_prepare: ["正在编写分镜表与分镜草案。", "已准备好分镜表"],
    canvas_script_rows_append: ["正在编排分镜。", "已编排分镜"],
    canvas_script_row_update: ["正在更新分镜。", "已更新分镜"],
    canvas_project_export: ["正在准备工程或时间线素材包。", "已处理导出请求"],
    canvas_timeline_update: ["正在安排剪辑时间线。", "已保存剪辑时间线"],
    canvas_timeline_render: ["正在提交成片合成。", "已提交成片合成"],
    canvas_timeline_deliver: ["正在合成视频并保存可编辑工程。", "已完成交付操作"],
    canvas_generation_propose: ["正在准备生成方案。", "已准备生成方案"],
    skill_script_run: ["正在准备技能脚本。", "已完成技能脚本操作"],
    workspace_storage_inspect: ["正在扫描工作区存储占用。", "已扫描工作区存储占用"],
    workspace_storage_cleanup: ["正在清理工作区存储空间。", "已完成工作区存储清理"],
};

/** 只显示官方活动和已核对的操作回执，不把工具完成等同于创作质量验收。 */
export function assistantLifecycleText(event: Pick<AgentLifecycleEvent, "phase" | "toolName" | "success" | "stage" | "saved" | "total"> | string | null | undefined): string | null {
    const phase = typeof event === "string" ? event : event?.phase;
    switch (phase) {
        case "business": {
            if (!event || typeof event === "string") return null;
            const count = Number.isSafeInteger(event.total) && event.total! > 0 && event.total! <= 1000 &&
                Number.isSafeInteger(event.saved) && event.saved! >= 0 && event.saved! <= event.total!
                ? ` ${event.saved}/${event.total} 个任务的结果已保存。` : "";
            switch (event.stage) {
                case "processing": return `正在生成素材。${count}`;
                case "downloading": return `正在取回生成结果。${count}`;
                case "saving": return `生成已有结果，正在保存文件。${count}`;
                case "saved": return "文件已保存，正在继续处理。";
                case "binding": return "文件已保存，正在更新画布。";
                case "rendering": return "正在合成视频。";
                case "exporting": return "视频已可用，正在导出可编辑工程。";
                case "checking": return "正在检查时间线。";
                case "observation_unavailable": return "原任务已保留，进度暂时无法读取。";
                default: return null;
            }
        }
        case "tool": case "tool_end": {
            const tool = typeof event === "string" ? "" : event?.toolName?.replaceAll(".", "_") || "";
            const activity = ASSISTANT_TOOL_ACTIVITY[tool] || (tool.startsWith("mcp__") ? (() => {
                const label = assistantActionLabel(tool);
                return [`正在${label}。`, `已完成${label}`] as [string, string];
            })() : undefined);
            if (!activity) return null;
            if (phase === "tool") return activity[0];
            return typeof event !== "string" && event?.success === true
                ? `${activity[1]}，正在继续制作。` : "正在核对操作结果，继续处理。";
        }
        case "compaction":
            return "正在整理对话内容，方便继续。";
        case "approval":
            return "等待你确认继续执行。";
        case "retry":
            return "模型暂时没响应，正在再试一次。";
        default:
            return null;
    }
}
