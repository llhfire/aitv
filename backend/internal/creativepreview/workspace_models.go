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
	managedVideoFlashModel  = "doubao-seedance-2-5-flash"
	managedVideoSeriesModel = "doubao-seedance-2-5"
)

type managedModelBuilder struct {
	models        []any
	modelProfiles []any
	logicalModels []any
	profileIndex  map[string]int
	modelSeen     map[string]bool
	logicalSeen   map[string]bool
}

func newManagedModelBuilder() *managedModelBuilder {
	return &managedModelBuilder{
		profileIndex: map[string]int{},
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
		b.logicalModels = append(b.logicalModels, map[string]any{
			"id":          model,
			"name":        model,
			"channelId":   managedChannelID,
			"channelName": managedChannelName,
			"capability":  capability,
		})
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
