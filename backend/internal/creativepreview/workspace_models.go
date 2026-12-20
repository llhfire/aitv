package creativepreview

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"infinite-canvas/backend/internal/creativestudio"
)

const (
	managedChannelID   = "creative-managed"
	managedChannelName = "平台托管模型"
)

var (
	managedTextStageOrder   = []string{"general_text", "drama_draft", "drama_rewrite", "skit_draft", "drama_review", "skit_review", "vision"}
	managedImageStageOrder  = []string{"image_generate", "image_edit"}
	managedVideoStageOrder  = []string{"video_generate", "video_edit", "lip_sync", "motion_transfer"}
	managedAudioStageOrder  = []string{"voice_generate"}
	managedVideoFlashModel  = creativestudio.ManagedVideoFlash
	managedVideoSeriesModel = creativestudio.ManagedVideoStandard
)

type managedModelBuilder struct {
	models        []any
	modelProfiles []any
	logicalModels []any
	profileIndex  map[string]int
	logicalIndex  map[string]int
	modelSeen     map[string]bool
	logicalSeen   map[string]bool
}

func newManagedModelBuilder() *managedModelBuilder {
	return &managedModelBuilder{
		profileIndex: map[string]int{},
		logicalIndex: map[string]int{},
		modelSeen:    map[string]bool{},
		logicalSeen:  map[string]bool{},
	}
}

func (b *managedModelBuilder) add(model, capability, protocol string, inputModalities []string) {
	model = strings.TrimSpace(model)
	if model == "" {
		return
	}
	if !b.modelSeen[model] {
		b.modelSeen[model] = true
		b.models = append(b.models, model)
	}
	if index, ok := b.profileIndex[model]; ok {
		if len(inputModalities) > 0 {
			if profile, okProfile := b.modelProfiles[index].(map[string]any); okProfile {
				profile["inputModalities"] = inputModalities
			}
		}
		return
	}
	profile := map[string]any{
		"model":       model,
		"displayName": model,
		"capability":  capability,
		"protocol":    protocol,
	}
	if len(inputModalities) > 0 {
		profile["inputModalities"] = inputModalities
	}
	b.profileIndex[model] = len(b.modelProfiles)
	b.modelProfiles = append(b.modelProfiles, profile)
	if !b.logicalSeen[model] {
		b.logicalSeen[model] = true
		b.logicalIndex[model] = len(b.logicalModels)
		b.logicalModels = append(b.logicalModels, map[string]any{
			"id":          model,
			"name":        model,
			"channelId":   managedChannelID,
			"channelName": managedChannelName,
			"capability":  capability,
		})
	}
}

func managedCatalogProtocol(capability string) string {
	switch capability {
	case "image":
		return "openai-image"
	case "video":
		return "volcengine-ark-video"
	case "audio", "asr":
		return "openai-audio"
	default:
		return "chat-completion"
	}
}

// addCatalog merges an administrator-published catalogue entry. Only the
// client-safe fields (display name, capability, credits hint and tags) are
// copied; endpoints and credentials are never part of PublishedCatalogModel.
func (b *managedModelBuilder) addCatalog(entry creativestudio.PublishedCatalogModel) {
	model := strings.TrimSpace(entry.ModelID)
	capability := strings.TrimSpace(entry.Capability)
	if model == "" {
		return
	}
	switch capability {
	case "text", "vision", "image", "video", "audio", "asr":
	default:
		return
	}
	protocol := managedCatalogProtocol(capability)
	b.add(model, capability, protocol, nil)
	index, ok := b.profileIndex[model]
	if !ok {
		return
	}
	profile, ok := b.modelProfiles[index].(map[string]any)
	if !ok {
		return
	}
	displayName := strings.TrimSpace(entry.DisplayName)
	if displayName == "" {
		displayName = model
	}
	profile["displayName"] = displayName
	profile["capability"] = capability
	profile["protocol"] = protocol
	tags := make([]string, 0, len(entry.Tags))
	tags = append(tags, entry.Tags...)
	profile["tags"] = tags
	profile["creditsHint"] = entry.CreditsHint
	if logicalIndex, ok := b.logicalIndex[model]; ok {
		if logical, ok := b.logicalModels[logicalIndex].(map[string]any); ok {
			logical["name"] = displayName
			logical["capability"] = capability
			logical["tags"] = append([]string{}, tags...)
			logical["creditsHint"] = entry.CreditsHint
		}
	}
}

func managedSelection(channelID, model string) string {
	if strings.TrimSpace(model) == "" {
		return ""
	}
	return channelID + "::" + model
}

func pickFirstVerified(byStage map[string]creativestudio.VerifiedStageModel, order []string) string {
	for _, stage := range order {
		if row, ok := byStage[stage]; ok && strings.TrimSpace(row.Model) != "" {
			return row.Model
		}
	}
	return ""
}

