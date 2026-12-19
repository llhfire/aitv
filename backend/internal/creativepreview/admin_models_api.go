package creativepreview

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"infinite-canvas/backend/internal/creativestudio"
)

// ---------- Pricing DTOs ----------

type adminScenarioPriceDTO struct {
	ScenarioKey    string    `json:"scenarioKey"`
	Category       string    `json:"category"`
	Label          string    `json:"label"`
	StageRef       string    `json:"stageRef"`
	Credits        int64     `json:"credits"`
	CostFen        int64     `json:"costFen"`
	BillingUnit    string    `json:"billingUnit"`
	Enabled        bool      `json:"enabled"`
	Version        int64     `json:"version"`
	GrossMarginPct float64   `json:"grossMarginPct"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func adminScenarioPriceItem(row creativestudio.ScenarioPriceView) adminScenarioPriceDTO {
	return adminScenarioPriceDTO{
		ScenarioKey: row.ScenarioKey, Category: row.Category, Label: row.Label, StageRef: row.StageRef,
		Credits: row.Credits, CostFen: row.CostFen, BillingUnit: row.BillingUnit, Enabled: row.Enabled,
		Version: row.Version, GrossMarginPct: row.GrossMarginPct, UpdatedAt: row.UpdatedAt,
	}
}

func (s *Server) handleAdminListPricing(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	rows, err := s.store.ListScenarioPrices(r.Context(), actor.ID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	settings, err := s.store.GetRegistrationSettings(r.Context())
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	items := make([]adminScenarioPriceDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, adminScenarioPriceItem(row))
	}
	mediaOK(w, map[string]any{"scenarios": items, "creditYuanRate": settings.CreditYuanRate})
}

type adminScenarioSaveRequest struct {
	ScenarioKey string `json:"scenarioKey"`
	Credits     int64  `json:"credits"`
	CostFen     int64  `json:"costFen"`
	BillingUnit string `json:"billingUnit"`
	Enabled     bool   `json:"enabled"`
}

func (s *Server) handleAdminSaveScenario(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload adminScenarioSaveRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	enabled := payload.Enabled
	saved, err := s.store.SaveScenarioPrice(r.Context(), actor.ID, creativestudio.ScenarioPriceInput{
		ScenarioKey: payload.ScenarioKey, Credits: payload.Credits, CostFen: payload.CostFen,
		BillingUnit: payload.BillingUnit, Enabled: &enabled,
	})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	rows, err := s.store.ListScenarioPrices(r.Context(), actor.ID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	for _, row := range rows {
		if row.ScenarioKey == saved.ScenarioKey {
			mediaOK(w, adminScenarioPriceItem(row))
			return
		}
	}
	writeAdminDomainError(w, creativestudio.ErrNotFound)
}

// ---------- Model center DTOs ----------

type adminModelChannelDTO struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Protocol       string    `json:"protocol"`
	BaseURL        string    `json:"baseUrl"`
	KeyPreview     string    `json:"keyPreview"`
	HasKey         bool      `json:"hasKey"`
	MaxConcurrency int       `json:"maxConcurrency"`
	TimeoutSec     int       `json:"timeoutSec"`
	Enabled        bool      `json:"enabled"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func adminModelChannelItem(row creativestudio.ModelChannel) adminModelChannelDTO {
	return adminModelChannelDTO{
		ID: row.ID, Name: row.Name, Protocol: row.Protocol, BaseURL: row.BaseURL,
		KeyPreview: row.KeyPreview, HasKey: row.KeyPreview != "", MaxConcurrency: row.MaxConcurrency,
		TimeoutSec: row.TimeoutSec, Enabled: row.Enabled, UpdatedAt: row.UpdatedAt,
	}
}

type adminCatalogModelDTO struct {
	ID                 string    `json:"id"`
	ChannelID          string    `json:"channelId"`
	ChannelName        string    `json:"channelName,omitempty"`
	ModelID            string    `json:"modelId"`
	DisplayName        string    `json:"displayName"`
	Capability         string    `json:"capability"`
	Enabled            bool      `json:"enabled"`
	SortOrder          int       `json:"sortOrder"`
	CostFen            int64     `json:"costFen"`
	PriceMultiplierBps int       `json:"priceMultiplierBps"`
	CreditsHint        int64     `json:"creditsHint"`
	Tags               []string  `json:"tags"`
	Verified           bool      `json:"verified"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

func adminCatalogModelItem(row creativestudio.CatalogModel, channelName string) adminCatalogModelDTO {
	tags := row.Tags
	if tags == nil {
		tags = []string{}
	}
	return adminCatalogModelDTO{
		ID: row.ID, ChannelID: row.ChannelID, ChannelName: channelName, ModelID: row.ModelID,
		DisplayName: row.DisplayName, Capability: row.Capability, Enabled: row.Enabled,
		SortOrder: row.SortOrder, CostFen: row.CostFen, PriceMultiplierBps: row.PriceMultiplierBps,
		CreditsHint: row.CreditsHint, Tags: tags, Verified: row.Verified, UpdatedAt: row.UpdatedAt,
	}
}

type adminStageBindingDTO struct {
	Stage               string  `json:"stage"`
	Label               string  `json:"label"`
	Kind                string  `json:"kind"`
	Model               string  `json:"model"`
	Endpoint            string  `json:"endpoint"`
	Verified            bool    `json:"verified"`
	HasKey              bool    `json:"hasKey"`
	Version             int64   `json:"version"`
	TaskTypeConstraints bool    `json:"taskTypeConstraints"`
	VideoProtocol       *string `json:"videoProtocol"`
}

func adminStageBindingItem(row creativestudio.StageSummary) adminStageBindingDTO {
	var videoProtocol *string
	if row.VideoProtocol != "" {
		value := row.VideoProtocol
		videoProtocol = &value
	}
	return adminStageBindingDTO{
		Stage: row.Stage, Label: row.Label, Kind: row.Kind, Model: row.Model,
		Endpoint: row.Endpoint, Verified: row.Verified, HasKey: row.HasKey, Version: row.Version,
		TaskTypeConstraints: row.TaskTypeConstraints, VideoProtocol: videoProtocol,
	}
}

func (s *Server) adminChannelNames(ctx context.Context, rows []creativestudio.ModelChannel) map[string]string {
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		names[row.ID] = row.Name
	}
	return names
}

func (s *Server) handleAdminModelCenter(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	channels, err := s.store.ListModelChannels(r.Context(), actor.ID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	catalog, err := s.store.ListCatalogModels(r.Context(), actor.ID, "")
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	stages, err := s.store.ListStageModels(r.Context(), actor.ID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	external, err := s.store.ListExternalConfigs(r.Context(), actor.ID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	channelItems := make([]adminModelChannelDTO, 0, len(channels))
	for _, row := range channels {
		channelItems = append(channelItems, adminModelChannelItem(row))
	}
	names := s.adminChannelNames(r.Context(), channels)
	catalogItems := make([]adminCatalogModelDTO, 0, len(catalog))
	for _, row := range catalog {
		catalogItems = append(catalogItems, adminCatalogModelItem(row, names[row.ChannelID]))
	}
	stageItems := make([]adminStageBindingDTO, 0, len(stages))
	for _, row := range stages {
		stageItems = append(stageItems, adminStageBindingItem(row))
	}
	if external == nil {
		external = []creativestudio.ExternalConfigSummary{}
	}
	mediaOK(w, map[string]any{
		"channels": channelItems, "catalog": catalogItems, "stages": stageItems, "external": external,
	})
}

type adminChannelSaveRequest struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Protocol       string `json:"protocol"`
	BaseURL        string `json:"baseUrl"`
	APIKey         string `json:"apiKey"`
	MaxConcurrency int    `json:"maxConcurrency"`
	TimeoutSec     int    `json:"timeoutSec"`
	Enabled        *bool  `json:"enabled"`
}

func (s *Server) handleAdminSaveChannel(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload adminChannelSaveRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	row, err := s.store.SaveModelChannel(r.Context(), actor.ID, s.modelKeyDir, creativestudio.ModelChannelInput{
		ID: payload.ID, Name: payload.Name, Protocol: payload.Protocol, BaseURL: payload.BaseURL,
		Key: payload.APIKey, MaxConcurrency: payload.MaxConcurrency, TimeoutSec: payload.TimeoutSec,
		Enabled: payload.Enabled,
	})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, adminModelChannelItem(*row))
}

func (s *Server) handleAdminDeleteChannel(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, channelID string) {
	if err := s.store.DeleteModelChannel(r.Context(), actor.ID, channelID); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"deleted": true})
}

func writeAdminProbeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, creativestudio.ErrInvalid), errors.Is(err, creativestudio.ErrForbidden),
		errors.Is(err, creativestudio.ErrNotFound), errors.Is(err, creativestudio.ErrConflict):
		writeAdminDomainError(w, err)
	default:
		previewError(w, http.StatusBadRequest, "channel_probe_failed", "渠道探测失败，请检查服务地址与访问密钥")
	}
}

func (s *Server) handleAdminProbeChannel(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, channelID string) {
	var payload struct{}
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	models, err := s.store.ProbeChannelModels(r.Context(), actor.ID, s.modelKeyDir, channelID)
	if err != nil {
		writeAdminProbeError(w, err)
		return
	}
	if models == nil {
		models = []string{}
	}
	mediaOK(w, map[string]any{"models": models})
}

type adminCatalogSaveRequest struct {
	ID                 string   `json:"id"`
	ChannelID          string   `json:"channelId"`
	ModelID            string   `json:"modelId"`
	DisplayName        string   `json:"displayName"`
	Capability         string   `json:"capability"`
	Enabled            bool     `json:"enabled"`
	SortOrder          int      `json:"sortOrder"`
	CostFen            int64    `json:"costFen"`
	PriceMultiplierBps int      `json:"priceMultiplierBps"`
	CreditsHint        int64    `json:"creditsHint"`
	Tags               []string `json:"tags"`
	Verified           bool     `json:"verified"`
}

func (s *Server) handleAdminSaveCatalogModel(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload adminCatalogSaveRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	row, err := s.store.SaveCatalogModel(r.Context(), actor.ID, creativestudio.CatalogModelInput{
		ID: payload.ID, ChannelID: payload.ChannelID, ModelID: payload.ModelID,
		DisplayName: payload.DisplayName, Capability: payload.Capability, Enabled: payload.Enabled,
		SortOrder: payload.SortOrder, CostFen: payload.CostFen, PriceMultiplierBps: payload.PriceMultiplierBps,
		CreditsHint: payload.CreditsHint, Tags: payload.Tags, Verified: payload.Verified,
	})
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	channelName := ""
	var channel creativestudio.ModelChannel
	if err := s.store.DB().WithContext(r.Context()).Select("id", "name").Where("id = ?", row.ChannelID).Take(&channel).Error; err == nil {
		channelName = channel.Name
	}
	mediaOK(w, adminCatalogModelItem(*row, channelName))
}

func (s *Server) handleAdminDeleteCatalogModel(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account, modelRowID string) {
	if err := s.store.DeleteCatalogModel(r.Context(), actor.ID, modelRowID); err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, map[string]any{"deleted": true})
}

type adminStageBindRequest struct {
	Stage               string  `json:"stage"`
	CatalogModelID      string  `json:"catalogModelId"`
	Model               string  `json:"model"`
	Endpoint            string  `json:"endpoint"`
	Key                 string  `json:"key"`
	TaskTypeConstraints *bool   `json:"taskTypeConstraints"`
	VideoProtocol       *string `json:"videoProtocol"`
}

func (s *Server) adminStageBinding(ctx context.Context, actorID, stage string) (adminStageBindingDTO, error) {
	rows, err := s.store.ListStageModels(ctx, actorID)
	if err != nil {
		return adminStageBindingDTO{}, err
	}
	for _, row := range rows {
		if row.Stage == strings.TrimSpace(stage) {
			return adminStageBindingItem(row), nil
		}
	}
	return adminStageBindingDTO{}, creativestudio.ErrNotFound
}

func (s *Server) handleAdminBindStage(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload adminStageBindRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	var err error
	if strings.TrimSpace(payload.CatalogModelID) != "" {
		err = s.store.BindCatalogModelToStage(r.Context(), actor.ID, s.modelKeyDir, payload.Stage, payload.CatalogModelID)
	} else {
		err = s.store.SaveStageModel(r.Context(), actor.ID, s.modelKeyDir, creativestudio.StageInput{
			Stage: payload.Stage, Model: payload.Model, Endpoint: payload.Endpoint, Key: payload.Key,
			TaskTypeConstraints: payload.TaskTypeConstraints, VideoProtocol: payload.VideoProtocol,
		})
	}
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	item, err := s.adminStageBinding(r.Context(), actor.ID, payload.Stage)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, item)
}

type adminStageVerifyRequest struct {
	Stage string `json:"stage"`
}

func (s *Server) handleAdminVerifyStage(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload adminStageVerifyRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	if err := s.store.VerifyStageModel(r.Context(), actor.ID, s.modelKeyDir, payload.Stage, creativestudio.HTTPModelVerifier{}); err != nil {
		switch {
		case errors.Is(err, creativestudio.ErrInvalid), errors.Is(err, creativestudio.ErrForbidden),
			errors.Is(err, creativestudio.ErrNotFound), errors.Is(err, creativestudio.ErrConflict):
			writeAdminDomainError(w, err)
		default:
			previewError(w, http.StatusBadRequest, "model_verify_failed", "模型验证失败，请检查模型名称、服务地址与访问凭证")
		}
		return
	}
	item, err := s.adminStageBinding(r.Context(), actor.ID, payload.Stage)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	mediaOK(w, item)
}

type adminExternalSaveRequest struct {
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint"`
	Key      string `json:"key"`
}

func (s *Server) handleAdminSaveExternal(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	var payload adminExternalSaveRequest
	if !decodeJSONBody(w, r, &payload) {
		return
	}
	if err := s.store.SaveExternalConfig(r.Context(), actor.ID, s.modelKeyDir, payload.Provider, payload.Endpoint, payload.Key); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeAdminDomainError(w, creativestudio.ErrNotFound)
			return
		}
		writeAdminDomainError(w, err)
		return
	}
	rows, err := s.store.ListExternalConfigs(r.Context(), actor.ID)
	if err != nil {
		writeAdminDomainError(w, err)
		return
	}
	for _, row := range rows {
		if row.Provider == strings.TrimSpace(payload.Provider) {
			mediaOK(w, row)
			return
		}
	}
	writeAdminDomainError(w, creativestudio.ErrNotFound)
}
