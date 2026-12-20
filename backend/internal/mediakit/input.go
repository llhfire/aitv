package mediakit

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Input struct {
	Action        string            `json:"action"`
	Resources     []string          `json:"resources"`
	Values        map[string]string `json:"values"`
	TranscriptJob string            `json:"transcriptJob,omitempty"`
	ScriptJob     string            `json:"scriptJob,omitempty"`
	Project       string            `json:"project,omitempty"`
}

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var numeric = regexp.MustCompile("^[1-9][0-9]{0,18}$")
var sensitive = regexp.MustCompile("(?i)://|bearer +|(?:api[_-]?key|token|cookie|authorization)\\s*[:=]")
var ErrInput = errors.New("请检查素材数量和视频工具选项")

func Parse(raw []byte) (Input, Tool, error) {
	var in Input
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if !json.Valid(raw) || d.Decode(&in) != nil {
		return in, Tool{}, ErrInput
	}
	t, ok := Find(in.Action)
	if !ok || len(in.Resources) > t.Max || (t.Max > 0 && len(in.Resources) == 0) || (in.Project != "" && !identifier.MatchString(in.Project)) {
		return in, t, ErrInput
	}
	if in.Project != "" && t.ID != "review" && t.ID != "adapt" {
		return in, t, ErrInput
	}
	if in.TranscriptJob != "" {
		if in.Action != "review" || !identifier.MatchString(in.TranscriptJob) {
			return in, t, ErrInput
		}
		t.Steps = []string{"video-ocr"}
	}
	if t.Max == 0 {
		if !identifier.MatchString(in.ScriptJob) {
			return in, t, errors.New("请选择已完成的剧本还原任务")
		}
	} else if in.ScriptJob != "" {
		return in, t, ErrInput
	}
	for _, id := range in.Resources {
		if !identifier.MatchString(id) {
			return in, t, ErrInput
		}
	}
	if in.Values["genre"] == "Game" && len(in.Resources) != 1 {
		return in, t, errors.New("小游戏仅支持单条录屏")
	}
	var err error
	in.Values, err = FormValues(t, in.Values)
	return in, t, err
}