// buildManagedModelConfig turns verified stage models into the single system
// managed channel expected by GET /api/web/model-config. It never exposes
// endpoints or credentials.
func (s *Server) buildManagedModelConfig(ctx context.Context) (config map[string]any, logicalModels []any, revision int64) {
	byStage := map[string]creativestudio.VerifiedStageModel{}
	if s != nil && s.store != nil {
		if rows, err := s.store.ListVerifiedStageModels(ctx); err == nil {
			for _, row := range rows {
				byStage[row.Stage] = row
				revision += row.Version
			}
		}
	}
	if revision < 1 {
		revision = 1
	}
	builder := newManagedModelBuilder()

	for _, stage := range managedTextStageOrder {
		row, ok := byStage[stage]
		if !ok || strings.TrimSpace(row.Model) == "" {
			continue
		}
		if stage == "vision" {
			builder.add(row.Model, "text", "chat-completion", []string{"text", "image"})
		} else {
			builder.add(row.Model, "text", "chat-completion", nil)
		}
	}

	for _, stage := range managedImageStageOrder {
		row, ok := byStage[stage]
		if !ok || strings.TrimSpace(row.Model) == "" {
			continue
		}
		builder.add(row.Model, "image", "openai-image", nil)
	}

	for _, stage := range managedVideoStageOrder {
		row, ok := byStage[stage]
		if !ok || strings.TrimSpace(row.Model) == "" {
			continue
		}
		builder.add(row.Model, "video", "volcengine-ark-video", nil)
		if stage == "video_generate" && row.Model == managedVideoFlashModel {
			builder.add(managedVideoSeriesModel, "video", "volcengine-ark-video", nil)
		}
	}

	for _, stage := range managedAudioStageOrder {
		row, ok := byStage[stage]
		if !ok || strings.TrimSpace(row.Model) == "" {
			continue
		}
		builder.add(row.Model, "audio", "openai-audio", nil)
	}

	if s != nil && s.store != nil {
		if catalog, err := s.store.ListPublishedCatalogModels(ctx); err == nil {
			for _, entry := range catalog {
				if entry.Capability == "text" && !entry.Verified {
					continue
				}
				builder.addCatalog(entry)
			}
		}
	}

	textModel := pickFirstVerified(byStage, []string{"general_text"})
	if textModel == "" {
		textModel = pickFirstVerified(byStage, []string{"drama_draft"})
	}
	assistantModel := pickFirstVerified(byStage, []string{"general_text"})
	mediaReviewModel := pickFirstVerified(byStage, []string{"vision"})
	if mediaReviewModel == "" {
		mediaReviewModel = pickFirstVerified(byStage, []string{"general_text"})
	}
	imageModel := pickFirstVerified(byStage, []string{"image_generate"})
	if imageModel == "" {
		imageModel = pickFirstVerified(byStage, []string{"image_edit"})
	}
	videoModel := pickFirstVerified(byStage, []string{"video_generate"})
	if videoModel == "" {
		videoModel = pickFirstVerified(byStage, managedVideoStageOrder[1:])
	}
	audioModel := pickFirstVerified(byStage, []string{"voice_generate"})

	channel := map[string]any{
		"id":            managedChannelID,
		"name":          managedChannelName,
		"scope":         "system",
		"enabled":       true,
		"pinned":        true,
		"baseUrl":       "",
		"apiKey":        "",
		"secretKey":     "",
		"hasApiKey":     true,
		"models":        builder.models,
		"modelProfiles": builder.modelProfiles,
	}
	config = map[string]any{"channels": []any{channel}}
	setDefault := func(key, model string) {
		if selection := managedSelection(managedChannelID, model); selection != "" {
			config[key] = selection
		}
	}
	setDefault("textModel", textModel)
	setDefault("assistantModel", assistantModel)
	setDefault("mediaReviewModel", mediaReviewModel)
	setDefault("imageModel", imageModel)
	setDefault("videoModel", videoModel)
	setDefault("audioModel", audioModel)
	if builder.logicalModels == nil {
		logicalModels = []any{}
	} else {
		logicalModels = builder.logicalModels
	}
	return config, logicalModels, revision
}

const (
	managedModelsOnlyReason  = "managed_models_only"
	managedModelsOnlyMessage = "模型渠道由平台运营统一配置，前台仅支持选择已上架模型"
)

func (s *Server) workspaceModelConfig(w http.ResponseWriter, r *http.Request) {
	if !s.authorizePreviewRequest(w, r) {
		return
	}
	cfg, _, rev := s.buildManagedModelConfig(r.Context())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "msg": "ok", "data": map[string]any{
		"config":   cfg,
		"revision": rev,
		"health":   "ready",
		"source":   "creative-managed",
	}})
}

// serveWorkspaceModelConfigRoute keeps the read-only managed catalogue while
// refusing every legacy frontend write attempt with a machine-readable reason.
func (s *Server) serveWorkspaceModelConfigRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		s.workspaceModelConfig(w, r)
		return
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return
	}
	previewError(w, http.StatusForbidden, managedModelsOnlyReason, managedModelsOnlyMessage)
}

// serveBlockedCustomModelRelay retires every frontend /api/ai/custom request:
// model channels are configured exclusively by operators through /api/admin.
func (s *Server) serveBlockedCustomModelRelay(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return
	}
	previewError(w, http.StatusForbidden, managedModelsOnlyReason, managedModelsOnlyMessage)
}
