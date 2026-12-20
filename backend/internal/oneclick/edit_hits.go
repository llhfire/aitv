package oneclick

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"infinite-canvas/backend/internal/mediatools"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/outbound"
)

// EditHitSpan is a half-open original-timeline range [StartSec, EndSec) in
// whole seconds that contains the object to be replaced and therefore must be
// sent to the video edit provider. Ranges outside every span stay untouched.
type EditHitSpan struct {
	StartSec int `json:"startSec"`
	EndSec   int `json:"endSec"`
}

// EditHitRequest carries the owner-scoped source video and edit instruction
// used to locate the parts of the original video that need editing.
type EditHitRequest struct {
	Owner       string
	SourceVideo string
	// ImageRefs follows the edit request reference order (optional avatar first,
	// then product images) so the model can recognize the replacement product.
	ImageRefs    []string
	Prompt       string
	Duration     float64
	DetectSpeech bool
}

type EditHitDetector interface {
	DetectHits(context.Context, EditHitRequest) (EditHitPlan, error)
}

const (
	editHitMaxFrames        = 48
	editHitBatchFrames      = 12
	editHitMaxBatchParallel = 3
	editHitResponseLimit    = 2 << 20
)

// QwenEditHitDetector reads sampled frames from the source video and asks a
// configured vision model (Qwen4) which seconds show the object that the edit
// instruction targets. It never mutates assets or submits paid edit tasks.
type QwenEditHitDetector struct {
	Models ModelResolver
	Store  editSourceReader
	// Client is optional and intended for tests; when empty a strict client is
	// built from the configured endpoint.
	Client *http.Client
}

func NewQwenEditHitDetector(models ModelResolver, store editSourceReader) (*QwenEditHitDetector, error) {
	if models == nil || store == nil {
		return nil, ErrInvalid
	}
	return &QwenEditHitDetector{Models: models, Store: store}, nil
}

func (d *QwenEditHitDetector) DetectHits(ctx context.Context, req EditHitRequest) (EditHitPlan, error) {
	if d == nil || d.Models == nil || d.Store == nil || !identity.MatchString(req.Owner) || !identity.MatchString(req.SourceVideo) ||
		math.IsNaN(req.Duration) || math.IsInf(req.Duration, 0) || req.Duration < minEditDurationSec || req.Duration > maxEditDurationSec ||
		strings.TrimSpace(req.Prompt) == "" || len(req.Prompt) > 12000 || len(req.ImageRefs) > 5 || ctx == nil {
		return EditHitPlan{}, &sub2APIVideoValidationError{message: "原视频画面分析参数无效"}
	}
	for _, id := range req.ImageRefs {
		if !identity.MatchString(id) {
			return EditHitPlan{}, &sub2APIVideoValidationError{message: "参考图素材无效"}
		}
	}
	resolved, err := d.Models.Resolve(ctx, "vision")
	if err != nil || strings.TrimSpace(resolved.Model) == "" || strings.TrimSpace(resolved.Endpoint) == "" || resolved.Secret == "" || resolved.Version <= 0 {
		return EditHitPlan{}, &sub2APIVideoValidationError{message: "画面分析模型尚未配置或未验证"}
	}
	dir, err := os.MkdirTemp("", "beef-edit-hits-*")
	if err != nil {
		return EditHitPlan{}, errors.New("画面分析临时目录不可用")
	}
	defer os.RemoveAll(dir)
	videoPath := filepath.Join(dir, "source.mp4")
	if err := d.downloadSource(ctx, req, videoPath); err != nil {
		return EditHitPlan{}, err
	}
	refs := make([]string, 0, len(req.ImageRefs))
	for index, id := range req.ImageRefs {
		dataURL, err := d.referenceDataURL(ctx, req.Owner, id)
		if err != nil {
			return EditHitPlan{}, &sub2APIVideoValidationError{message: fmt.Sprintf("第 %d 张参考图不可用于画面分析", index+1)}
		}
		refs = append(refs, dataURL)
	}
	frames, err := extractEditHitFrames(ctx, videoPath, dir, req.Duration, req.DetectSpeech)
	if err != nil {
		return EditHitPlan{}, err
	}
	client, target, err := d.modelClient(ctx, resolved.Endpoint)
	if err != nil {
		return EditHitPlan{}, err
	}
	results, err := analyzeHitFrames(ctx, client, target, resolved, req, refs, frames)
	if err != nil {
		return EditHitPlan{}, err
	}
	var plan EditHitPlan
	if req.DetectSpeech && denseReplicaSampling(req.Duration) {
		plan = shortReplicaHits(results, frames, req.Duration)
	} else {
		plan.Spans = hitSpansFromSamples(results, frames, req.Duration)
	}
	if len(plan.Spans) == 0 {
		return plan, nil
	}
	cuts, err := detectSourceCuts(ctx, videoPath, req.Duration, req.DetectSpeech)
	if err != nil {
		return EditHitPlan{}, err
	}
	plan.ShotFrames = cuts
	if req.DetectSpeech {
		for i, result := range results {
			if result.Hit && result.Speaking {
				plan.SpeechFrames = append(plan.SpeechFrames, frames[i].SourceFrame)
			}
		}
	}
	return plan, nil
}

