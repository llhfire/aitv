package main

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/modelregistry"
	"infinite-canvas/backend/internal/oneclick"
	"infinite-canvas/backend/internal/tosassets"
)

// setupOneClick builds the isolated runtime without contacting a model. Worker
// availability remains false until all stages are verified and priced.
func setupOneClick(db *gorm.DB, accounts *creativestudio.Store, objects *tosassets.Store, root, origin string) (*oneclick.Worker, http.Handler, *oneclick.Queue, error) {
	if db == nil || accounts == nil || objects == nil {
		return nil, nil, nil, errors.New("制作服务依赖未就绪")
	}
	queue, err := oneclick.New(db)
	if err != nil {
		return nil, nil, nil, err
	}
	assets := oneclick.TOSVideoAssets{Store: objects}
	openai, err := oneclick.NewOpenAIStages(db, objects)
	if err != nil {
		return nil, nil, nil, err
	}
	video, err := oneclick.NewSeedance(assets)
	if err != nil {
		return nil, nil, nil, err
	}
	voice, err := oneclick.NewQwenTTS(db, objects, "Cherry")
	if err != nil {
		return nil, nil, nil, err
	}
	lipSync, err := oneclick.NewMediaKitLipSync(assets)
	if err != nil {
		return nil, nil, nil, err
	}
	providers := map[string]oneclick.StageProvider{}
	for _, stage := range []string{"general_text", "drama_draft", "drama_review", "drama_rewrite", "skit_draft", "skit_review", "image_generate", "image_edit"} {
		providers[stage] = openai
	}
	providers["video_generate"] = video
	providers["video_edit"] = video
	providers["voice_generate"] = voice
	// This registers the protocol only. The queue still requires the operator's
	// verified stage configuration and price; no credentials are supplied here.
	providers["lip_sync"] = lipSync
	providers["mediakit"] = oneclick.NewMediaTools(assets)
	router, err := oneclick.NewProviderRouter(providers)
	if err != nil {
		return nil, nil, nil, err
	}
	var composer oneclick.CompositionPort
	temp := filepath.Join(root, "compose-temp")
	if err = os.Mkdir(temp, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, nil, nil, err
	}
	if c, err := oneclick.NewTOSComposer(objects, temp); err == nil {
		composer = c
	}
	budget, err := oneclick.NewBudgetService(queue, assets)
	if err != nil {
		return nil, nil, nil, err
	}
	resolver := modelregistry.Resolver{Store: accounts, KeyDir: filepath.Join(root, "model-keys")}
	detector, err := oneclick.NewQwenEditHitDetector(resolver, objects)
	if err != nil {
		return nil, nil, nil, err
	}
	hitPlanner, err := oneclick.NewCachedEditHitPlanner(db, detector)
	if err != nil {
		return nil, nil, nil, err
	}
	budget.EditPlanner = hitPlanner
	executor := &oneclick.Executor{Queue: queue, Models: resolver, Assets: assets, Credits: accounts, Prices: modelregistry.Prices{Store: accounts}, Provider: router, Composer: composer, Budget: budget, EditPlanner: hitPlanner, EditReviewer: detector}
	worker := &oneclick.Worker{Executor: executor}
	auth := func(r *http.Request) (string, error) {
		account, err := accounts.AuthenticateRequest(r)
		if err != nil {
			return "", err
		}
		return account.ID, nil
	}
	handler, err := oneclick.HTTPHandler(queue, auth, assets, origin, budget, worker.Available, worker.CheckQuote)
	if err != nil {
		return nil, nil, nil, err
	}
	return worker, handler, queue, nil
}
