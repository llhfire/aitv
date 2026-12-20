// Package mediakit defines the allowed cloud operations and their product controls.
package mediakit

import "strings"

const Stage = "mediakit"
const Base = "https://mediakit.cn-beijing.volces.com/api/v1"

type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Default  string   `json:"default"`
	Options  []string `json:"options,omitempty"`
	Kind     string   `json:"kind"`
	Min      int      `json:"min,omitempty"`
	Max      int      `json:"max,omitempty"`
	Required bool     `json:"required,omitempty"`
}
type Tool struct {
	ID     string   `json:"id"`
	Group  string   `json:"group"`
	Label  string   `json:"label"`
	Hint   string   `json:"hint"`
	Max    int      `json:"max"`
	Multi  bool     `json:"multi"`
	Fields []Field  `json:"fields"`
	Steps  []string `json:"steps"`
}

func pick(key, label, options string) Field {
	vals := strings.Split(options, "|")
	return Field{Key: key, Label: label, Default: vals[0], Options: vals, Kind: "select"}
}
func num(key, label, value string, min, max int) Field {
	return Field{Key: key, Label: label, Default: value, Kind: "number", Min: min, Max: max}
}
func words(key, label string, required bool) Field {
	return Field{Key: key, Label: label, Kind: "text", Required: required}
}
func toggle(key, label string, on bool) Field {
	d := "false"
	if on {
		d = "true"
	}
	return Field{Key: key, Label: label, Kind: "checkbox", Default: d}
}
func tool(id, group, label, hint string, max int, fields ...Field) Tool {
	return Tool{id, group, label, hint, max, max > 1 || id == "generate-highlights-minigame" || id == "video-understand-router", fields, []string{id}}
}
func Catalog() []Tool {
	const (
		commerce = "带货与参考"
		cuts     = "口播与分镜"
		drama    = "预告与解说"
		effects  = "字幕与人像"
		quality  = "画质与交付"
	)
	video := toggle("enable_generate_video", "同时渲染视频", false)
	container := pick("container_format", "封装", "MP4|FLV|MPEGTS")
	encode := []Field{container, pick("video.codec", "编码", "h264|h265"), pick("video.bitrate_mode", "码率控制", "crf|abr|cbr"), num("video.bitrate_kbps", "视频码率（kbps）", "2000", 10, 50000)}
	matte := []Field{pick("format", "输出格式", "WEBM|MOV|MP4"), pick("background_color", "纯色背景（仅 MP4）", "green|black|white")}
	minSec := num("min_duration", "最短秒数", "3", 1, 10800)
	maxSec := num("max_duration", "最长秒数", "30", 1, 10800)
	cutMin := num("highlight_cuts_param.min_duration", "最短秒数", "30", 1, 600)
	cutMax := num("highlight_cuts_param.max_duration", "最长秒数", "180", 1, 600)
	level := pick("level", "分析档位", "Balanced|Economy|Quality")
	fps := num("fps", "目标帧率（选填）", "", 15, 120)
	resolution := pick("resolution", "清晰度", "1080p|720p|2k|4k")
	return []Tool{
		{ID: "review", Group: commerce, Label: "带货成片核对", Hint: "对照最终成片的口播、价签和确认要求，定位差异。识别结果请人工复查。", Max: 1, Steps: []string{"video-ocr", "asr-subtitles"}, Fields: []Field{
			words("price", "到手价（元，选填）", false), words("gift", "赠品数量（件，选填）", false), words("spoken", "口播必提词（每行一个）", false), words("visible", "画面必显词（每行一个）", false), words("avoid", "禁用词（每行一个）", false)}},
		{ID: "adapt", Group: commerce, Label: "参考片转拍摄方案", Hint: "沿用开场与叙事手法，用自己的商品资料生成四段式拍摄稿。", Max: 1, Multi: true, Steps: []string{"video-understand-router"}, Fields: []Field{words("product", "商品资料和拍摄要求", true), level}},
		tool("video-understand-router", commerce, "视频问答与拆解", "输入想了解的内容，获得视频分析文本。", 1, words("prompt", "分析要求", true), level),
		tool("asr-subtitles", cuts, "口播转字幕", "从语音生成带时间的字幕，可逐句校对和导出。支持视频或音频。", 1, pick("content_type", "声音类型", "speech|singing"), toggle("enable_speaker_info", "区分说话人", true), toggle("enable_confidence", "返回置信度", true)),
		tool("segment-scenes", cuts, "按镜头拆分", "按场景变化定位镜头，按需生成独立片段。", 1, minSec, maxSec, num("segment_threshold", "切分阈值（选填）", "", 0, 99), toggle("return_segment_videos", "另存每个片段", false)),
		tool("semantic-segment", cuts, "按完整语句选片", "按画面、语音和停顿推荐切点。选取片段后可调整顺序。", 1, minSec, maxSec, num("max_shift_tolerance", "切点偏移秒数", "0", 0, 10800)),
		tool("extract-frames", cuts, "封面与关键帧", "按间隔、场景、时间点或帧号提取图片。", 1, pick("snapshot_type", "抽取方式", "SceneChange|TimeInterval|SpecifiedTime|SpecifiedFrames"), num("snapshot_limit", "最多张数", "8", 1, 1000), num("time_interval", "间隔秒数", "1", 1, 10800), words("points", "时间点（秒）或帧号，逗号分隔", false), toggle("enable_sprite", "拼成雪碧图", false)),
		tool("generate-highlights-microdrama", drama, "短剧高光预告", "按集序选择，需清晰中文对白和居中中文字幕。总时长不超过 45 分钟。", 100, video, pick("highlight_cuts_param.cut_mode", "剪辑顺序", "Mixed|Sequential"), cutMin, cutMax, num("highlight_cuts_param.max_number", "最多条数", "1", 1, 100), toggle("enable_return_poster", "生成封面", true)),
		tool("drama-recap-vertical", drama, "快速短剧解说", "多集短剧生成文字或旁白解说，使用同分辨率、有中文对白的剧集。", 30, pick("mode", "解说形式", "text|narrate"), num("max_count", "最多条数", "1", 1, 100), num("min_duration", "最短秒数", "30", 1, 7200), num("max_duration", "最长秒数", "180", 1, 7200)),
		tool("drama-script", drama, "还原剧本", "从带硬字幕的真人剧情片提取人物、场景和对白，完成后可定制解说。", 100, pick("output_language", "剧本语言", "zh-CN|en-US")),
		tool("drama-recap", drama, "定制解说", "在已完成的剧本还原任务中选择剧本。留空解说词时由云端生成。", 0, words("recap_text", "自定义解说词", false), num("batch_count", "生成条数", "1", 1, 100), toggle("erase_subtitle", "擦除原字幕", false),
			pick("speaker_config.voice_type", "配音音色", "Yunxi|Yunjian|Yunfeng|Yunyi|Yunjie|Yunze|Yunye|Xiaoxiao|Xiaochen|Xiaohan|Xiaomo"),
			num("drama_recap_config.pause_time", "句间停顿（毫秒）", "120", 1, 1000),
			toggle("subtitle_config.disable_subtitle", "关闭解说字幕", false),
			pick("subtitle_config.font_type", "字幕字体", "sy_black|pm_zhengdao")),
		tool("analyze-video-storyline", drama, "故事线梳理", "按剧情发展查看对白、摘要与精彩度。", 30, toggle("enable_snapshot", "保存关键帧", false)),
		tool("analyze-video-highlights", drama, "高光候选", "按时间回看短剧或小游戏高光与评分。小游戏仅选一条录屏。", 30, pick("genre", "内容类型", "Miniseries|Game")),
		tool("generate-highlights-movie", drama, "影视拆条", "从有使用授权的单部影视长片中提取剧情片段。", 1, video, cutMin, cutMax),
		tool("generate-highlights-minigame", drama, "游戏录屏混剪", "从单条游戏录屏提取通关和操作亮点。", 1, video, words("minigame_info.name", "游戏名", false), words("minigame_info.play_definition", "玩法", false), words("minigame_info.highlight_definition", "高光定义", false)),
		tool("video-ocr", effects, "提取画面字幕", "详细模式同时识别角标、标题和价签。", 1, pick("mode", "识别范围", "Detailed|Subtitle")),
		tool("erase-video-subtitle-pro", effects, "局部擦字幕", "仅处理有权修改的字幕。留空范围则处理全片，输出最高 1080p。", 1, pick("mode", "识别范围", "Subtitle|Text"), words("boxes", "相对区域（左,上,右,下，0 到 1，每行一组）", false), words("times", "指定时段（起始秒,结束秒，每行一组）", false)),
		tool("erase-video-subtitle", effects, "自动擦字幕", "清除整片的硬字幕，最高输出 1080p。不用于去水印。", 1),
		tool("face-blur-video", effects, "人脸打码", "处理所有检测到的人脸，导出前请检查漏检。", 1, pick("mask_mode", "方式", "mosaic|blur"), pick("mask_strength", "强度", "medium|high|low")),
		tool("matte-portrait-video", effects, "提取人物前景", "WebM 和 MOV 支持透明背景，MP4 为纯色。", 1, matte...),
		tool("matte-greenscreen-video", effects, "绿幕抠像", "从纯色背景提取主体，MP4 为纯色。", 1, matte...),
		tool("assess-video-quality", quality, "画质检测", "获取 0 到 100 的画质评分，按需增强。", 1),
		tool("enhance-video-fast", quality, "快速增强", "轻量超分，优先考虑处理速度。", 1, resolution, fps),
		tool("enhance-video", quality, "高清修复", "选择标准或专业档修复画面。", 1, pick("tool_version", "增强档位", "standard|professional"), pick("resolution", "清晰度", "1080p|720p|2k|4k|6k|8k"), pick("enhance_style", "风格", "natural|hd"), fps),
		tool("enhance-video-generative", quality, "生成式修复", "限 SDR 视频。生成细节可能改变商品外观，请对照原片。", 1, resolution, fps),
		tool("martencode-video", quality, "智能压缩", "按画面复杂度优化编码和文件大小。", 1, encode...),
		tool("transcode-video", quality, "精确转码", "按交付要求指定封装、编码和码率。", 1, encode...),
		tool("remux-video", quality, "转换封装", "只更换容器，保留原编码。", 1, container),
		tool("probe-video-metadata", quality, "查看媒体参数", "读取容器和音视频流的详细信息。", 1),
		tool("add-video-invisible-watermark", quality, "添加交付暗水印", "用不含个人信息的数字编号追踪交付版本。", 1, words("watermark_content", "交付编号（正整数）", true), pick("watermark_level", "强度", "normal|low|high")),
		tool("extract-video-invisible-watermark", quality, "查验交付暗水印", "读取全部隐藏编号，仅作排查线索。", 1),
	}
}
func Find(id string) (Tool, bool) {
	for _, v := range Catalog() {
		if v.ID == id {
			return v, true
		}
	}
	return Tool{}, false
}
func (t Tool) IsWorkflow() bool { return t.ID != t.Steps[0] }
func PriceKey(id string) string { return "mediakit." + id }