func FormValues(t Tool, fields map[string]string) (map[string]string, error) {
	in := Input{Action: t.ID, Values: fields}
	if in.Values == nil {
		in.Values = map[string]string{}
	}
	for k := range in.Values {
		if !slices.ContainsFunc(t.Fields, func(f Field) bool { return f.Key == k }) {
			return nil, ErrInput
		}
	}
	for _, f := range t.Fields {
		v := strings.TrimSpace(in.Values[f.Key])
		if v == "" {
			v = f.Default
		}
		in.Values[f.Key] = v
		if v == "" && !f.Required {
			continue
		}
		if v == "" || utf8.RuneCountInString(v) > 5000 || sensitive.MatchString(v) || strings.ContainsRune(v, 0) {
			return nil, errors.New("请检查" + f.Label + "，请勿加入网址或凭证")
		}
		switch f.Kind {
		case "number":
			n, err := strconv.Atoi(v)
			if err != nil || n < f.Min || n > f.Max {
				return nil, errors.New("请检查" + f.Label)
			}
		case "select":
			if !slices.Contains(f.Options, v) {
				return nil, ErrInput
			}
		case "checkbox":
			if v != "true" && v != "false" {
				return nil, ErrInput
			}
		}
	}
	for _, prefix := range []string{"", "highlight_cuts_param."} {
		min, _ := strconv.Atoi(in.Values[prefix+"min_duration"])
		max, _ := strconv.Atoi(in.Values[prefix+"max_duration"])
		if min > max {
			return nil, errors.New("最短时长不能超过最长时长")
		}
		if shift, _ := strconv.Atoi(in.Values["max_shift_tolerance"]); prefix == "" && shift > min {
			return nil, errors.New("切点偏移不能超过最短秒数")
		}
	}
	if t.ID == "add-video-invisible-watermark" {
		v := in.Values["watermark_content"]
		if _, err := strconv.ParseInt(v, 10, 64); err != nil || !numeric.MatchString(v) {
			return nil, errors.New("交付编号须为 1 到 9223372036854775807 之间的整数，首位不能为零")
		}
	}
	if t.ID == "review" {
		for _, key := range []string{"price", "gift"} {
			v := in.Values[key]
			if v == "" {
				continue
			}
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || n < 0 || math.IsNaN(n) || math.IsInf(n, 0) || key == "gift" && math.Trunc(n) != n {
				return nil, errors.New("请填写有效的价格和赠品数量")
			}
		}
	}
	for _, step := range t.Steps {
		if _, err := in.Params(t, step); err != nil {
			return nil, err
		}
	}
	return in.Values, nil
}
func values(row string) ([]float64, error) {
	out := []float64{}
	for _, s := range strings.Split(strings.ReplaceAll(row, "，", ","), ",") {
		n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, ErrInput
		}
		out = append(out, n)
	}
	return out, nil
}
func (in Input) Params(t Tool, step string) (map[string]any, error) {
	p := map[string]any{}
	if !slices.Contains(t.Steps, step) {
		return nil, ErrInput
	}
	if t.ID == "review" {
		if step == "video-ocr" {
			p["mode"] = "Detailed"
		} else {
			p["enable_confidence"] = true
		}
		return p, nil
	}
	if t.ID == "adapt" {
		p["level"] = in.Values["level"]
		p["prompt"] = "只借鉴参考视频的结构，不照抄台词。按照开场、介绍、说明、促销四段写可拍摄脚本，每个镜头单独一行，严格使用「段落名｜口播｜机位｜动作｜花字」五列格式，用全角竖线分隔，不要表头。不得虚构功效、活动或价格。商品资料如下：\n" + in.Values["product"]
		return p, nil
	}
	for _, f := range t.Fields {
		v := in.Values[f.Key]
		if v == "" {
			continue
		}
		var a any = v
		switch f.Kind {
		case "number":
			a, _ = strconv.Atoi(v)
		case "checkbox":
			a = v == "true"
		}
		if key, sub, ok := strings.Cut(f.Key, "."); ok {
			if p[key] == nil {
				p[key] = map[string]any{}
			}
			p[key].(map[string]any)[sub] = a
		} else {
			p[f.Key] = a
		}
	}
	switch t.ID {
	case "analyze-video-highlights":
		p["model"] = p["genre"]
		delete(p, "genre")
		p["mode"] = "StorylineCuts"
		if p["model"] == "Game" {
			p["mode"] = "HighlightExtract"
		}
	case "drama-recap":
		p["drama_recap_config"].(map[string]any)["auto_generate_recap"] = in.Values["recap_text"] == ""
	case "drama-script":
		p["return_pkg"] = false
	case "matte-portrait-video", "matte-greenscreen-video":
		if p["format"] != "MP4" {
			delete(p, "background_color")
		}
	case "extract-frames":
		delete(p, "points")
		if p["snapshot_type"] != "TimeInterval" {
			delete(p, "time_interval")
		}
		if p["snapshot_type"] == "SpecifiedFrames" || p["snapshot_type"] == "SpecifiedTime" {
			seq, err := values(in.Values["points"])
			if err != nil || len(seq) > 1000 {
				return nil, errors.New("请用逗号分隔时间点或帧号")
			}
			if p["snapshot_type"] == "SpecifiedFrames" {
				if len(seq) > 2 || slices.ContainsFunc(seq, func(n float64) bool { return n != 0 && n != -1 }) {
					return nil, errors.New("帧号仅支持首帧 0 和尾帧 -1")
				}
				p["specified_frames"] = seq
			} else {
				if slices.Min(seq) < 0 {
					return nil, ErrInput
				}
				p["specified_time"] = seq
			}
		}
	case "erase-video-subtitle-pro":
		delete(p, "times")
		delete(p, "boxes")
		if in.Values["boxes"] != "" {
			var boxes []map[string]float64
			for _, row := range strings.Split(in.Values["boxes"], "\n") {
				a, err := values(row)
				if err != nil || len(a) != 4 || a[0] < 0 || a[1] < 0 || a[2] > 1 || a[3] > 1 || a[0] >= a[2] || a[1] >= a[3] || len(boxes) >= 20 {
					return nil, errors.New("请提供最多 20 个有效的相对区域")
				}
				boxes = append(boxes, map[string]float64{"top_left_x": a[0], "top_left_y": a[1], "bottom_right_x": a[2], "bottom_right_y": a[3]})
			}
			p["erase_ratio_location"] = boxes
		}
		if in.Values["times"] != "" {
			var spans []map[string]float64
			for _, row := range strings.Split(in.Values["times"], "\n") {
				a, err := values(row)
				if err != nil || len(a) != 2 || a[0] < 0 || a[0] >= a[1] {
					return nil, errors.New("擦除时段须为递增的起止秒数")
				}
				spans = append(spans, map[string]float64{"start_time": a[0], "end_time": a[1]})
			}
			p["time_segment_filter"] = map[string]any{"mode": "selected", "segments": spans}
		}
	}
	return p, nil
}
