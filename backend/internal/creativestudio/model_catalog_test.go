package creativestudio

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestModelCatalogLayerAndStageSync(t *testing.T) {
	if got := maskChannelKey("fixture-channel-key-1234"); got != "fix****1234" {
		t.Fatalf("mask preview = %q", got)
	}
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()
	keyDir := t.TempDir()
	const channelSecret = "fixture-channel-key-2026"

	if _, err := store.ListModelChannels(ctx, "not-admin"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin list channels = %v", err)
	}
	if _, err := store.SaveModelChannel(ctx, "not-admin", keyDir, ModelChannelInput{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin save channel = %v", err)
	}
	channel, err := store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		Name: "Primary Gateway", Protocol: "openai-compatible", BaseURL: "https://api.example.test/v1/",
		Key: channelSecret, MaxConcurrency: 8, TimeoutSec: 90,
	})
	if err != nil {
		t.Fatal(err)
	}
	if channel.BaseURL != "https://api.example.test/v1" || channel.KeyPreview != maskChannelKey(channelSecret) ||
		!channel.Enabled || channel.MaxConcurrency != 8 || channel.TimeoutSec != 90 || channel.UpdatedBy != adminID {
		t.Fatalf("saved channel: %#v", channel)
	}
	var storedChannel ModelChannel
	if err = db.Where("id = ?", channel.ID).Take(&storedChannel).Error; err != nil {
		t.Fatal(err)
	}
	if storedChannel.EncryptedKey == "" || strings.Contains(storedChannel.EncryptedKey, channelSecret) {
		t.Fatal("channel key not encrypted")
	}
	listed, err := store.ListModelChannels(ctx, adminID)
	if err != nil || len(listed) != 1 || listed[0].ID != channel.ID {
		t.Fatalf("list channels: %#v %v", listed, err)
	}
	encodedChannels, _ := json.Marshal(listed)
	if strings.Contains(string(encodedChannels), channelSecret) || strings.Contains(string(encodedChannels), storedChannel.EncryptedKey) {
		t.Fatal("admin channel view exposed key")
	}
	runtimeChannel, err := store.ResolveChannelSecret(ctx, keyDir, channel.ID)
	if err != nil || runtimeChannel.Secret != channelSecret || runtimeChannel.BaseURL != "https://api.example.test/v1" || runtimeChannel.TimeoutSec != 90 {
		t.Fatalf("resolve channel: %#v %v", runtimeChannel, err)
	}
	encodedRuntime, _ := json.Marshal(runtimeChannel)
	if strings.Contains(string(encodedRuntime), channelSecret) {
		t.Fatal("runtime channel secret serialized")
	}
	if _, err = store.ResolveChannelSecret(ctx, t.TempDir(), channel.ID); err == nil {
		t.Fatal("wrong key dir resolved channel")
	}
	if _, err = store.ResolveChannelSecret(ctx, keyDir, "missing-channel"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing channel resolve = %v", err)
	}

	for _, bad := range []ModelChannelInput{
		{Name: "", Protocol: "openai-compatible", BaseURL: "https://api.example.test/v1", Key: "fixture-invalid-key-2026"},
		{Name: "Bad Proto", Protocol: "grpc", BaseURL: "https://api.example.test/v1", Key: "fixture-invalid-key-2026"},
		{Name: "Bad URL", Protocol: "openai-compatible", BaseURL: "http://api.example.test/v1", Key: "fixture-invalid-key-2026"},
		{Name: "Bad URL2", Protocol: "openai-compatible", BaseURL: "https://127.0.0.1/v1", Key: "fixture-invalid-key-2026"},
		{Name: "No Key", Protocol: "openai-compatible", BaseURL: "https://api.example.test/v1"},
		{Name: "Bad Key", Protocol: "openai-compatible", BaseURL: "https://api.example.test/v1", Key: "line\nbreak"},
		{Name: "Bad Concurrency", Protocol: "openai-compatible", BaseURL: "https://api.example.test/v1", Key: "fixture-invalid-key-2026", MaxConcurrency: 101},
		{Name: "Bad Timeout", Protocol: "openai-compatible", BaseURL: "https://api.example.test/v1", Key: "fixture-invalid-key-2026", TimeoutSec: 4},
	} {
		if _, err = store.SaveModelChannel(ctx, adminID, keyDir, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid channel accepted %#v: %v", bad, err)
		}
	}
	updatedChannel, err := store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		ID: channel.ID, Name: "Primary Gateway v2", Protocol: "openai-compatible",
		BaseURL: "https://api.example.test/v1", Key: "",
	})
	if err != nil || updatedChannel.KeyPreview != channel.KeyPreview || !updatedChannel.Enabled {
		t.Fatalf("channel update preserving key: %#v %v", updatedChannel, err)
	}
	resolvedAgain, err := store.ResolveChannelSecret(ctx, keyDir, channel.ID)
	if err != nil || resolvedAgain.Secret != channelSecret {
		t.Fatalf("preserved key resolve: %#v %v", resolvedAgain, err)
	}
	if _, err = store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		ID: channel.ID, Name: "Moved", Protocol: "openai-compatible", BaseURL: "https://other.example.test/v1",
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("endpoint change reused key = %v", err)
	}
	const rotatedSecret = "fixture-rotated-key-2027"
	rotated, err := store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		ID: channel.ID, Name: "Primary Gateway", Protocol: "openai-compatible",
		BaseURL: "https://api.example.test/v1", Key: rotatedSecret,
	})
	if err != nil || rotated.KeyPreview != maskChannelKey(rotatedSecret) || strings.Contains(rotated.KeyPreview, rotatedSecret) {
		t.Fatalf("rotated channel: %#v %v", rotated, err)
	}
	rotatedRuntime, err := store.ResolveChannelSecret(ctx, keyDir, channel.ID)
	if err != nil || rotatedRuntime.Secret != rotatedSecret {
		t.Fatalf("rotated resolve: %#v %v", rotatedRuntime, err)
	}
	db.Where("id = ?", channel.ID).Take(&storedChannel)

	disabled := false
	secondChannel, err := store.SaveModelChannel(ctx, adminID, keyDir, ModelChannelInput{
		Name: "Disabled Gateway", Protocol: "volcengine-ark", BaseURL: "https://ark.example.test/api/v3",
		Key: "fixture-second-key-2026", Enabled: &disabled,
	})
	if err != nil || secondChannel.Enabled {
		t.Fatalf("disabled channel: %#v %v", secondChannel, err)
	}

	if _, err = store.SaveCatalogModel(ctx, "not-admin", CatalogModelInput{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin catalog save = %v", err)
	}
	videoModel, err := store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: channel.ID, ModelID: "video-model-1", DisplayName: "Video One",
		Capability: "video", Enabled: true, SortOrder: 2, CostFen: 120, PriceMultiplierBps: 12000,
		CreditsHint: 15, Tags: []string{"热推", "热推", " 4K "}, Verified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if videoModel.ID == "" || len(videoModel.Tags) != 2 || videoModel.Tags[0] != "热推" || videoModel.Tags[1] != "4K" ||
		!strings.Contains(videoModel.TagsJSON, "热推") || videoModel.PriceMultiplierBps != 12000 || !videoModel.Verified {
		t.Fatalf("saved catalog model: %#v", videoModel)
	}
	textModel, err := store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: channel.ID, ModelID: "text-model-1", Capability: "text", Enabled: false,
	})
	if err != nil || textModel.DisplayName != "text-model-1" || textModel.Tags == nil || textModel.TagsJSON != "[]" {
		t.Fatalf("text catalog model: %#v %v", textModel, err)
	}
	imageModel, err := store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: secondChannel.ID, ModelID: "image-model-1", Capability: "image", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []CatalogModelInput{
		{ChannelID: channel.ID, ModelID: "bad cap", Capability: "video"},
		{ChannelID: channel.ID, ModelID: "ok-model", Capability: "code"},
		{ChannelID: "missing-channel", ModelID: "ok-model", Capability: "text"},
		{ChannelID: channel.ID, ModelID: "ok-model", Capability: "text", CostFen: -1},
		{ChannelID: channel.ID, ModelID: "ok-model", Capability: "text", PriceMultiplierBps: 100001},
		{ChannelID: channel.ID, ModelID: "ok-model", Capability: "text", Tags: []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "14", "15", "16", "17"}},
		{ID: "bad id", ChannelID: channel.ID, ModelID: "ok-model", Capability: "text"},
	} {
		if _, err = store.SaveCatalogModel(ctx, adminID, bad); !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrNotFound) {
			t.Fatalf("invalid catalog model accepted %#v: %v", bad, err)
		}
	}
	if _, err = store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ChannelID: channel.ID, ModelID: "video-model-1", Capability: "video",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate catalog model = %v", err)
	}

	byChannel, err := store.ListCatalogModels(ctx, adminID, channel.ID)
	if err != nil || len(byChannel) != 2 || byChannel[0].ID != textModel.ID || byChannel[1].ID != videoModel.ID {
		t.Fatalf("catalog models by channel: %#v %v", byChannel, err)
	}
	allModels, err := store.ListCatalogModels(ctx, adminID, "")
	if err != nil || len(allModels) != 3 {
		t.Fatalf("all catalog models: %d %v", len(allModels), err)
	}
	if _, err = store.ListCatalogModels(ctx, "not-admin", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin catalog list = %v", err)
	}

	published, err := store.ListPublishedCatalogModels(ctx)
	if err != nil || len(published) != 1 || published[0].ID != videoModel.ID || published[0].ModelID != "video-model-1" ||
		published[0].CreditsHint != 15 || len(published[0].Tags) != 2 || !published[0].Verified {
		t.Fatalf("published catalog: %#v %v", published, err)
	}
	encodedPublished, _ := json.Marshal(published)
	for _, forbidden := range []string{"api.example.test", channelSecret, rotatedSecret, maskChannelKey(channelSecret), "keyPreview", "baseUrl", "channelId", "encrypted"} {
		if strings.Contains(string(encodedPublished), forbidden) {
			t.Fatalf("published catalog leaked %q: %s", forbidden, encodedPublished)
		}
	}

	if err = store.BindCatalogModelToStage(ctx, "not-admin", keyDir, "video_generate", videoModel.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin bind = %v", err)
	}
	if err = store.BindCatalogModelToStage(ctx, adminID, keyDir, "bad-stage", videoModel.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad bind stage = %v", err)
	}
	if err = store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", "missing-model"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing bind model = %v", err)
	}
	if err = store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", videoModel.ID); err != nil {
		t.Fatal(err)
	}
	var stageRow StageModel
	if err = db.Where("stage = ?", "video_generate").Take(&stageRow).Error; err != nil {
		t.Fatal(err)
	}
	if stageRow.Model != "video-model-1" || stageRow.Endpoint != "https://api.example.test/v1" || !stageRow.Verified ||
		stageRow.Version != 1 || stageRow.EncryptedKey != storedChannel.EncryptedKey || strings.Contains(stageRow.EncryptedKey, rotatedSecret) {
		t.Fatalf("bound stage model: %#v", stageRow)
	}
	resolvedStage, err := store.ResolveStageModel(ctx, keyDir, "video_generate")
	if err != nil || resolvedStage.Model != "video-model-1" || resolvedStage.Secret != rotatedSecret || resolvedStage.Endpoint != "https://api.example.test/v1" {
		t.Fatalf("resolved bound stage: %#v %v", resolvedStage, err)
	}
	verifiedStages, err := store.ListVerifiedStageModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundVerified := false
	for _, item := range verifiedStages {
		if item.Stage == "video_generate" && item.Model == "video-model-1" {
			foundVerified = true
		}
	}
	if !foundVerified {
		t.Fatalf("bound stage missing from verified list: %#v", verifiedStages)
	}
	var bindAudit int64
	db.Model(&Audit{}).Where("action = ? AND target_id = ?", "model_stage_bind", "video_generate").Count(&bindAudit)
	if bindAudit != 1 {
		t.Fatalf("bind audit = %d", bindAudit)
	}

	unverified := videoModel
	unverified.ModelID = "video-model-2"
	unverified.Verified = false
	if _, err = store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ID: unverified.ID, ChannelID: channel.ID, ModelID: unverified.ModelID, DisplayName: unverified.DisplayName,
		Capability: "video", Enabled: true, SortOrder: 2, Tags: unverified.Tags, Verified: false,
	}); err != nil {
		t.Fatal(err)
	}
	if err = store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", videoModel.ID); err != nil {
		t.Fatal(err)
	}
	var rebound StageModel
	db.Where("stage = ?", "video_generate").Take(&rebound)
	if rebound.Version != 2 || rebound.Verified || rebound.Model != "video-model-2" {
		t.Fatalf("unverified rebind: %#v", rebound)
	}
	if _, err = store.ResolveStageModel(ctx, keyDir, "video_generate"); !errors.Is(err, ErrModelUnverified) {
		t.Fatalf("unverified stage resolved = %v", err)
	}
	if _, err = store.SaveCatalogModel(ctx, adminID, CatalogModelInput{
		ID: videoModel.ID, ChannelID: channel.ID, ModelID: "video-model-2", DisplayName: "Video Two",
		Capability: "video", Enabled: true, SortOrder: 2, Tags: []string{"4K"}, Verified: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err = store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", videoModel.ID); err != nil {
		t.Fatal(err)
	}
	var reverified StageModel
	db.Where("stage = ?", "video_generate").Take(&reverified)
	if reverified.Version != 3 || !reverified.Verified || reverified.Model != "video-model-2" {
		t.Fatalf("reverified rebind: %#v", reverified)
	}

	disableChannel := ModelChannelInput{
		ID: channel.ID, Name: "Primary Gateway", Protocol: "openai-compatible",
		BaseURL: "https://api.example.test/v1", Enabled: &disabled,
	}
	if _, err = store.SaveModelChannel(ctx, adminID, keyDir, disableChannel); err != nil {
		t.Fatal(err)
	}
	if err = store.BindCatalogModelToStage(ctx, adminID, keyDir, "video_generate", videoModel.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bind disabled channel = %v", err)
	}
	published, err = store.ListPublishedCatalogModels(ctx)
	if err != nil || len(published) != 0 {
		t.Fatalf("published with disabled channel: %#v %v", published, err)
	}
	enabled := true
	enableChannel := disableChannel
	enableChannel.Enabled = &enabled
	if _, err = store.SaveModelChannel(ctx, adminID, keyDir, enableChannel); err != nil {
		t.Fatal(err)
	}
	published, err = store.ListPublishedCatalogModels(ctx)
	if err != nil || len(published) != 1 {
		t.Fatalf("re-enabled published: %#v %v", published, err)
	}

	if err = store.DeleteModelChannel(ctx, "not-admin", channel.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin delete channel = %v", err)
	}
	if err = store.DeleteModelChannel(ctx, adminID, channel.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("delete referenced channel = %v", err)
	}
	if err = store.DeleteCatalogModel(ctx, "not-admin", textModel.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin delete catalog = %v", err)
	}
	if err = store.DeleteCatalogModel(ctx, adminID, "missing-model"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing catalog = %v", err)
	}
	if err = store.DeleteCatalogModel(ctx, adminID, textModel.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteCatalogModel(ctx, adminID, videoModel.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteCatalogModel(ctx, adminID, imageModel.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteModelChannel(ctx, adminID, channel.ID); err != nil {
		t.Fatal(err)
	}
	if err = store.DeleteModelChannel(ctx, adminID, channel.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete channel = %v", err)
	}
	if err = store.DeleteModelChannel(ctx, adminID, secondChannel.ID); err != nil {
		t.Fatal(err)
	}

	if _, err = store.SaveCatalogModel(ctx, adminID, CatalogModelInput{}); err == nil {
		t.Fatal("empty catalog model accepted")
	}
}
