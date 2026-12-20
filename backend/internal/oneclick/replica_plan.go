package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strings"

	"infinite-canvas/backend/internal/protocol"
)

// ReplicaShot is both the quote preview and the server-frozen source timeline.
// Index counts only produced shots. Seconds excludes all unbilled source frames
// and is zero when no video request will be made.
type ReplicaShot struct {
	SourceIndex int    `json:"sourceIndex,omitempty"`
	Mode        string `json:"mode,omitempty"`
	Keyframes   int    `json:"keyframes,omitempty"`
	Captions    bool   `json:"captions,omitempty"`
	Note        string `json:"note,omitempty"`
	EditWindow
	Kind    string `json:"kind"`
	Seconds int    `json:"seconds"`
	Index   int    `json:"index,omitempty"`
}

type replicaInput struct {
	Enhanced       bool          `json:"replicaEnhanced,omitempty"`
	Parent         string        `json:"_replicaParent,omitempty"`
	ReferenceMode  string        `json:"referenceMode"`
	ReferenceVideo string        `json:"referenceVideo"`
	ProductRefs    []string      `json:"productRefs"`
	ProductNote    string        `json:"productNote"`
	ExtraNote      string        `json:"extraNote"`
	NewVoice       bool          `json:"newVoice"`
	Shots          []ReplicaShot `json:"_replicaShots"`
}

const replicaDefaultBrief = "将原片主推商品的包装按新商品图中可辨认的印刷和配色换款。逐镜替换每件同款商品的可见包装，包括局部露出的部分。补充说明指定的替换范围与保留要求优先。保留原片数量、形状、使用状态、透视、光影、手部遮挡、人物动作与口型、字幕、原声和镜头节奏。其他商品、背景及未出现目标的画面保持原样。"

// Freeze the default once, before analysis. Trial, confirmation and recovery
// must use the original quote even if the default changes later.
func defaultReplicaIntent(input json.RawMessage, raw map[string]json.RawMessage) error {
	var mode string
	if json.Unmarshal(raw["referenceMode"], &mode) != nil || mode != "replica" {
		return nil
	}
	// A repeated field can hide a specific instruction behind a blank value.
	// Inspect the original keys before trusting the map's last value.
	dec := json.NewDecoder(bytes.NewReader(input))
	if token, err := dec.Token(); err != nil || token != json.Delim('{') {
		return ErrInvalid
	}
	noteKey := "productNote"
	seen := make(map[string]bool, len(raw))
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || dec.Decode(new(json.RawMessage)) != nil {
			return ErrInvalid
		}
		folded := strings.ToLower(key)
		if seen[folded] {
			return ErrInvalid
		}
		seen[folded] = true
		if strings.EqualFold(key, "productNote") {
			noteKey = key
		}
	}
	if value, ok := raw[noteKey]; ok {
		var note *string
		if json.Unmarshal(value, &note) != nil || note == nil {
			return ErrInvalid
		}
		if strings.TrimSpace(*note) != "" {
			return nil
		}
	}
	var err error
	raw[noteKey], err = json.Marshal(replicaDefaultBrief)
	return err
}

func replicaShotsFromInput(input string) []ReplicaShot {
	var in replicaInput
	if json.Unmarshal([]byte(input), &in) != nil || in.ReferenceMode != "replica" {
		return nil
	}
	return in.Shots
}

func resolveReplicaPlan(ctx context.Context, owner string, raw json.RawMessage, assets AssetGuard, planner EditHitPlanner) (videoPlan, error) {
	var p videoPlan
	var in replicaInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || in.NewVoice || !identity.MatchString(in.ReferenceVideo) ||
		len(in.ProductRefs) != 1 || !identity.MatchString(in.ProductRefs[0]) || in.ProductRefs[0] == in.ReferenceVideo {
		return p, &sub2APIVideoValidationError{message: "整片复刻需要一条原片和一张商品图，保留原声与画幅"}
	}
	brief := combineEditPrompt(in.ProductNote, in.ExtraNote)
	if len(brief) == 0 || len(brief) > 10000 {
		return p, &sub2APIVideoValidationError{message: "请填写复刻指令，两栏合计不超过 10000 个 UTF-8 字节，需为镜头约束和模型提炼预留 2000 字节"}
	}
	if validator, ok := assets.(interface {
		ValidateReplicaProduct(context.Context, string, string) error
	}); ok {
		if err := validator.ValidateReplicaProduct(ctx, owner, in.ProductRefs[0]); err != nil {
			return p, err
		}
	}
	duration, err := probeEditDuration(ctx, owner, assets, in.ReferenceVideo, in.ProductRefs, nil)
	if err != nil {
		return p, err
	}
	if duration < minEditDurationSec || duration > maxEditDurationSec || math.IsNaN(duration) {
		return p, &sub2APIVideoValidationError{message: "整片复刻需能读取 4 至 180 秒的原片"}
	}
	p.Mode, p.HitMode, p.EditDuration, p.TotalSeconds = "replica", true, duration, int(math.Ceil(duration-editDurationEpsilon))
	frames := editFrameCount(duration)
	if in.Shots == nil {
		if planner == nil {
			return p, &sub2APIVideoValidationError{message: "整片复刻需要启用原片画面分析"}
		}
		hit, err := planner.PlanHits(ctx, EditHitRequest{
			Owner: owner, SourceVideo: in.ReferenceVideo, ImageRefs: in.ProductRefs,
			Prompt: brief, Duration: duration, DetectSpeech: in.Enhanced,
		})
		if err != nil {
			return p, err
		}
		var windows []EditWindow
		if in.Enhanced && len(hit.Samples) > 0 {
			windows = sampledReplicaWindows(hit, frames)
		} else {
			windows = hitWindows(hit, p.TotalSeconds, frames)
		}
		stills, err := verifiedReplicaStills(ctx, assets, owner, in.ReferenceVideo, windows, hit.ShotFrames, frames)
		if err != nil {
			return p, err
		}
		in.Shots = replicaTimeline(windows, frames, stills)
		if in.Enhanced {
			routeEnhancedShots(in.Shots, hit.SpeechFrames)
		}
	}
	if err := p.useReplicaTimeline(in.Shots, frames); err != nil {
		return videoPlan{}, err
	}
	return p, nil
}

