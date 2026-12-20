package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

func (d *QwenEditHitDetector) ReviewReplicaVideo(ctx context.Context, req EditReviewRequest) (EditReviewResult, error) {
	req.LockSubtitles = true
	return d.reviewEdit(ctx, req, true)
}

func (d *QwenEditHitDetector) ReviewReplicaKeyframe(ctx context.Context, owner, sourceID, productID, imageID, prompt string) (EditReviewResult, error) {
	return d.reviewReplicaImage(ctx, owner, sourceID, productID, imageID, prompt, true)
}

const replicaSceneRules = `
` + replicaUseState + `
对每组图逐项核对指定商品正面、侧面和遮挡边缘的明显旧字残留、包装数量、尺寸和运动。整帧对照另有原始分辨率局部核验，禁止凭缩小的全景推断小商标文字和底色，明确的整件漏改必须指出。双盒远景要分别检查左右两盒，叠放时单独检查下盒。人物的头、双手、双脚与原画面边界对照。字幕逐字核对，包括数字的阿拉伯或汉字写法与位置。不允许额外改字、移动字幕、改变机位或重构背景。
沿每件原轮廓检查手指两侧、相邻物之间和底缘露出的旧包装。先确认残片属于目标，排除背景、手指和新设计本身的同色印刷。非目标物只查可见改动，不要求读清其小字。按原片同帧比对部件间隙和接触点，不推测遮挡后的结构。
只记录当前画面对照中可见的差异。口型只描述同一时刻嘴唇开闭、露齿等可见事实。无音频，不得判断声音、配音、台词或音画同步。看不清应指出无法确认的具体部位。使用中文，不输出链接、请求标识、密钥或推测。
`
const replicaInspectionRules = `
只返回一个 JSON 对象，顶层仅含 results 数组，不加标题、代码围栏或注释。每个条目只含 frame、passed、issues 三个必填字段。frame 是图组标签“帧”后面的整数，必须按本批清单逐一返回，每个值恰好一次。即使清单起点大于 1 也保留原编号，不可用图片序号、时间或商品代号代替。相同实物在不同时刻各自判定，辅助全景和参考图无需返回条目。
通过时 passed 为布尔值 true，issues 为 []。有问题或待核实时 passed 为布尔值 false，issues 为非空数组。每个问题独立列出，必须且只能含 severity、position、object、fact、suggestion 五个字符串字段。severity 只可为严重、一般、轻微、待核实。严重表示当前复核范围内的关键错误。无法确认的项目为待核实。
position 是单幅画面内的中文方位，如左上。object 是具体物件，fact 描述可见差异，suggestion 给出可执行修正。每个描述字段均须含汉字，外文品牌应带中文物件名，不能只写英文。每项不超过 70 字，不在描述中写坐标、编号、网址、密钥、斜杠、换行、前后空格或推测声音。时间由系统关联。
`

type replicaFinding struct {
	Severity   string `json:"severity"`
	Position   string `json:"position"`
	Object     string `json:"object"`
	Fact       string `json:"fact"`
	Suggestion string `json:"suggestion"`
}

func inspectReplicaBatch(ctx context.Context, client *http.Client, target string, m ResolvedModel, system string, parts []any, frames []editHitFrame) ([][]string, error) {
	if len(frames) == 0 {
		return nil, inspectionCount
	}
	ids := make([]int, len(frames))
	for i, frame := range frames {
		ids[i] = frame.Index
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rules := fmt.Sprintf("本批 frame 清单为 %s，results 必须恰好有 %d 个条目。", list, len(ids))
	body, err := visionReviewBody(m.Model, system+replicaInspectionRules+rules, parts)
	if err != nil {
		return nil, err
	}
	content, err := postVisionRequest(ctx, client, target, m.Secret, body, true)
	if err != nil {
		return nil, err
	}
	return parseReplicaInspection(content, frames)
}

var errInspectionIncomplete = errors.New("复刻视觉复核未返回完整有效的逐帧证据")

// Report only a fixed reason. Neither decoder errors nor model-provided
// field names or values are safe to expose in the persistent review.
type inspectionFailure uint8

const (
	inspectionBody inspectionFailure = iota + 1
	inspectionCount
	inspectionFrame
	inspectionSeverity
	inspectionDescription
)

func (f inspectionFailure) Unwrap() error { return errInspectionIncomplete }

func (f inspectionFailure) Error() string {
	switch f {
	case inspectionBody:
		return "复核响应体格式无效"
	case inspectionCount:
		return "复核结果数量与图组数量不符"
	case inspectionFrame:
		return "复核图组编号或通过状态无效"
	case inspectionSeverity:
		return "复核问题的严重程度无效"
	case inspectionDescription:
		return "复核问题的描述字段无效"
	default:
		return errInspectionIncomplete.Error()
	}
}

var unsafeInspectionText = regexp.MustCompile(`(?i)(?:https?|www\.|bearer|authorization|api[_ -]?key|cookie|credential|passw[o]rd|secret|token|[a-z0-9_.-]{18,}|[0-9]{9,}|[<>@/\\]|音频|声轨|声音|配音|音画|音轨|对不上音|台词)`)

// Model output is untrusted and will reach durable owner-visible diagnostics.
// Reject unsupported claims and sensitive values without echoing them.
func inspectionTextOK(text string) bool {
	if text != strings.TrimSpace(text) || len([]rune(text)) > 120 || !strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return false
	}
	return !strings.ContainsFunc(text, unicode.IsControl) && !unsafeInspectionText.MatchString(text) && !upstreamURLLike.MatchString(text) && !upstreamSecretLike.MatchString(text) && !upstreamRequestIDLike.MatchString(text)
}