func (d *QwenEditHitDetector) downloadSource(ctx context.Context, req EditHitRequest, path string) error {
	res, body, size, err := d.Store.OpenStream(ctx, req.Owner, req.SourceVideo, maxEditVideoBytes)
	if err != nil || body == nil {
		if body != nil {
			body.Close()
		}
		return &sub2APIVideoValidationError{message: "原视频素材不可读取"}
	}
	defer body.Close()
	if res == nil || res.UserID != req.Owner || res.Kind != "video" || res.Status != model.ResourceStatusReady || size <= 0 || size > maxEditVideoBytes ||
		res.Size != size || (res.MimeType != "video/mp4" && res.MimeType != "video/quicktime") {
		return &sub2APIVideoValidationError{message: "原视频素材不可读取"}
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("画面分析临时文件不可创建")
	}
	n, copyErr := io.Copy(file, io.LimitReader(body, size+1))
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil || n != size {
		return errors.New("原视频读取失败")
	}
	return nil
}

func (d *QwenEditHitDetector) referenceDataURL(ctx context.Context, owner, id string) (string, error) {
	res, body, size, err := d.Store.OpenStream(ctx, owner, id, maxEditImageBytes)
	if err != nil || body == nil {
		if body != nil {
			body.Close()
		}
		return "", errors.New("image unavailable")
	}
	defer body.Close()
	if res == nil || res.UserID != owner || res.Kind != "image" || res.Status != model.ResourceStatusReady || size <= 0 || size > maxEditImageBytes || res.Size != size {
		return "", errors.New("image unavailable")
	}
	mime := strings.ToLower(strings.TrimSpace(res.MimeType))
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		return "", errors.New("image type unsupported")
	}
	data, err := io.ReadAll(io.LimitReader(body, maxEditImageBytes+1))
	if err != nil || len(data) == 0 || int64(len(data)) > maxEditImageBytes {
		return "", errors.New("image unreadable")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

type editHitFrame struct {
	SourceFrame int
	Index       int
	Time        float64
	Data        string
}

func resolveEditHitFFmpeg() (string, error) {
	if ffmpeg, err := mediatools.ResolveFFmpeg(); err == nil {
		return ffmpeg, nil
	}
	if resolved, err := exec.LookPath("ffmpeg"); err == nil {
		return resolved, nil
	}
	return "", errors.New("视频抽帧组件不可用")
}

// Retain even sub-second cuts so the planner can restore the original shots.
func detectEditShotCuts(ctx context.Context, videoPath string, duration float64) ([]int, error) {
	return detectSourceCuts(ctx, videoPath, duration, false)
}

func detectSourceCuts(ctx context.Context, videoPath string, duration float64, enhanced bool) ([]int, error) {
	ffmpeg, err := resolveEditHitFFmpeg()
	if err != nil {
		return nil, errors.New("原视频镜头分析组件不可用")
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	durationMs := int64(math.Round(duration * 1000))
	rawCuts, err := mediatools.DetectVideoSceneCuts(runCtx, ffmpeg, videoPath, durationMs, mediatools.DefaultVideoShotThreshold)
	if err != nil {
		return nil, errors.New("原视频镜头分析失败")
	}
	if enhanced {
		// Close-ups of the same package against the same backdrop can fall below
		// the default scene threshold. Admit only isolated secondary peaks.
		peaks, err := mediatools.DetectVideoSceneCuts(runCtx, ffmpeg, videoPath, durationMs, 0.22)
		if err != nil {
			return nil, errors.New("原视频补充镜头分析失败")
		}
		rawCuts = mergeReplicaCuts(rawCuts, peaks, durationMs)
	}
	frameCount := editFrameCount(duration)
	cuts := make([]int, 0, len(rawCuts))
	for _, cutMs := range rawCuts {
		cut := int(math.Round(float64(cutMs) * editFPS / 1000))
		if cut > 0 && cut < frameCount {
			cuts = append(cuts, cut)
		}
	}
	slices.Sort(cuts)
	return slices.Compact(cuts), nil
}

// Short enhanced replicas sample up to four frames per second; all other
// requests keep their existing cadence. Both paths cap the batch at 48.
func extractEditHitFrames(ctx context.Context, videoPath, dir string, duration float64, speech bool) ([]editHitFrame, error) {
	ffmpeg, err := resolveEditHitFFmpeg()
	if err != nil {
		return nil, err
	}
	step := 1.0
	if duration > float64(editHitMaxFrames) {
		step = math.Ceil(duration / float64(editHitMaxFrames))
	}
	count := int(math.Ceil(duration/step - 1e-9))
	if count < 1 {
		count = 1
	}
	if count > editHitMaxFrames {
		count = editHitMaxFrames
	}
	framesDir := filepath.Join(dir, "frames")
	if err := os.Mkdir(framesDir, 0700); err != nil {
		return nil, errors.New("视频抽帧目录不可用")
	}
	pattern := filepath.Join(framesDir, "frame-%03d.jpg")
	filter := fmt.Sprintf("fps=1/%s:eof_action=pass", strconv.FormatFloat(step, 'f', 3, 64))
	var samples []int
	if speech {
		samples, filter = speechSamples(duration, int(step)*editFPS, count)
		count = len(samples)
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, ffmpeg, "-nostdin", "-hide_banner", "-y", "-loglevel", "error",
		"-i", videoPath, "-an", "-sn", "-dn",
		"-vf", filter+",scale='min(640,iw)':-2",
		"-frames:v", strconv.Itoa(count), "-q:v", "3", pattern)
	mediatools.HideConsole(cmd)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return nil, errors.New("原视频抽帧失败")
	}
	paths, err := filepath.Glob(filepath.Join(framesDir, "frame-*.jpg"))
	if err != nil {
		return nil, errors.New("原视频抽帧失败")
	}
	slices.Sort(paths)
	if len(paths) == 0 || speech && denseReplicaSampling(duration) && len(paths) != count {
		return nil, errors.New("原视频未能完整抽取画面帧")
	}
	if len(paths) > count {
		paths = paths[:count]
	}
	frames := make([]editHitFrame, 0, len(paths))
	for index, path := range paths {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		data, readErr := os.ReadFile(path)
		info, statErr := os.Stat(path)
		if readErr != nil || statErr != nil || len(data) == 0 || info.Size() <= 0 {
			return nil, errors.New("原视频画面帧无法读取")
		}
		file, openErr := os.Open(path)
		if openErr != nil {
			return nil, errors.New("原视频画面帧无法读取")
		}
		_, _, decodeErr := image.DecodeConfig(file)
		_ = file.Close()
		if decodeErr != nil {
			return nil, errors.New("原视频画面帧无效")
		}
		timeSec := float64(index) * step
		if timeSec > duration {
			timeSec = duration
		}
		var sample int
		if speech {
			sample = samples[index]
			if denseReplicaSampling(duration) {
				timeSec = float64(sample) / editFPS
			}
		}
		frames = append(frames, editHitFrame{
			SourceFrame: sample,
			Index:       index + 1,
			Time:        timeSec,
			Data:        "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data),
		})
	}
	return frames, nil
}

func (d *QwenEditHitDetector) modelClient(ctx context.Context, endpoint string) (*http.Client, string, error) {
	base, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, "", errors.New("画面分析模型地址无效")
	}
	target := strings.TrimRight(base.String(), "/") + "/chat/completions"
	if d.Client != nil {
		return d.Client, target, nil
	}
	if allowLoopbackModels() && isLoopbackModelEndpoint(base) {
		return newLoopbackHTTPClient(), target, nil
	}
	if base.Scheme != "https" {
		return nil, "", errors.New("画面分析模型地址无效")
	}
	if _, err := outbound.ValidateStrictPublicHTTPSURLContext(ctx, target); err != nil {
		return nil, "", errors.New("画面分析模型地址无效")
	}
	return outbound.StrictPublicHTTPSClient(120 * time.Second), target, nil
}

