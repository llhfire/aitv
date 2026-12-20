package creativepreview

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"infinite-canvas/backend/internal/commerce"
)

func (s *Server) commerceParseGoods(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		ShareText string `json:"shareText"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	shareText := strings.TrimSpace(payload.ShareText)
	if shareText == "" {
		previewError(w, http.StatusBadRequest, "invalid_params", "请粘贴抖音分享链接或商品 ID")
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), commerceFetchTimeout)
	defer cancel()
	cacheKey := commerceGoodsCacheKey(shareText)
	var goods commerce.GoodsInfo
	cached, err := s.commerceStore.GetCachedGoods(ctx, cacheKey)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	if cached != nil {
		goods = normalizeCommerceGoods(*cached)
		goods.ImportedImageResourceIDs = []string{}
	} else {
		fetched, ok := s.fetchCommerceGoods(ctx, w, shareText)
		if !ok {
			return
		}
		goods = fetched
		cacheCopy := normalizeCommerceGoods(goods)
		cacheCopy.ImportedImageResourceIDs = []string{}
		_ = s.commerceStore.PutCachedGoods(ctx, cacheKey, cacheCopy)
	}
	if goods.ProductID != "" && goods.ProductID == project.Goods.ProductID && len(project.Goods.ImportedImageResourceIDs) > 0 {
		goods.ImportedImageResourceIDs = commerceRawStringSlice(project.Goods.ImportedImageResourceIDs)
	} else {
		goods.ImportedImageResourceIDs = s.importCommerceGoodsImages(ctx, owner, commerceGoodsImageURLs(goods))
	}
	project.Goods = normalizeCommerceGoods(goods)
	project.ProductID = project.Goods.ProductID
	project.ShareText = shareText
	if strings.TrimSpace(project.Name) == commerceDefaultProjectTitle && strings.TrimSpace(goods.Title) != "" {
		project.Name = commerceTruncateRunes(strings.TrimSpace(goods.Title), 200)
	}
	saved, err := s.commerceStore.UpdateProject(ctx, owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func (s *Server) commerceFetchFeishu(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		URL string `json:"url"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	rawURL := strings.TrimSpace(payload.URL)
	if rawURL == "" {
		previewError(w, http.StatusBadRequest, "invalid_params", "请输入飞书文档链接")
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), commerceFeishuTimeout)
	defer cancel()
	result, err := commerce.FetchPublicFeishuDoc(ctx, s.commerceHTTP(), rawURL)
	if err != nil {
		switch {
		case errors.Is(err, commerce.ErrFeishuInvalidURL):
			previewError(w, http.StatusBadRequest, "invalid_feishu_url", "请输入公开飞书文档链接（https://*.feishu.cn/...）")
		case errors.Is(err, commerce.ErrFeishuAuthRequired):
			previewError(w, http.StatusUnprocessableEntity, "feishu_auth_required", "该飞书文档需要登录权限，请在飞书开启「互联网获得链接的人可阅读」或直接粘贴正文/导入 Markdown")
		case errors.Is(err, context.DeadlineExceeded):
			previewError(w, http.StatusGatewayTimeout, "feishu_fetch_timeout", "飞书文档抓取超时，请稍后重试")
		case errors.Is(err, context.Canceled):
			previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
		default:
			previewError(w, http.StatusBadGateway, "feishu_fetch_failed", "飞书文档抓取失败，请检查链接是否可公开访问")
		}
		return
	}
	sourceURL := strings.TrimSpace(result.SourceURL)
	if sourceURL == "" {
		sourceURL = rawURL
	}
	project.FeishuURL = sourceURL
	brief := commerce.NormalizeBriefText(result.Content)
	title := strings.TrimSpace(result.Title)
	if brief == "" {
		brief = title
	} else if title != "" && !strings.HasPrefix(brief, title) {
		brief = title + "\n" + brief
	}
	project.BriefText = commerce.NormalizeBriefText(brief)
	saved, err := s.commerceStore.UpdateProject(r.Context(), owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func (s *Server) commerceGeneratePlan(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		ExtraRequirements string `json:"extraRequirements"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	hasProductProfile := strings.TrimSpace(project.Profile.ProductName) != ""
	for _, point := range project.Profile.CoreSellingPoints {
		if strings.TrimSpace(point) != "" {
			hasProductProfile = true
			break
		}
	}
	if !commerceGoodsPresent(project.Goods) && strings.TrimSpace(project.BriefText) == "" && !hasProductProfile {
		previewError(w, http.StatusBadRequest, "goods_required", "请先解析商品，或填写商品 Brief、商品名称或核心卖点")
		return
	}
	ctx := r.Context()
	llm, err := s.commerceTextCompleter(ctx)
	if err != nil {
		previewError(w, http.StatusServiceUnavailable, "model_not_configured", "文本模型尚未配置或未验证，请先在「模型设置」中配置并验证文本模型")
		return
	}
	brief := project.BriefText
	if extra := strings.TrimSpace(payload.ExtraRequirements); extra != "" {
		if strings.TrimSpace(brief) != "" {
			brief += "\n\n补充要求：" + extra
		} else {
			brief = "补充要求：" + extra
		}
	}
	profile, plan, err := commerce.GenerateProjectPlan(ctx, llm, project.Goods, brief, project.Profile)
	if err != nil {
		switch {
		case errors.Is(err, commerce.ErrLLMUnavailable):
			previewError(w, http.StatusServiceUnavailable, "model_not_configured", "文本模型尚未配置或未验证，请先在「模型设置」中配置并验证文本模型")
		case errors.Is(err, context.Canceled):
			previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
		case errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "context deadline exceeded"):
			previewError(w, http.StatusGatewayTimeout, "plan_generation_timeout", "AI 脚本方案生成超时，请稍后重试")
		default:
			previewError(w, http.StatusBadGateway, "plan_generation_failed", commerceAIErrorMessage("AI 脚本方案生成失败", err))
		}
		return
	}
	project.Profile = profile
	project.ScriptPlan = plan
	project.Status = "planned"
	if project.SelectedVersionID != "" {
		stillExists := false
		for _, version := range plan.Versions {
			if version.ID == project.SelectedVersionID {
				stillExists = true
				break
			}
		}
		if !stillExists {
			project.SelectedVersionID = ""
		}
	}
	saved, err := s.commerceStore.UpdateProject(ctx, owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func (s *Server) commerceSelectVersion(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		VersionID string `json:"versionId"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	versionID := strings.TrimSpace(payload.VersionID)
	if versionID == "" {
		previewError(w, http.StatusBadRequest, "invalid_params", "请选择脚本版本")
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	var selected *commerce.ScriptVersion
	for index := range project.ScriptPlan.Versions {
		if project.ScriptPlan.Versions[index].ID == versionID {
			selected = &project.ScriptPlan.Versions[index]
			break
		}
	}
	if selected == nil {
		previewError(w, http.StatusNotFound, "version_not_found", "脚本版本不存在")
		return
	}
	goodsForBuild := project.Goods
	if len(goodsForBuild.Images) == 0 && strings.TrimSpace(goodsForBuild.MainImage) == "" && len(goodsForBuild.ImportedImageResourceIDs) > 0 {
		goodsForBuild.Images = commerceRawStringSlice(goodsForBuild.ImportedImageResourceIDs)
	}
	shots := commerce.BuildStoryboardFromScript(*selected, &goodsForBuild)
	productImageID := ""
	if len(project.Goods.ImportedImageResourceIDs) > 0 {
		productImageID = strings.TrimSpace(project.Goods.ImportedImageResourceIDs[0])
	}
	for index := range shots {
		if shots[index].SlotType == "product_pip" && productImageID != "" {
			shots[index].ProductImageResourceID = productImageID
		}
	}
	project.Storyboard = normalizeCommerceStoryboard(shots)
	project.SelectedVersionID = versionID
	saved, err := s.commerceStore.UpdateProject(r.Context(), owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func (s *Server) commerceSaveStoryboard(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var raw map[string]json.RawMessage
	if !decodeCommerceBody(w, r, &raw) {
		return
	}
	value, present := raw["storyboard"]
	if !present {
		previewError(w, http.StatusBadRequest, "invalid_request", "缺少分镜数据")
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	var shots []commerce.StoryboardShot
	if !commerceJSONNull(value) {
		if err := json.Unmarshal(value, &shots); err != nil {
			previewError(w, http.StatusBadRequest, "invalid_params", "分镜数据格式无效")
			return
		}
	}
	project.Storyboard = normalizeCommerceStoryboard(shots)
	saved, err := s.commerceStore.UpdateProject(r.Context(), owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func commerceFindShotIndex(shots []commerce.StoryboardShot, shotID string) int {
	shotID = strings.TrimSpace(shotID)
	if shotID == "" {
		for index := range shots {
			if shots[index].Section == "hook" {
				return index
			}
		}
		if len(shots) > 0 {
			return 0
		}
		return -1
	}
	for index := range shots {
		if shots[index].ID == shotID {
			return index
		}
	}
	return -1
}

func (s *Server) commerceSuggestHooks(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		ShotID string `json:"shotId"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	if len(project.Storyboard) == 0 {
		previewError(w, http.StatusBadRequest, "storyboard_missing", "请先选择脚本版本生成分镜")
		return
	}
	ctx := r.Context()
	llm, err := s.commerceTextCompleter(ctx)
	if err != nil {
		previewError(w, http.StatusServiceUnavailable, "model_not_configured", "文本模型尚未配置或未验证，请先在「模型设置」中配置并验证文本模型")
		return
	}
	shotID := strings.TrimSpace(payload.ShotID)
	suggestions, err := commerce.GenerateHookSuggestions(ctx, llm, project, shotID)
	if err != nil {
		switch {
		case errors.Is(err, commerce.ErrLLMUnavailable):
			previewError(w, http.StatusServiceUnavailable, "model_not_configured", "文本模型尚未配置或未验证，请先在「模型设置」中配置并验证文本模型")
		case errors.Is(err, commerce.ErrShotNotFound):
			previewError(w, http.StatusNotFound, "shot_not_found", "分镜镜头不存在")
		case errors.Is(err, context.Canceled):
			previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
		case errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "context deadline exceeded"):
			previewError(w, http.StatusGatewayTimeout, "hook_generation_timeout", "AI 钩子建议生成超时，请稍后重试")
		default:
			previewError(w, http.StatusBadGateway, "hook_generation_failed", commerceAIErrorMessage("AI 钩子建议生成失败", err))
		}
		return
	}
	shotIndex := commerceFindShotIndex(project.Storyboard, shotID)
	if shotIndex < 0 {
		previewError(w, http.StatusNotFound, "shot_not_found", "分镜镜头不存在")
		return
	}
	project.Storyboard[shotIndex].AISuggestions = append([]commerce.HookSuggestion{}, suggestions...)
	saved, err := s.commerceStore.UpdateProject(ctx, owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func (s *Server) commerceGenerateSlot(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		ShotID      string `json:"shotId"`
		Style       string `json:"style"`
		Label       string `json:"label"`
		MediaKind   string `json:"mediaKind"`
		Prompt      string `json:"prompt"`
		DurationSec int    `json:"durationSec"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	shotID := strings.TrimSpace(payload.ShotID)
	shotIndex := -1
	for index := range project.Storyboard {
		if project.Storyboard[index].ID == shotID {
			shotIndex = index
			break
		}
	}
	if shotIndex < 0 {
		previewError(w, http.StatusNotFound, "shot_not_found", "分镜镜头不存在")
		return
	}
	mediaKind := strings.ToLower(strings.TrimSpace(payload.MediaKind))
	if mediaKind != "image" && mediaKind != "video" {
		previewError(w, http.StatusBadRequest, "invalid_params", "素材类型仅支持 image 或 video")
		return
	}
	prompt := strings.TrimSpace(payload.Prompt)
	if prompt == "" {
		previewError(w, http.StatusBadRequest, "invalid_params", "请填写生成提示词")
		return
	}
	style := strings.TrimSpace(payload.Style)
	if style == "" {
		style = "custom"
	}
	label := strings.TrimSpace(payload.Label)
	if label == "" {
		label = style
	}
	if s.tasks == nil || s.tasks.db == nil {
		previewError(w, http.StatusServiceUnavailable, "tasks_unavailable", "生成任务服务不可用")
		return
	}
	durationSec := payload.DurationSec
	taskType := "canvas_image"
	operation := "canvas_image"
	input := map[string]any{
		"mode":   "image",
		"prompt": prompt,
		"config": map[string]any{"size": "9:16"},
	}
	if mediaKind == "video" {
		if durationSec <= 0 {
			durationSec = project.Storyboard[shotIndex].DurationSec
		}
		if durationSec <= 0 {
			durationSec = 5
		}
		if durationSec < 4 {
			durationSec = 4
		}
		if durationSec > 15 {
			durationSec = 15
		}
		taskType = "canvas_video"
		operation = "text_to_video"
		input = map[string]any{
			"mode":   "video",
			"prompt": prompt,
			"config": map[string]any{"size": "9:16", "videoSeconds": durationSec, "vquality": "720p"},
		}
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		previewError(w, http.StatusInternalServerError, "task_create_failed", "生成任务创建失败")
		return
	}
	contextJSON, _ := json.Marshal(map[string]any{"commerceProjectId": project.ID, "commerceShotId": project.Storyboard[shotIndex].ID})
	now := time.Now().UTC()
	row := canvasTaskRow{
		ID: newCanvasTaskID(), UserID: owner, ProjectID: project.ID, NodeID: project.Storyboard[shotIndex].ID,
		Type: taskType, Operation: operation, Status: "queued", Stage: "queued", Prompt: prompt,
		InputJSON: string(inputJSON), OutputsJSON: "[]", LogsJSON: "[]",
		OutcomeJSON: string(canvasTaskOutcome("queued")), ClientContextJSON: string(contextJSON),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.tasks.db.WithContext(r.Context()).Create(&row).Error; err != nil {
		previewError(w, http.StatusInternalServerError, "task_create_failed", "生成任务创建失败")
		return
	}
	metrics.canvasTasksCreated.Add(1)
	go s.runCanvasTask(row.ID, owner)
	candidate := commerce.SlotAssetCandidate{
		ID: commerceRandomID("cand-"), TaskID: row.ID, MediaKind: mediaKind, Style: style, Label: label, Status: "queued",
	}
	project.Storyboard[shotIndex].Candidates = append(project.Storyboard[shotIndex].Candidates, candidate)
	saved, err := s.commerceStore.UpdateProject(r.Context(), owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func commerceTaskOutputResourceID(row *canvasTaskRow) string {
	if row == nil {
		return ""
	}
	var outputs []canvasTaskOutput
	if raw := strings.TrimSpace(row.OutputsJSON); raw != "" {
		_ = json.Unmarshal([]byte(raw), &outputs)
	}
	for _, output := range outputs {
		if id := strings.TrimSpace(output.ResourceID); id != "" {
			return id
		}
	}
	for _, output := range outputs {
		materialized := strings.TrimSpace(output.MaterializedAssetID)
		if id, ok := strings.CutPrefix(materialized, canvasTaskAssetPrefix); ok && strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
		if materialized != "" && canvasID.MatchString(materialized) {
			return materialized
		}
	}
	return ""
}

func (s *Server) commerceSyncSlots(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct{}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	if s.tasks == nil || s.tasks.db == nil {
		previewError(w, http.StatusServiceUnavailable, "tasks_unavailable", "生成任务服务不可用")
		return
	}
	ctx := r.Context()
	changed := false
	for shotIndex := range project.Storyboard {
		shot := &project.Storyboard[shotIndex]
		for candidateIndex := range shot.Candidates {
			candidate := &shot.Candidates[candidateIndex]
			if candidate.Status != "queued" && candidate.Status != "running" {
				continue
			}
			if strings.TrimSpace(candidate.TaskID) == "" {
				candidate.Status = "failed"
				candidate.Error = "缺少生成任务"
				changed = true
				continue
			}
			row, err := s.findCanvasTask(ctx, owner, candidate.TaskID)
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					candidate.Status = "failed"
					candidate.Error = "生成任务不存在或已失效"
					changed = true
					continue
				}
				previewError(w, http.StatusInternalServerError, "task_query_failed", "生成任务读取失败")
				return
			}
			switch row.Status {
			case "succeeded":
				resourceID := commerceTaskOutputResourceID(row)
				if resourceID == "" {
					if candidate.Status != "failed" || candidate.Error != "模型任务未返回有效素材" {
						changed = true
					}
					candidate.Status = "failed"
					candidate.Error = "模型任务未返回有效素材"
					continue
				}
				if candidate.Status != "succeeded" || candidate.ResourceID != resourceID {
					changed = true
				}
				candidate.Status = "succeeded"
				candidate.ResourceID = resourceID
				candidate.Error = ""
				if strings.TrimSpace(shot.SelectedAssetID) == "" {
					shot.SelectedAssetID = resourceID
					shot.SlotType = "ai_generated"
					changed = true
				}
			case "failed", "cancelled":
				message := sanitizeCommerceDetail(row.Error)
				if message == "" {
					message = "生成失败"
				}
				if candidate.Status != "failed" || candidate.Error != message {
					changed = true
				}
				candidate.Status = "failed"
				candidate.Error = message
			case "queued", "running":
				if candidate.Status != row.Status {
					candidate.Status = row.Status
					changed = true
				}
			}
		}
		for candidateIndex := range shot.Candidates {
			selected := shot.SelectedAssetID != "" && shot.Candidates[candidateIndex].ResourceID == shot.SelectedAssetID
			if shot.Candidates[candidateIndex].Selected != selected {
				shot.Candidates[candidateIndex].Selected = selected
				changed = true
			}
		}
	}
	if changed {
		saved, err := s.commerceStore.UpdateProject(ctx, owner, project)
		if err != nil {
			writeCommerceStoreError(w, err)
			return
		}
		mediaOK(w, commerceProjectToDTO(saved))
		return
	}
	mediaOK(w, commerceProjectToDTO(project))
}