// encoding/json normally merges repeated object keys and matches struct
// fields without regard to case. A verdict must have a single meaning.
func unambiguousInspectionValue(d *json.Decoder, depth int, envelope bool) bool {
	// A multipart reply adds one level for the text field.
	if depth > 6 || (!envelope && depth > 5) {
		return false
	}
	token, err := d.Token()
	if err != nil {
		return false
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return true
	}
	if delim != '{' && delim != '[' {
		return false
	}
	var seen map[string]bool
	if delim == '{' {
		seen = make(map[string]bool)
	}
	for d.More() {
		if delim == '{' {
			k, err := d.Token()
			key, ok := k.(string)
			if err != nil || !ok {
				return false
			}
			if envelope {
				// Provider metadata is opaque. Check only the fields consumed by the decoder.
				switch strings.ToUpper(key) {
				case "CHOICES", "MESSAGE", "CONTENT", "TYPE", "TEXT", "REFUSAL", "ERROR", "FINISH_REASON":
					if strings.IndexFunc(key, func(r rune) bool { return r != '_' && (r < 'a' || r > 'z') }) >= 0 {
						return false
					}
				default:
					var discard json.RawMessage
					if d.Decode(&discard) != nil {
						return false
					}
					continue
				}
			} else if key != "faceVisible" && strings.IndexFunc(key, func(r rune) bool { return r < 'a' || r > 'z' }) >= 0 {
				return false
			}
			if seen[key] {
				return false
			}
			seen[key] = true
		}
		if !unambiguousInspectionValue(d, depth+1, envelope) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

// Only complete, validated batches may contribute findings after failure.
// Keep the raw cause out of the public error text.
type interruptedInspection struct {
	cause    error
	findings []string
}

func (e *interruptedInspection) Error() string { return "复核未完成" }
func (e *interruptedInspection) Unwrap() error { return e.cause }

func parseReplicaInspection(content string, frames []editHitFrame) ([][]string, error) {
	if !unambiguousInspectionValue(json.NewDecoder(strings.NewReader(content)), 0, false) {
		return nil, inspectionBody
	}
	var response struct {
		Results []struct {
			Frame  int              `json:"frame"`
			Passed *bool            `json:"passed"`
			Issues []replicaFinding `json:"issues"`
		} `json:"results"`
	}
	decoder := json.NewDecoder(strings.NewReader(strings.TrimSpace(content)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&response) != nil || decoder.Decode(new(any)) != io.EOF || response.Results == nil {
		return nil, inspectionBody
	}
	if len(frames) == 0 || len(response.Results) != len(frames) {
		return nil, inspectionCount
	}
	issues := make([][]string, len(frames))
	for _, r := range response.Results {
		i := r.Frame - frames[0].Index
		if i < 0 || i >= len(frames) || frames[i].Index != r.Frame || issues[i] != nil || r.Passed == nil || r.Issues == nil || *r.Passed != (len(r.Issues) == 0) {
			return nil, inspectionFrame
		}
		issues[i] = []string{}
		when := "关键帧"
		if frames[i].Time >= 0 {
			when = fmt.Sprintf("镜头内 %.2f 秒", frames[i].Time)
		}
		for _, issue := range r.Issues {
			if !slices.Contains([]string{"严重", "一般", "轻微", "待核实"}, issue.Severity) {
				return nil, inspectionSeverity
			}
			if !inspectionTextOK(issue.Position) || !inspectionTextOK(issue.Object) || !inspectionTextOK(issue.Fact) || !inspectionTextOK(issue.Suggestion) {
				return nil, inspectionDescription
			}
			issues[i] = append(issues[i], fmt.Sprintf("【%s】%s · %s的%s。%s。建议%s。", issue.Severity, when, issue.Position, issue.Object, strings.TrimRight(issue.Fact, "。"), strings.TrimRight(strings.TrimPrefix(issue.Suggestion, "建议"), "。")))
		}
	}
	return issues, nil
}

func replicaInspectionVerdict(issues [][]string) EditReviewResult {
	all := slices.Concat(issues...)
	return EditReviewResult{Passed: len(issues) > 0 && len(all) == 0, Issues: all}
}

func replicaMismatchIssue(m *editCutMismatch) string {
	if m.cause == "字幕位置变化" {
		return fmt.Sprintf("【严重】镜头内 %.2f 秒 · 字幕区域。字幕中心纵向偏移超过画高的 4%%。恢复原片字幕高度与位置。", float64(m.frame)/editFPS)
	}
	return fmt.Sprintf("【严重】镜头内 %.2f 秒 · 全画面。%s。按原片帧号恢复切点与镜头顺序。", float64(m.frame)/editFPS, m.cause)
}