type hitFrameResult struct {
	Speaking bool
	Index    int
	Hit      bool
	Reason   string
}

type hitBatchOutcome struct {
	results []hitFrameResult
	err     error
}

func analyzeHitFrames(ctx context.Context, client *http.Client, target string, resolved ResolvedModel, req EditHitRequest, refs []string, frames []editHitFrame) ([]hitFrameResult, error) {
	if len(frames) == 0 {
		return nil, nil
	}
	batches := make([][]editHitFrame, 0, (len(frames)+editHitBatchFrames-1)/editHitBatchFrames)
	for start := 0; start < len(frames); start += editHitBatchFrames {
		end := start + editHitBatchFrames
		if end > len(frames) {
			end = len(frames)
		}
		batches = append(batches, frames[start:end])
	}
	batchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	outcomes := make([]hitBatchOutcome, len(batches))
	sem := make(chan struct{}, editHitMaxBatchParallel)
	var wg sync.WaitGroup
	for index, batch := range batches {
		index, batch := index, batch
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-batchCtx.Done():
				outcomes[index] = hitBatchOutcome{err: batchCtx.Err()}
				return
			}
			defer func() { <-sem }()
			results, err := analyzeHitBatch(batchCtx, client, target, resolved, req, refs, batch)
			if err != nil {
				cancel()
			}
			outcomes[index] = hitBatchOutcome{results: results, err: err}
		}()
	}
	wg.Wait()
	// A sibling failure cancels the shared context, so find the first concrete
	// error before treating cancelled siblings as failures of their own.
	for _, outcome := range outcomes {
		if outcome.err != nil && !errors.Is(outcome.err, context.Canceled) {
			return nil, outcome.err
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	all := make([]hitFrameResult, 0, len(frames))
	for _, outcome := range outcomes {
		if outcome.err != nil {
			return nil, outcome.err
		}
		all = append(all, outcome.results...)
	}
	if len(all) != len(frames) {
		return nil, errors.New("画面分析结果不完整")
	}
	return all, nil
}

func analyzeHitBatch(ctx context.Context, client *http.Client, target string, resolved ResolvedModel, req EditHitRequest, refs []string, batch []editHitFrame) ([]hitFrameResult, error) {
	parts := []any{map[string]any{"type": "text", "text": hitAnalysisInstruction(req, len(refs), batch[0].Index, batch[len(batch)-1].Index)}}
	for index, dataURL := range refs {
		parts = append(parts, map[string]any{"type": "text", "text": fmt.Sprintf("图片%d（用户用于替换的新产品参考图）", index+1)})
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": dataURL}})
	}
	for _, frame := range batch {
		seconds := frame.Time
		if req.DetectSpeech {
			seconds = float64(frame.SourceFrame) / editFPS
		}
		parts = append(parts, map[string]any{"type": "text", "text": fmt.Sprintf("帧 %d，时间 %.2f 秒", frame.Index, seconds)})
		parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": frame.Data}})
	}
	messages := []any{
		map[string]any{"role": "system", "content": "你是严谨的短视频画面审核助手，只返回严格合法的 JSON。"},
		map[string]any{"role": "user", "content": parts},
	}
	payload, err := json.Marshal(map[string]any{"model": resolved.Model, "messages": messages, "temperature": 0, "stream": false})
	if err != nil {
		return nil, ErrDefiniteFailure
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		results, err := postPlanningHitBatch(ctx, client, target, resolved.Secret, payload, batch)
		if err == nil {
			return results, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("画面分析模型响应无效")
	}
	return nil, lastErr
}

func postPlanningHitBatch(ctx context.Context, client *http.Client, target, secret string, payload []byte, batch []editHitFrame) ([]hitFrameResult, error) {
	content, err := postVision(ctx, client, target, secret, payload)
	if err != nil {
		return nil, err
	}
	return parseHitResults(content, batch)
}
func postVision(ctx context.Context, client *http.Client, target, secret string, payload []byte) (string, error) {
	return postVisionRequest(ctx, client, target, secret, payload, false)
}

func postVisionRequest(ctx context.Context, client *http.Client, target, secret string, payload []byte, inspect bool) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return "", errors.New("画面分析请求无效")
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		if inspect {
			if cause := inspectionTransportError(reqCtx, err); cause != nil {
				return "", cause
			}
		}
		return "", errors.New("画面分析模型请求失败")
	}
	defer response.Body.Close()
	if inspect {
		if reqCtx.Err() != nil {
			return "", reqCtx.Err()
		}
		if response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusGatewayTimeout {
			return "", errInspectionServiceTimeout
		}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", errors.New("画面分析模型请求失败")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, editHitResponseLimit+1))
	if inspect {
		if cause := inspectionTransportError(reqCtx, err); cause != nil {
			return "", cause
		}
	}
	if err != nil || int64(len(raw)) > editHitResponseLimit {
		return "", errors.New("画面分析模型响应无效")
	}
	if inspect {
		content, err := inspectionChatContent(raw)
		if err != nil {
			return "", inspectionBody
		}
		return content, reqCtx.Err()
	}
	content, err := extractChatContent(raw)
	if err != nil {
		return "", errors.New("画面分析模型响应无效")
	}
	return content, nil
}

func extractChatContent(raw []byte) (string, error) {
	var parsed struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &parsed) != nil || len(parsed.Choices) == 0 {
		return "", errors.New("invalid response")
	}
	return chatText(parsed.Choices[0].Message.Content, false)
}

