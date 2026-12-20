package creativepreview

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"infinite-canvas/backend/internal/commerce"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/outbound"
)

const (
	commercePrefix              = "/api/commerce/"
	commerceDefaultProjectTitle = "未命名带货项目"
	commerceMaxBodyBytes        = int64(8 << 20)
	commerceMaxGoodsImageBytes  = int64(10 << 20)
	commerceMaxGoodsImages      = 5
	commerceMaxGoodsImageURLs   = 12
	commerceFetchTimeout        = 120 * time.Second
	commerceFeishuTimeout       = 90 * time.Second
)

// serveCommerce handles every tenant-isolated commerce workbench endpoint.
// Routes bind the browser-tab identity gate, reject cross-origin writes, and
// scope every project operation to the authenticated account.
func (s *Server) serveCommerce(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path != "/api/commerce" && !strings.HasPrefix(path, commercePrefix) {
		return false
	}
	if strings.HasPrefix(path, commercePrefix+"share/") {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.commercePublicShare(w, r)
		return true
	}
	account, ok := s.authorizePreviewAccount(w, r)
	if !ok {
		return true
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if s.origin == "" || r.Header.Get("Origin") != s.origin {
			previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
			return true
		}
	}
	if s.commerceStore == nil {
		previewError(w, http.StatusServiceUnavailable, "commerce_unavailable", "带货工作台服务不可用")
		return true
	}
	rest := strings.TrimPrefix(path, commercePrefix)
	if path == "/api/commerce" || rest == "" {
		previewError(w, http.StatusNotFound, "not_found", "接口不存在")
		return true
	}
	if rest == "capabilities" {
		if r.Method != http.MethodGet {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.commerceCapabilities(w, r)
		return true
	}
	if rest == "projects" {
		switch r.Method {
		case http.MethodGet:
			s.commerceListProjects(w, r, account.ID)
		case http.MethodPost:
			s.commerceCreateProject(w, r, account.ID)
		default:
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		}
		return true
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || parts[0] != "projects" || parts[1] == "" || len(parts) > 3 || !canvasID.MatchString(parts[1]) {
		previewError(w, http.StatusNotFound, "not_found", "接口不存在")
		return true
	}
	projectID := parts[1]
	if len(parts) == 2 {
		switch r.Method {
		case http.MethodGet:
			project, found := s.loadCommerceProject(w, r, account.ID, projectID)
			if !found {
				return true
			}
			mediaOK(w, commerceProjectToDTO(project))
		case http.MethodPut:
			s.commerceUpdateProject(w, r, account.ID, projectID)
		case http.MethodDelete:
			s.commerceDeleteProject(w, r, account.ID, projectID)
		default:
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		}
		return true
	}
	action := parts[2]
	allowedMethod := http.MethodPost
	if action == "storyboard" || action == "edl" {
		allowedMethod = http.MethodPut
	}
	switch action {
	case "parse-goods", "fetch-feishu", "generate-plan", "select-version", "storyboard",
		"suggest-hooks", "generate-slot", "sync-slots", "analyze-raw", "edl", "render", "share":
	default:
		previewError(w, http.StatusNotFound, "not_found", "接口不存在")
		return true
	}
	if action == "share" {
		if r.Method != http.MethodPost && r.Method != http.MethodDelete {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		s.commerceShareProject(w, r, account.ID, projectID)
		return true
	}
	if r.Method != allowedMethod {
		previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		return true
	}
	switch action {
	case "parse-goods":
		s.commerceParseGoods(w, r, account.ID, projectID)
	case "fetch-feishu":
		s.commerceFetchFeishu(w, r, account.ID, projectID)
	case "generate-plan":
		s.commerceGeneratePlan(w, r, account.ID, projectID)
	case "select-version":
		s.commerceSelectVersion(w, r, account.ID, projectID)
	case "storyboard":
		s.commerceSaveStoryboard(w, r, account.ID, projectID)
	case "suggest-hooks":
		s.commerceSuggestHooks(w, r, account.ID, projectID)
	case "generate-slot":
		s.commerceGenerateSlot(w, r, account.ID, projectID)
	case "sync-slots":
		s.commerceSyncSlots(w, r, account.ID, projectID)
	case "analyze-raw":
		s.commerceAnalyzeRaw(w, r, account.ID, projectID)
	case "edl":
		s.commerceSaveEDL(w, r, account.ID, projectID)
	case "render":
		s.commerceRender(w, r, account.ID, projectID)
	}
	return true
}

func decodeCommerceBody(w http.ResponseWriter, r *http.Request, out any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, commerceMaxBodyBytes)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return true
	}
	if err := json.Unmarshal(raw, out); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return false
	}
	return true
}

func commerceJSONNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func unmarshalCommerceField(w http.ResponseWriter, raw json.RawMessage, out any) bool {
	if err := json.Unmarshal(raw, out); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_params", "请求参数格式无效")
		return false
	}
	return true
}

func writeCommerceStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, commerce.ErrNotFound):
		previewError(w, http.StatusNotFound, "not_found", "带货项目不存在")
	case errors.Is(err, commerce.ErrInvalid):
		previewError(w, http.StatusBadRequest, "invalid_params", "请求参数无效")
	default:
		previewError(w, http.StatusInternalServerError, "commerce_store_failed", "数据保存失败")
	}
}

func (s *Server) loadCommerceProject(w http.ResponseWriter, r *http.Request, owner, id string) (commerce.CommerceProject, bool) {
	if !canvasID.MatchString(id) {
		previewError(w, http.StatusNotFound, "not_found", "带货项目不存在")
		return commerce.CommerceProject{}, false
	}
	project, err := s.commerceStore.GetProject(r.Context(), owner, id)
	if err != nil {
		if errors.Is(err, commerce.ErrNotFound) {
			previewError(w, http.StatusNotFound, "not_found", "带货项目不存在")
		} else if errors.Is(err, commerce.ErrInvalid) {
			previewError(w, http.StatusNotFound, "not_found", "带货项目不存在")
		} else {
			previewError(w, http.StatusInternalServerError, "commerce_store_failed", "数据读取失败")
		}
		return commerce.CommerceProject{}, false
	}
	return project, true
}

func commerceRandomID(prefix string) string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(buf)
}

func commerceTruncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

func sanitizeCommerceDetail(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	cleaned := strings.TrimSpace(sanitizeCanvasUpstreamReason("", raw))
	if runes := []rune(cleaned); len(runes) > 240 {
		cleaned = string(runes[:240])
	}
	return cleaned
}

func commerceAIErrorMessage(fallback string, err error) string {
	if err == nil {
		return fallback
	}
	message := strings.TrimSpace(err.Error())
	for _, sentinel := range []error{commerce.ErrPlanGeneration, commerce.ErrHookGeneration} {
		prefix := sentinel.Error()
		if strings.HasPrefix(message, prefix) {
			message = strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(message, prefix), ":： "))
			break
		}
	}
	if message = sanitizeCommerceDetail(message); message == "" {
		return fallback
	}
	return fallback + "：" + message
}

func (s *Server) commerceHTTP() *http.Client {
	if s != nil && s.commerceHTTPClient != nil {
		return s.commerceHTTPClient
	}
	return outbound.StrictPublicHTTPSClient(0)
}

// commerceCanvasCompleter adapts the hosted OpenAI-compatible chat endpoint to
// the commerce planner's TextCompleter interface.
type commerceCanvasCompleter struct {
	server   *Server
	resolved creativestudio.RuntimeModel
}

