package creativepreview

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"infinite-canvas/backend/internal/commerce"
	"infinite-canvas/backend/internal/mediatools"
)

type commerceRenderVariant struct {
	hookCandidateID string
	label           string
	edl             commerce.CommerceEDL
}

type commerceRenderError struct {
	status  int
	reason  string
	message string
}

func (e *commerceRenderError) Error() string { return e.message }

func commerceRenderDimensions(aspectRatio string) (int, int) {
	normalized := strings.NewReplacer("：", ":", " ", "").Replace(strings.TrimSpace(aspectRatio))
	switch normalized {
	case "16:9":
		return 1920, 1080
	case "1:1":
		return 1080, 1080
	case "4:3":
		return 1440, 1080
	case "3:4":
		return 1080, 1440
	case "9:16", "":
		return 1080, 1920
	default:
		return 1080, 1920
	}
}

func commerceRenderPipPosition(raw string) string {
	normalized := strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToLower(strings.TrimSpace(raw)))
	switch normalized {
	case "bottom_right", "bottomright":
		return "bottom_right"
	case "bottom_left", "bottomleft":
		return "bottom_left"
	case "top_left", "topleft":
		return "top_left"
	case "top_right", "topright":
		return "top_right"
	default:
		return "top_right"
	}
}

func commerceHookCandidateName(candidate commerce.SlotAssetCandidate, index int) string {
	if label := strings.TrimSpace(candidate.Label); label != "" {
		return label
	}
	if style := strings.TrimSpace(candidate.Style); style != "" {
		return style
	}
	return fmt.Sprintf("钩子版本 %d", index+1)
}

func findCommerceHookCandidate(project commerce.CommerceProject, id string) (commerce.SlotAssetCandidate, commerce.StoryboardShot, bool) {
	for _, shot := range project.Storyboard {
		for _, candidate := range shot.Candidates {
			if candidate.ID == id {
				return candidate, shot, true
			}
		}
	}
	return commerce.SlotAssetCandidate{}, commerce.StoryboardShot{}, false
}

func commerceEDLItemOutputDuration(item commerce.EDLItem, fallbackMs int64) int64 {
	if fallbackMs <= 0 {
		fallbackMs = 3000
	}
	if strings.EqualFold(strings.TrimSpace(item.Kind), "image_clip") {
		if item.EndMs > 0 {
			return item.EndMs
		}
		return fallbackMs
	}
	speed := item.Speed
	if math.IsNaN(speed) || math.IsInf(speed, 0) || speed <= 0 {
		speed = 1
	}
	if item.EndMs > item.StartMs && item.StartMs >= 0 {
		duration := int64(math.Round(float64(item.EndMs-item.StartMs) / speed))
		if duration > 0 {
			return duration
		}
	}
	return fallbackMs
}

// applyCommerceHookToEDL swaps the opening hook visual for a generated
// candidate while keeping the rest of the edit decision list intact.
func applyCommerceHookToEDL(baseEDL commerce.CommerceEDL, candidate commerce.SlotAssetCandidate, shot commerce.StoryboardShot) commerce.CommerceEDL {
	edl := commerceCloneEDL(baseEDL)
	isImage := strings.EqualFold(strings.TrimSpace(candidate.MediaKind), "image")
	kind := "ai_clip"
	if isImage {
		kind = "image_clip"
	}
	fallbackDuration := int64(shot.DurationSec) * 1000
	if fallbackDuration <= 0 {
		fallbackDuration = 3000
	}
	hookIndex := -1
	for index := range edl.Items {
		if strings.EqualFold(strings.TrimSpace(edl.Items[index].Section), "hook") {
			hookIndex = index
			break
		}
	}
	if hookIndex >= 0 {
		item := &edl.Items[hookIndex]
		outputDuration := commerceEDLItemOutputDuration(*item, fallbackDuration)
		item.Kind = kind
		item.SourceResourceID = strings.TrimSpace(candidate.ResourceID)
		item.StartMs = 0
		item.EndMs = outputDuration
		item.Speed = 1
		item.Enabled = true
		if strings.TrimSpace(item.PipResourceID) == "" && strings.TrimSpace(shot.ProductImageResourceID) != "" {
			item.PipResourceID = strings.TrimSpace(shot.ProductImageResourceID)
			if strings.TrimSpace(item.PipPosition) == "" {
				item.PipPosition = "top_right"
			}
		}
	} else {
		hookItem := commerce.EDLItem{
			ID:               "item-hook-" + strings.TrimSpace(candidate.ID),
			ShotID:           shot.ID,
			Section:          "hook",
			Kind:             kind,
			SourceResourceID: strings.TrimSpace(candidate.ResourceID),
			StartMs:          0,
			EndMs:            fallbackDuration,
			Speed:            1,
			Enabled:          true,
			SpokenText:       strings.TrimSpace(shot.SpokenText),
			OverlayText:      strings.TrimSpace(shot.OverlayText),
		}
		if pipID := strings.TrimSpace(shot.ProductImageResourceID); pipID != "" {
			hookItem.PipResourceID = pipID
			hookItem.PipPosition = "top_right"
		}
		edl.Items = append([]commerce.EDLItem{hookItem}, edl.Items...)
		for index := range edl.Subtitles {
			edl.Subtitles[index].StartMs += fallbackDuration
			edl.Subtitles[index].EndMs += fallbackDuration
		}
	}
	edl.UpdatedAt = time.Now().UTC()
	return edl
}