func chatText(content json.RawMessage, inspection bool) (string, error) {
	contentRaw := bytes.TrimSpace(content)
	if len(contentRaw) == 0 {
		return "", errors.New("empty content")
	}
	var text string
	if json.Unmarshal(contentRaw, &text) == nil {
		if strings.TrimSpace(text) == "" {
			return "", errors.New("empty content")
		}
		return text, nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(contentRaw, &parts) != nil {
		return "", errors.New("invalid content")
	}
	var builder strings.Builder
	for _, part := range parts {
		if part.Type == "text" || part.Type == "" {
			builder.WriteString(part.Text)
		} else if inspection {
			return "", inspectionBody
		}
	}
	if strings.TrimSpace(builder.String()) == "" {
		return "", errors.New("empty content")
	}
	return builder.String(), nil
}

func hitAnalysisInstruction(req EditHitRequest, refCount, firstFrame, lastFrame int) string {
	var builder strings.Builder
	builder.WriteString("你的任务：观看短视频抽帧，判断每一帧画面中是否出现了「用户编辑需求里需要被替换或修改的目标对象」。\n")
	builder.WriteString("用户编辑需求：\n")
	builder.WriteString(strings.TrimSpace(req.Prompt))
	builder.WriteString("\n\n判定规则：\n")
	builder.WriteString("1. 只按用户编辑需求中明确指定的目标对象判断是否命中；需求没有指定的其他商品、小包装、同类品牌包装或背景物品都不算命中。\n")
	builder.WriteString("2. 需求里的大礼盒、大包装袋、礼盒与普通小包装零食袋不是同一对象：小袋装、独立小包装、散装内袋，即使颜色和品牌与礼盒相同，也不属于大礼盒，不能命中。\n")
	builder.WriteString("3. 目标对象必须是画面的主要展示对象：人物手里拿着/提着/展示它，或镜头正在特写、介绍、开箱它，或它作为主体占据画面显著位置时才命中。\n")
	builder.WriteString("4. 如果画面主体其实是其他商品（例如小包装零食特写、试吃、展示配料表），目标大礼盒只是被裁切、被遮挡或只露出局部地出现在背景里，则判 false，不要因为背景能看到它就算命中。\n")
	if refCount > 0 {
		builder.WriteString("5. 参考图是替换后的新产品外观，仅用于理解产品类别和需求，不要因为画面出现与参考图颜色或形状相似的包装就判为命中；要判断的是原片中需要被替换的旧对象。\n")
	}
	builder.WriteString("6. 画面中同时出现目标对象和其他小包装时，只要目标对象确实是画面主要展示对象就算命中。\n")
	builder.WriteString("7. 拿不准、看不清或目标对象不在画面中时判 false，不要猜测。\n")
	builder.WriteString("8. 只能输出严格合法的 JSON，不要 Markdown 代码块或额外解释。\n")
	fields := ""
	if req.DetectSpeech {
		builder.WriteString(speechInstruction)
		fields = `,"faceVisible":false,"speaking":false`
	}
	builder.WriteString(fmt.Sprintf(`输出格式：{"results":[{"frame":%d,"hit":true,"reason":"不超过30字的简短原因"%s}]}`+"\n", firstFrame, fields))
	builder.WriteString(fmt.Sprintf("本批需要判断的帧序号为 %d 到 %d，共 %d 帧；每一帧必须返回一项且 frame 必须是给定的帧序号，不要遗漏或新增。", firstFrame, lastFrame, lastFrame-firstFrame+1))
	return builder.String()
}

func parseHitResults(content string, batch []editHitFrame) ([]hitFrameResult, error) {
	return decodeHitResults(content, batch, false)
}
func decodeHitResults(content string, batch []editHitFrame, strict bool) ([]hitFrameResult, error) {
	trimmed := strings.TrimSpace(content)
	if strict {
		d := json.NewDecoder(strings.NewReader(trimmed))
		if !strings.HasPrefix(trimmed, "{") || !unambiguousInspectionValue(d, 0, false) {
			return nil, inspectionBody
		}
		if _, err := d.Token(); err != io.EOF {
			return nil, inspectionBody
		}
	}
	if strings.HasPrefix(trimmed, "```") {
		trimmed = strings.TrimPrefix(trimmed, "```json")
		trimmed = strings.TrimPrefix(trimmed, "```JSON")
		trimmed = strings.TrimPrefix(trimmed, "```")
		trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "```")
	}
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start < 0 || end <= start {
		return nil, errors.New("画面分析结果不是 JSON")
	}
	var payload struct {
		Results []struct {
			Frame       int             `json:"frame"`
			Hit         *bool           `json:"hit"`
			Reason      string          `json:"reason"`
			FaceVisible json.RawMessage `json:"faceVisible"`
			Speaking    json.RawMessage `json:"speaking"`
		} `json:"results"`
	}
	decoder := json.NewDecoder(strings.NewReader(trimmed[start : end+1]))
	if strict {
		decoder.DisallowUnknownFields()
	}
	if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || len(payload.Results) == 0 {
		return nil, errors.New("画面分析结果格式无效")
	}
	allowed := make(map[int]bool, len(batch))
	for _, frame := range batch {
		allowed[frame.Index] = true
	}
	byFrame := make(map[int]hitFrameResult, len(batch))
	for _, item := range payload.Results {
		if _, seen := byFrame[item.Frame]; !allowed[item.Frame] || seen || item.Hit == nil {
			return nil, errors.New("画面分析结果帧序号无效")
		}
		if strict {
			for _, flag := range []json.RawMessage{item.FaceVisible, item.Speaking} {
				if len(flag) > 0 && string(flag) != "true" && string(flag) != "false" {
					return nil, inspectionBody
				}
			}
			if *item.Hit && (strings.TrimSpace(item.Reason) == "" || strings.TrimSpace(item.Reason) == "通过") {
				return nil, inspectionBody
			}
		}
		byFrame[item.Frame] = hitFrameResult{
			Index: item.Frame, Hit: *item.Hit, Reason: item.Reason,
			Speaking: string(item.FaceVisible) == "true" && string(item.Speaking) == "true",
		}
	}
	if len(byFrame) != len(batch) {
		return nil, errors.New("画面分析结果不完整")
	}
	results := make([]hitFrameResult, 0, len(batch))
	for _, frame := range batch {
		results = append(results, byFrame[frame.Index])
	}
	return results, nil
}