func (c *commerceCanvasCompleter) Complete(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	if c == nil || c.server == nil {
		return "", errors.New("文本模型尚未配置")
	}
	messages := make([]any, 0, 2)
	if strings.TrimSpace(systemPrompt) != "" {
		messages = append(messages, map[string]any{"role": "system", "content": systemPrompt})
	}
	messages = append(messages, map[string]any{"role": "user", "content": userPrompt})
	payload, err := json.Marshal(map[string]any{"model": c.resolved.Model, "messages": messages, "stream": false})
	if err != nil {
		return "", errors.New("模型请求组装失败")
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	target := strings.TrimRight(c.resolved.Endpoint, "/") + "/chat/completions"
	if err := c.server.canvasRequestJSON(ctx, http.MethodPost, target, c.resolved.Secret, "application/json", bytes.NewReader(payload), creativeToolMaxModelResponse, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", errors.New("模型返回内容为空")
	}
	return out.Choices[0].Message.Content, nil
}

func (s *Server) commerceTextCompleter(ctx context.Context) (*commerceCanvasCompleter, error) {
	resolved, err := s.resolveCanvasStage(ctx, "general_text")
	if err != nil {
		resolved, err = s.resolveCanvasStage(ctx, "drama_draft")
	}
	if err != nil {
		return nil, err
	}
	return &commerceCanvasCompleter{server: s, resolved: resolved}, nil
}

func (s *Server) commerceCapabilities(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tikhub, justone := false, false
	if s.store != nil {
		if cfg, err := s.store.ResolveExternalConfig(ctx, s.modelKeyDir, "tikhub"); err == nil && strings.TrimSpace(cfg.Token) != "" {
			tikhub = true
		}
		if cfg, err := s.store.ResolveExternalConfig(ctx, s.modelKeyDir, "justone"); err == nil && strings.TrimSpace(cfg.Token) != "" {
			justone = true
		}
	}
	asrConfigured, asrModel := false, ""
	if cfg, _, ok := s.resolveCreativeASRConfig(ctx, ""); ok {
		asrConfigured = true
		asrModel = strings.TrimSpace(cfg.Model)
	}
	ffmpeg := false
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		if _, err := exec.LookPath("ffprobe"); err == nil {
			ffmpeg = true
		}
	}
	_, visionErr := s.resolveCanvasStage(ctx, "vision")
	vision := visionErr == nil
	video := false
	if _, err := s.resolveCanvasStage(ctx, "video_generate"); err == nil {
		video = true
	}
	image := false
	if _, err := s.resolveCanvasStage(ctx, "image_generate"); err == nil {
		image = true
	} else if _, err := s.resolveCanvasStage(ctx, "image_edit"); err == nil {
		image = true
	}
	mediaOK(w, commerceCapabilitiesDTO{
		TikHubConfigured:     tikhub,
		JustOneConfigured:    justone,
		ASRConfigured:        asrConfigured,
		ASRModel:             asrModel,
		FFmpeg:               ffmpeg,
		VisionConfigured:     vision,
		VideoModelConfigured: video,
		ImageModelConfigured: image,
	})
}

func (s *Server) commerceListProjects(w http.ResponseWriter, r *http.Request, owner string) {
	projects, err := s.commerceStore.ListProjects(r.Context(), owner)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	summaries := make([]commerceProjectSummaryDTO, 0, len(projects))
	for _, project := range projects {
		summaries = append(summaries, commerceProjectSummaryToDTO(project))
	}
	mediaOK(w, map[string]any{"projects": summaries})
}