func (s *Server) commerceRender(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		HookCandidateIDs []string `json:"hookCandidateIds"`
		VariantLabel     string   `json:"variantLabel"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	variantLabel := commerceTruncateRunes(strings.TrimSpace(payload.VariantLabel), 80)
	hookIDs := make([]string, 0, len(payload.HookCandidateIDs))
	seen := map[string]bool{}
	for _, raw := range payload.HookCandidateIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		hookIDs = append(hookIDs, id)
	}
	if len(hookIDs) > commerceMaxHookItems {
		previewError(w, http.StatusBadRequest, "too_many_variants", "批量换钩子最多同时渲染 5 个版本")
		return
	}
	baseEDL := commerceCloneEDL(project.EDL)
	if len(baseEDL.Items) == 0 {
		previewError(w, http.StatusBadRequest, "edl_empty", "请先生成并确认剪辑脚本（EDL）后再渲染")
		return
	}
	variants := make([]commerceRenderVariant, 0, max(1, len(hookIDs)))
	if len(hookIDs) == 0 {
		label := variantLabel
		if label == "" {
			label = "成片"
		}
		variants = append(variants, commerceRenderVariant{label: label, edl: baseEDL})
	} else {
		for index, hookID := range hookIDs {
			candidate, shot, ok := findCommerceHookCandidate(project, hookID)
			if !ok {
				previewError(w, http.StatusBadRequest, "hook_candidate_not_found", "所选钩子候选不存在或已被删除")
				return
			}
			if candidate.Status != "succeeded" || strings.TrimSpace(candidate.ResourceID) == "" {
				previewError(w, http.StatusBadRequest, "hook_candidate_not_ready", fmt.Sprintf("钩子候选「%s」尚未生成完成", commerceHookCandidateName(candidate, index)))
				return
			}
			hookLabel := commerceHookCandidateName(candidate, index)
			label := hookLabel
			if variantLabel != "" {
				label = variantLabel + "-" + hookLabel
			}
			variants = append(variants, commerceRenderVariant{
				hookCandidateID: candidate.ID,
				label:           commerceTruncateRunes(label, 120),
				edl:             applyCommerceHookToEDL(baseEDL, candidate, shot),
			})
		}
	}
	objects, ok := s.creativeToolObjects(w)
	if !ok {
		return
	}
	workDir, ok := createCreativeToolTempDir(w)
	if !ok {
		return
	}
	defer os.RemoveAll(workDir)
	records := make([]commerce.OutputVideoRecord, 0, len(variants))
	for index, variant := range variants {
		record, renderErr := s.renderCommerceVariant(r.Context(), objects, owner, workDir, index, variant)
		if renderErr != nil {
			previewError(w, renderErr.status, renderErr.reason, renderErr.message)
			return
		}
		records = append(records, *record)
	}
	project.Outputs = append(normalizeCommerceOutputs(project.Outputs), records...)
	saved, err := s.commerceStore.UpdateProject(r.Context(), owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

type commerceCachedMedia struct {
	path string
	kind string
}

type commerceRenderMediaCache struct {
	server  *Server
	objects taskObjectStore
	owner   string
	dir     string
	next    int
	files   map[string]commerceCachedMedia
}

func (c *commerceRenderMediaCache) localPath(ctx context.Context, resourceID string, allowedKinds []string, label string) (string, *commerceRenderError) {
	if cached, ok := c.files[resourceID]; ok {
		for _, kind := range allowedKinds {
			if cached.kind == kind {
				return cached.path, nil
			}
		}
		return "", &commerceRenderError{
			status:  http.StatusBadRequest,
			reason:  "invalid_media",
			message: label + "的素材类型不匹配",
		}
	}
	index := c.next
	c.next++
	base := filepath.Join(c.dir, fmt.Sprintf("media-%03d", index+1))
	downloadedPath := base + ".bin"
	res, err := c.server.downloadCreativeToolMedia(ctx, c.objects, c.owner, resourceID, allowedKinds, creativeToolMaxVideoBytes, downloadedPath)
	if err != nil {
		switch {
		case errors.Is(err, errCreativeToolResourceNotFound):
			return "", &commerceRenderError{
				status:  http.StatusNotFound,
				reason:  "resource_not_found",
				message: label + "引用的素材不存在或无权访问",
			}
		case errors.Is(err, errCreativeToolKindMismatch):
			return "", &commerceRenderError{
				status:  http.StatusBadRequest,
				reason:  "invalid_media",
				message: label + "的素材类型不匹配",
			}
		case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil:
			return "", &commerceRenderError{
				status:  http.StatusRequestTimeout,
				reason:  "request_cancelled",
				message: "请求已取消",
			}
		default:
			return "", &commerceRenderError{
				status:  http.StatusInternalServerError,
				reason:  "resource_read_failed",
				message: label + "的素材读取失败",
			}
		}
	}
	kind := res.Kind
	extension := commerceMediaFileExtension(res.MimeType, kind)
	localPath := base + extension
	if err := os.Rename(downloadedPath, localPath); err != nil {
		return "", &commerceRenderError{
			status:  http.StatusInternalServerError,
			reason:  "render_failed",
			message: "成片素材准备失败",
		}
	}
	c.files[resourceID] = commerceCachedMedia{path: localPath, kind: kind}
	return localPath, nil
}

func (s *Server) renderCommerceVariant(ctx context.Context, objects taskObjectStore, owner, workDir string, variantIndex int, variant commerceRenderVariant) (*commerce.OutputVideoRecord, *commerceRenderError) {
	edl := variant.edl
	width, height := commerceRenderDimensions(edl.AspectRatio)
	fps := edl.TargetFPS
	if fps <= 0 || fps > 120 {
		fps = 30
	}
	variantDir := filepath.Join(workDir, fmt.Sprintf("variant-%d", variantIndex+1))
	if err := os.MkdirAll(variantDir, 0o750); err != nil {
		return nil, &commerceRenderError{status: http.StatusInternalServerError, reason: "render_failed", message: "无法创建成片临时目录"}
	}
	cache := &commerceRenderMediaCache{
		server:  s,
		objects: objects,
		owner:   owner,
		dir:     filepath.Join(variantDir, "media"),
		files:   map[string]commerceCachedMedia{},
	}
	if err := os.MkdirAll(cache.dir, 0o750); err != nil {
		return nil, &commerceRenderError{status: http.StatusInternalServerError, reason: "render_failed", message: "无法创建成片临时目录"}
	}
	clips := make([]mediatools.AutoEditClip, 0, len(edl.Items))
	for _, item := range edl.Items {
		if !item.Enabled {
			continue
		}
		clipNumber := len(clips) + 1
		clipLabel := fmt.Sprintf("第 %d 个成片片段", clipNumber)
		sourceID := strings.TrimSpace(item.SourceResourceID)
		if sourceID == "" {
			return nil, &commerceRenderError{
				status:  http.StatusBadRequest,
				reason:  "render_source_missing",
				message: clipLabel + "缺少素材，请先在剪辑脚本中选择素材",
			}
		}
		kind := strings.ToLower(strings.TrimSpace(item.Kind))
		autoKind, allowedKind := "live_clip", "video"
		switch kind {
		case "image_clip":
			autoKind, allowedKind = "image_clip", "image"
		case "ai_clip":
			autoKind, allowedKind = "ai_clip", "video"
		case "live_clip", "":
			autoKind, allowedKind = "live_clip", "video"
		default:
			return nil, &commerceRenderError{
				status:  http.StatusBadRequest,
				reason:  "invalid_edl",
				message: clipLabel + "的类型无效",
			}
		}
		sourcePath, mediaErr := cache.localPath(ctx, sourceID, []string{allowedKind}, clipLabel)
		if mediaErr != nil {
			return nil, mediaErr
		}
		speed := item.Speed
		if math.IsNaN(speed) || math.IsInf(speed, 0) || speed == 0 {
			speed = 1
		}
		if speed < 0.5 || speed > 2 {
			return nil, &commerceRenderError{
				status:  http.StatusBadRequest,
				reason:  "invalid_edl",
				message: clipLabel + "速度仅支持 0.5–2.0 倍",
			}
		}
		clip := mediatools.AutoEditClip{
			Kind:        autoKind,
			SourcePath:  sourcePath,
			Speed:       speed,
			OverlayText: strings.TrimSpace(item.OverlayText),
		}
		if autoKind == "image_clip" {
			durationMs := item.EndMs
			if durationMs <= 0 {
				durationMs = 3000
			}
			clip.EndMs = durationMs
		} else {
			startMs := item.StartMs
			if startMs < 0 {
				startMs = 0
			}
			if item.EndMs > 0 && item.EndMs <= startMs {
				return nil, &commerceRenderError{
					status:  http.StatusBadRequest,
					reason:  "invalid_edl",
					message: clipLabel + "结束时间必须晚于开始时间",
				}
			}
			clip.StartMs = startMs
			clip.EndMs = item.EndMs
		}
		if pipID := strings.TrimSpace(item.PipResourceID); pipID != "" {
			pipPath, pipErr := cache.localPath(ctx, pipID, []string{"image", "video"}, clipLabel+"的画中画")
			if pipErr != nil {
				return nil, pipErr
			}
			clip.PipPath = pipPath
			clip.PipPosition = commerceRenderPipPosition(item.PipPosition)
		}
		clips = append(clips, clip)
	}
	if len(clips) == 0 {
		return nil, &commerceRenderError{
			status:  http.StatusBadRequest,
			reason:  "edl_empty",
			message: "当前剪辑脚本没有可渲染的成片片段",
		}
	}
	subtitles := make([]mediatools.AutoEditSubtitle, 0, len(edl.Subtitles))
	for _, subtitle := range edl.Subtitles {
		text := strings.TrimSpace(subtitle.Text)
		if text == "" || subtitle.EndMs <= subtitle.StartMs {
			continue
		}
		startMs := subtitle.StartMs
		if startMs < 0 {
			startMs = 0
		}
		subtitles = append(subtitles, mediatools.AutoEditSubtitle{
			StartMs: startMs, EndMs: subtitle.EndMs, Text: text, Highlight: subtitle.Highlight,
		})
	}
	plan := mediatools.AutoEditPlan{
		Width: width, Height: height, FPS: fps,
		Clips: clips, Subtitles: subtitles,
	}
	outPath := filepath.Join(variantDir, "output.mp4")
	result, err := mediatools.RenderAutoEdit(ctx, plan, filepath.Join(variantDir, "work"), outPath)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, &commerceRenderError{status: http.StatusRequestTimeout, reason: "request_cancelled", message: "请求已取消"}
		}
		if errors.Is(err, mediatools.ErrToolUnavailable) {
			return nil, &commerceRenderError{status: http.StatusServiceUnavailable, reason: "tool_unavailable", message: "视频处理工具不可用，请重新安装应用"}
		}
		detail := sanitizeCommerceDetail(creativeToolErrorMessage(err, "成片渲染失败"))
		if detail == "" {
			detail = "成片渲染失败"
		}
		if errors.Is(err, mediatools.ErrInvalidMedia) || errors.Is(err, mediatools.ErrNoVideoTrack) || errors.Is(err, mediatools.ErrNoAudioTrack) {
			return nil, &commerceRenderError{status: http.StatusBadRequest, reason: "invalid_media", message: detail}
		}
		return nil, &commerceRenderError{status: http.StatusInternalServerError, reason: "render_failed", message: detail}
	}
	recordID := commerceRandomID("out-")
	fileName := "commerce-render-" + recordID + ".mp4"
	stored, storeErr := storeCreativeToolFile(ctx, objects, owner, "video", fileName, "video/mp4", result.Width, result.Height, result.DurationMs, result.OutputPath)
	if storeErr != nil || stored == nil || stored.ID == "" {
		if ctx.Err() != nil {
			return nil, &commerceRenderError{status: http.StatusRequestTimeout, reason: "request_cancelled", message: "请求已取消"}
		}
		return nil, &commerceRenderError{status: http.StatusInternalServerError, reason: "resource_save_failed", message: "成片保存失败"}
	}
	return &commerce.OutputVideoRecord{
		ID:              recordID,
		VariantLabel:    variant.label,
		HookCandidateID: variant.hookCandidateID,
		ResourceID:      stored.ID,
		DurationMs:      result.DurationMs,
		Width:           result.Width,
		Height:          result.Height,
		BurnedSubs:      result.BurnedSubs,
		CreatedAt:       time.Now().UTC(),
	}, nil
}