// Very short cuts are always held. Longer shots require a positive
// all-frame freeze check before the quote is frozen.
const (
	replicaStillFrames    = 3
	replicaMaxStillFrames = editFPS * hitEditSegmentMaxSec
)

func replicaVideoSeconds(frames int) int {
	if frames <= replicaStillFrames {
		return 0
	}
	return max(segmentMinSec, (frames+editFPS-1)/editFPS)
}

func replicaTimeline(windows []EditWindow, frames int, stills map[EditWindow]bool) []ReplicaShot {
	var shots []ReplicaShot
	cursor, index := 0, 0
	pass := func(end int) {
		if end > cursor {
			shots = append(shots, ReplicaShot{EditWindow: EditWindow{cursor, end}, Kind: "pass"})
			cursor = end
		}
	}
	for _, w := range windows {
		pass(w.StartFrame)
		// Split only oversized shots. Balance the integer-second requests
		// so the fractional remainder does not create a tiny extra clip.
		seconds := (w.EndFrame - w.StartFrame + editFPS - 1) / editFPS
		parts := (seconds + hitEditSegmentMaxSec - 1) / hitEditSegmentMaxSec
		for ; parts > 0; parts-- {
			part := (seconds + parts - 1) / parts
			end := min(w.EndFrame, cursor+part*editFPS)
			index++
			shot := ReplicaShot{EditWindow: EditWindow{cursor, end}, Kind: "video", Seconds: replicaVideoSeconds(end - cursor), Index: index}
			if shot.Seconds == 0 || stills[shot.EditWindow] {
				shot.Kind, shot.Seconds = "still", 0
			}
			shots = append(shots, shot)
			cursor, seconds = end, seconds-part
		}
	}
	pass(frames)
	return shots
}

func (p *videoPlan) useReplicaTimeline(shots []ReplicaShot, frames int) error {
	cursor := 0
	for _, s := range shots {
		if s.StartFrame != cursor || s.EndFrame <= cursor || s.EndFrame > frames {
			return ErrInvalid
		}
		cursor = s.EndFrame
		if s.Kind == "pass" {
			if s.Index != 0 || s.Seconds != 0 {
				return ErrInvalid
			}
			continue
		}
		length := s.EndFrame - s.StartFrame
		still := s.Kind == "still" && s.Seconds == 0 && length <= replicaMaxStillFrames
		video := s.Kind == "video" && s.Seconds > 0 && s.Seconds <= hitEditSegmentMaxSec && s.Seconds == replicaVideoSeconds(length)
		if s.Index != len(p.EditWindows)+1 || (!still && !video) {
			return ErrInvalid
		}
		if s.Index > maxLongSegments {
			return &sub2APIVideoValidationError{message: "整片复刻最多处理 12 个命中镜头，请拆分原片后分别制作"}
		}
		p.EditSegments = append(p.EditSegments, EditHitSpan{s.StartFrame / editFPS, (s.EndFrame + editFPS - 1) / editFPS})
		p.EditWindows = append(p.EditWindows, []EditWindow{s.EditWindow})
		p.Segments = append(p.Segments, s.Seconds)
		if s.Mode != "" && (!video || !validReplicaSettings(s.Mode, s.Keyframes, s.Note)) {
			return ErrInvalid
		}
		p.Lines = append(p.Lines, s.productionLines()...)
	}
	if cursor != frames {
		return ErrInvalid
	}
	if len(p.Segments) == 0 {
		return &sub2APIVideoValidationError{message: "原片中未识别到需要替换的目标，未生成付费计划"}
	}
	p.ReplicaShots = shots
	p.Lines = append(p.Lines, plannedLine{"reference-merge", "local_compose"})
	return nil
}

func (p videoPlan) replicaStill(i int) bool {
	return p.Segments[i] == 0
}

func validateReplicaVideoQuote(raw json.RawMessage, index int, stage string) error {
	for _, shot := range replicaShotsFromInput(string(raw)) {
		if shot.Index == index+1 && shot.Kind == "video" && shot.videoStage() == stage {
			if shot.Mode == "edit" {
				return validateSub2APIVideoOptions(protocol.Sub2APIVideoOptions{Mode: "edit", ImageCount: 1 + shot.imageCount(), VideoCount: 1, Duration: -1, Resolution: "720p", Ratio: "adaptive", GenerateAudio: sub2APIGenerateAudio()})
			}
			return validateSub2APIVideoOptions(protocol.Sub2APIVideoOptions{
				Mode: "reference", ImageCount: 1 + shot.imageCount(), VideoCount: 1, Duration: shot.Seconds,
				Resolution: "720p", GenerateAudio: sub2APIGenerateAudio(),
			})
		}
	}
	return ErrInvalid
}