func (s *Server) commerceCreateProject(w http.ResponseWriter, r *http.Request, owner string) {
	var payload struct {
		Title string `json:"title"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	title := strings.TrimSpace(payload.Title)
	if title == "" {
		title = commerceDefaultProjectTitle
	}
	if len([]rune(title)) > 200 {
		previewError(w, http.StatusBadRequest, "invalid_params", "项目标题不能超过 200 字")
		return
	}
	project, err := s.commerceStore.CreateProject(r.Context(), owner, commerce.CommerceProject{Name: title, Status: "draft"})
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(project))
}

func (s *Server) commerceUpdateProject(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	var raw map[string]json.RawMessage
	if !decodeCommerceBody(w, r, &raw) {
		return
	}
	keys := []string{"title", "status", "shareText", "goods", "productId", "feishuUrl", "briefText", "profile", "scriptPlan", "selectedVersionId", "storyboard", "rawVideoIds", "edl"}
	for _, key := range keys {
		value, present := raw[key]
		if !present {
			continue
		}
		switch key {
		case "title":
			var title string
			if !unmarshalCommerceField(w, value, &title) {
				return
			}
			title = strings.TrimSpace(title)
			if title == "" || len([]rune(title)) > 200 {
				previewError(w, http.StatusBadRequest, "invalid_params", "项目标题不能为空且不超过 200 字")
				return
			}
			project.Name = title
		case "status":
			var status string
			if !unmarshalCommerceField(w, value, &status) {
				return
			}
			project.Status = strings.TrimSpace(status)
		case "shareText":
			var shareText string
			if !unmarshalCommerceField(w, value, &shareText) {
				return
			}
			project.ShareText = strings.TrimSpace(shareText)
		case "goods":
			if commerceJSONNull(value) {
				project.Goods = commerce.GoodsInfo{}
				continue
			}
			var dto commerceGoodsDTO
			if !unmarshalCommerceField(w, value, &dto) {
				return
			}
			project.Goods = normalizeCommerceGoods(commerceGoodsFromDTO(dto))
			if project.Goods.ProductID != "" {
				project.ProductID = project.Goods.ProductID
			}
		case "productId":
			var productID string
			if !unmarshalCommerceField(w, value, &productID) {
				return
			}
			project.ProductID = strings.TrimSpace(productID)
		case "feishuUrl":
			var feishuURL string
			if !unmarshalCommerceField(w, value, &feishuURL) {
				return
			}
			project.FeishuURL = strings.TrimSpace(feishuURL)
		case "briefText":
			var briefText string
			if !unmarshalCommerceField(w, value, &briefText) {
				return
			}
			project.BriefText = strings.TrimSpace(briefText)
		case "profile":
			if commerceJSONNull(value) {
				project.Profile = commerce.ProductBriefProfile{}
				continue
			}
			var dto commerceBriefProfileDTO
			if !unmarshalCommerceField(w, value, &dto) {
				return
			}
			project.Profile = commerceProfileFromDTO(dto)
		case "scriptPlan":
			if commerceJSONNull(value) {
				project.ScriptPlan = commerce.ScriptPlan{}
				continue
			}
			var dto commerceScriptPlanDTO
			if !unmarshalCommerceField(w, value, &dto) {
				return
			}
			project.ScriptPlan = commerceScriptPlanFromDTO(dto)
			commerce.NormalizeScriptPlan(&project.ScriptPlan)
		case "selectedVersionId":
			var selectedVersionID string
			if !unmarshalCommerceField(w, value, &selectedVersionID) {
				return
			}
			project.SelectedVersionID = strings.TrimSpace(selectedVersionID)
		case "storyboard":
			var shots []commerce.StoryboardShot
			if !commerceJSONNull(value) {
				if err := json.Unmarshal(value, &shots); err != nil {
					previewError(w, http.StatusBadRequest, "invalid_params", "分镜数据格式无效")
					return
				}
			}
			project.Storyboard = normalizeCommerceStoryboard(shots)
		case "rawVideoIds":
			var ids []string
			if !commerceJSONNull(value) {
				if err := json.Unmarshal(value, &ids); err != nil {
					previewError(w, http.StatusBadRequest, "invalid_params", "实拍素材 ID 格式无效")
					return
				}
			}
			project.RawVideoIDs = commerceStringSlice(ids)
		case "edl":
			if commerceJSONNull(value) {
				project.EDL = commerce.CommerceEDL{}
				continue
			}
			var payload commerceEDLPayload
			if !unmarshalCommerceField(w, value, &payload) {
				return
			}
			project.EDL = commerceEDLFromPayload(payload, true)
		}
	}
	project.Goods = normalizeCommerceGoods(project.Goods)
	project.Storyboard = normalizeCommerceStoryboard(project.Storyboard)
	if project.RawVideoIDs == nil {
		project.RawVideoIDs = []string{}
	}
	project.EDL = normalizeCommerceEDL(project.EDL, false)
	saved, err := s.commerceStore.UpdateProject(r.Context(), owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func (s *Server) commerceDeleteProject(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	if !canvasID.MatchString(projectID) {
		previewError(w, http.StatusNotFound, "not_found", "带货项目不存在")
		return
	}
	if err := s.commerceStore.DeleteProject(r.Context(), owner, projectID); err != nil {
		if errors.Is(err, commerce.ErrNotFound) {
			previewError(w, http.StatusNotFound, "not_found", "带货项目不存在")
			return
		}
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, map[string]any{"deleted": true})
}

func normalizeCommerceGoods(g commerce.GoodsInfo) commerce.GoodsInfo {
	g.Images = commerceRawStringSlice(g.Images)
	g.DetailImages = commerceRawStringSlice(g.DetailImages)
	g.ImportedImageResourceIDs = commerceRawStringSlice(g.ImportedImageResourceIDs)
	g.CommentTags = commerceRawStringSlice(g.CommentTags)
	g.Services = commerceRawStringSlice(g.Services)
	g.Logistics = commerceRawStringSlice(g.Logistics)
	if g.SKUs == nil {
		g.SKUs = []commerce.GoodsSKU{}
	}
	if g.Attributes == nil {
		g.Attributes = map[string][]string{}
	} else {
		for key, values := range g.Attributes {
			g.Attributes[key] = commerceRawStringSlice(values)
		}
	}
	return g
}

func commerceGoodsImageURLs(g commerce.GoodsInfo) []string {
	candidates := make([]string, 0, len(g.Images)+1)
	seen := map[string]bool{}
	add := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || seen[trimmed] || len(candidates) >= commerceMaxGoodsImageURLs {
			return
		}
		parsed, err := url.Parse(trimmed)
		if err != nil || parsed == nil || parsed.Host == "" || parsed.User != nil {
			return
		}
		seen[trimmed] = true
		candidates = append(candidates, trimmed)
	}
	for _, image := range g.Images {
		add(image)
	}
	add(g.MainImage)
	return candidates
}

func commerceImageExtension(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ""
	}
}

// importCommerceGoodsImages downloads up to five product hero images from the
// public internet into the current owner's media store. Individual failures are
// skipped so a flaky CDN never blocks product parsing.
func (s *Server) importCommerceGoodsImages(ctx context.Context, owner string, urls []string) []string {
	objects, err := canvasTaskObjects(s)
	if err != nil {
		return []string{}
	}
	client := s.commerceHTTP()
	result := make([]string, 0, commerceMaxGoodsImages)
	for _, rawURL := range urls {
		if len(result) >= commerceMaxGoodsImages {
			break
		}
		reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
		if reqErr != nil {
			cancel()
			continue
		}
		req.Header.Set("Accept", "image/*")
		resp, doErr := client.Do(req)
		if doErr != nil {
			cancel()
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, commerceMaxGoodsImageBytes+1))
		_ = resp.Body.Close()
		cancel()
		if resp.StatusCode != http.StatusOK || readErr != nil || len(data) == 0 || int64(len(data)) > commerceMaxGoodsImageBytes {
			continue
		}
		mime := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(data), ";")[0]))
		ext := commerceImageExtension(mime)
		if ext == "" {
			continue
		}
		res, _, storeErr := objects.StoreStream(ctx, owner, "image", fmt.Sprintf("goods-image-%d%s", len(result)+1, ext), mime, int64(len(data)), 0, 0, 0, bytes.NewReader(data), nil)
		if storeErr != nil || res == nil || res.UserID != owner || res.ID == "" {
			continue
		}
		result = append(result, res.ID)
	}
	return result
}

func commerceGoodsCacheKey(shareText string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(shareText)))
	return "goods:" + hex.EncodeToString(sum[:])
}

type commerceConfigError struct {
	service string
	cause   error
}

func (e *commerceConfigError) Error() string { return e.service + " 配置不可用" }
func (e *commerceConfigError) Unwrap() error { return e.cause }

func (s *Server) fetchCommerceGoods(ctx context.Context, w http.ResponseWriter, shareText string) (commerce.GoodsInfo, bool) {
	if s.store == nil {
		previewError(w, http.StatusServiceUnavailable, "external_config_unavailable", "外部数据接口配置暂不可用")
		return commerce.GoodsInfo{}, false
	}
	justone, err := s.store.ResolveExternalConfig(ctx, s.modelKeyDir, "justone")
	if err != nil {
		writeCommerceGoodsError(w, &commerceConfigError{"商品详情所需的 JustOneAPI", err})
		return commerce.GoodsInfo{}, false
	}
	client := commerce.NewDouyinGoodsClient(s.commerceHTTPClient)
	client.JustOneBase = justone.Endpoint
	client.JustOneToken = justone.Token
	client.ResolveTikHub = func(ctx context.Context) (string, string, error) {
		cfg, err := s.store.ResolveExternalConfig(ctx, s.modelKeyDir, "tikhub")
		if err != nil {
			return "", "", &commerceConfigError{"视频挂车解析所需的 TikHub", err}
		}
		return cfg.Endpoint, cfg.Token, nil
	}
	goods, err := client.FetchGoods(ctx, shareText)
	if err != nil {
		writeCommerceGoodsError(w, err)
		return commerce.GoodsInfo{}, false
	}
	return normalizeCommerceGoods(goods), true
}

func writeCommerceGoodsError(w http.ResponseWriter, err error) {
	if errors.Is(err, commerce.ErrDouyinUpstream) || errors.Is(err, context.DeadlineExceeded) {
		log.Printf("commerce parse-goods: %v", err)
	}
	var config *commerceConfigError
	switch {
	case errors.Is(err, context.Canceled):
		previewError(w, http.StatusRequestTimeout, "request_cancelled", "请求已取消")
	case errors.Is(err, context.DeadlineExceeded):
		previewError(w, http.StatusGatewayTimeout, "goods_fetch_timeout", "商品信息解析超时，请稍后重试")
	case errors.As(err, &config):
		if errors.Is(err, creativestudio.ErrExternalConfigMissing) {
			previewError(w, http.StatusServiceUnavailable, "external_config_missing", "请管理员前往 /admin/models 配置"+config.service+" 密钥")
		} else {
			previewError(w, http.StatusInternalServerError, "external_config_unavailable", "外部数据接口配置读取失败")
		}
	case errors.Is(err, commerce.ErrShareInputInvalid):
		previewError(w, http.StatusBadRequest, "invalid_share_text", "未识别到有效的抖音分享链接或商品 ID")
	case errors.Is(err, commerce.ErrDouyinResolve):
		previewError(w, http.StatusBadRequest, "goods_resolve_failed", "无法从短链识别商品，请重新分享抖音商城商品或直接输入商品 ID")
	case errors.Is(err, commerce.ErrDouyinGoodsNotFound):
		previewError(w, http.StatusNotFound, "goods_not_found", "该视频未挂载购物车商品")
	case errors.Is(err, commerce.ErrDouyinAuth):
		previewError(w, http.StatusServiceUnavailable, "goods_auth_failed", "商品数据接口拒绝访问，请联系管理员检查接口授权与权限")
	case errors.Is(err, commerce.ErrDouyinQuota):
		previewError(w, http.StatusServiceUnavailable, "goods_quota_exhausted", "商品数据接口额度不足，请联系管理员检查 JustOneAPI 余额或预算")
	case errors.Is(err, commerce.ErrDouyinRateLimit):
		previewError(w, http.StatusTooManyRequests, "goods_rate_limited", "商品数据接口请求过于频繁，请稍后重试")
	default:
		previewError(w, http.StatusBadGateway, "goods_fetch_failed", "暂时无法获取商品信息，请稍后重试或手动填写商品资料")
	}
}