// hitSpansFromSamples maps frame-level hit classifications onto whole-second
// timeline slots and merges adjacent hit seconds into half-open spans.
func hitSpansFromSamples(results []hitFrameResult, frames []editHitFrame, duration float64) []EditHitSpan {
	total := int(math.Ceil(duration - editDurationEpsilon))
	if total < 1 {
		return nil
	}
	step := 1.0
	if duration > float64(editHitMaxFrames) {
		step = math.Ceil(duration / float64(editHitMaxFrames))
	}
	frameByIndex := make(map[int]editHitFrame, len(frames))
	for _, frame := range frames {
		frameByIndex[frame.Index] = frame
	}
	slots := make([]bool, total)
	for _, result := range results {
		if !result.Hit {
			continue
		}
		frame, ok := frameByIndex[result.Index]
		if !ok {
			continue
		}
		absolute := float64(frame.Index-1) * step
		if frame.Time > 0 && math.Abs(frame.Time-absolute) > 0.001 {
			absolute = frame.Time
		}
		start := int(math.Floor(absolute + 1e-9))
		endFloat := absolute + step
		if endFloat > duration {
			endFloat = duration
		}
		end := int(math.Ceil(endFloat - 1e-9))
		if start < 0 {
			start = 0
		}
		if end > total {
			end = total
		}
		for slot := start; slot < end && slot < total; slot++ {
			slots[slot] = true
		}
	}
	var spans []EditHitSpan
	for index := 0; index < total; {
		if !slots[index] {
			index++
			continue
		}
		start := index
		for index < total && slots[index] {
			index++
		}
		spans = append(spans, EditHitSpan{StartSec: start, EndSec: index})
	}
	return spans
}
