package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/modelregistry"
	"infinite-canvas/backend/internal/oneclick"
	"infinite-canvas/backend/internal/referencestorage"
	"infinite-canvas/backend/internal/tosassets"
)

// buildWorker assembles the same verified stage providers and owner-scoped
// storage used by the isolated preview, without mounting any HTTP routes.
func buildWorker(db *gorm.DB, tosConfig referencestorage.Config, workDir, keyDir string) (*oneclick.Worker, error) {
	if db == nil {
		return nil, errors.New("数据库连接未就绪")
	}
	if err := tosConfig.Validate(); err != nil {
		return nil, errors.New("TOS 配置无效")
	}
	if err := ensureWorkRoot(workDir); err != nil {
		return nil, err
	}
	mediaTemp := filepath.Join(filepath.Clean(workDir), "media-worker-temp")
	composeTemp := filepath.Join(filepath.Clean(workDir), "compose-temp")
	for _, dir := range []string{mediaTemp, composeTemp} {
		if err := ensurePrivateDir(dir); err != nil {
			return nil, err
		}
	}
	objects, err := tosassets.New(db, tosassets.TOSBackend{Config: tosConfig}, mediaTemp)
	if err != nil {
		return nil, fmt.Errorf("素材存储初始化失败：%s", sanitizeMessage(err.Error()))
	}
	accounts := creativestudio.NewStore(db)
	if err := accounts.Migrate(); err != nil {
		return nil, fmt.Errorf("账号与模型配置表初始化失败：%s", sanitizeMessage(err.Error()))
	}
	queue, err := oneclick.New(db)
	if err != nil {
		return nil, fmt.Errorf("制作队列初始化失败：%s", sanitizeMessage(err.Error()))
	}
	assets := oneclick.TOSVideoAssets{Store: objects}
	openai, err := oneclick.NewOpenAIStages(db, objects)
	if err != nil {
		return nil, fmt.Errorf("文字与图像阶段初始化失败：%s", sanitizeMessage(err.Error()))
	}
	video, err := oneclick.NewSeedance(assets)
	if err != nil {
		return nil, fmt.Errorf("视频阶段初始化失败：%s", sanitizeMessage(err.Error()))
	}
	voice, err := oneclick.NewQwenTTS(db, objects, "Cherry")
	if err != nil {
		return nil, fmt.Errorf("语音阶段初始化失败：%s", sanitizeMessage(err.Error()))
	}
	lipSync, err := oneclick.NewMediaKitLipSync(assets)
	if err != nil {
		return nil, fmt.Errorf("口型同步阶段初始化失败：%s", sanitizeMessage(err.Error()))
	}
	providers := map[string]oneclick.StageProvider{}
	for _, stage := range []string{"general_text", "drama_draft", "drama_review", "drama_rewrite", "skit_draft", "skit_review", "image_generate", "image_edit"} {
		providers[stage] = openai
	}
	providers["video_generate"] = video
	providers["video_edit"] = video
	providers["voice_generate"] = voice
	providers["lip_sync"] = lipSync
	providers["mediakit"] = oneclick.NewMediaTools(assets)
	router, err := oneclick.NewProviderRouter(providers)
	if err != nil {
		return nil, fmt.Errorf("阶段协议路由初始化失败：%s", sanitizeMessage(err.Error()))
	}
	var composer oneclick.CompositionPort
	if candidate, composeErr := oneclick.NewTOSComposer(objects, composeTemp); composeErr == nil {
		composer = candidate
	}
	budget, err := oneclick.NewBudgetService(queue, assets)
	if err != nil {
		return nil, fmt.Errorf("预算服务初始化失败：%s", sanitizeMessage(err.Error()))
	}
	resolver := modelregistry.Resolver{Store: accounts, KeyDir: keyDir}
	detector, err := oneclick.NewQwenEditHitDetector(resolver, objects)
	if err != nil {
		return nil, fmt.Errorf("画面分析检测器初始化失败：%s", sanitizeMessage(err.Error()))
	}
	hitPlanner, err := oneclick.NewCachedEditHitPlanner(db, detector)
	if err != nil {
		return nil, fmt.Errorf("画面分析计划初始化失败：%s", sanitizeMessage(err.Error()))
	}
	budget.EditPlanner = hitPlanner
	executor := &oneclick.Executor{
		Queue:       queue,
		Models:      resolver,
		Assets:      assets,
		Credits:     accounts,
		Prices:      modelregistry.Prices{Store: accounts},
		Provider:    router,
		Composer:    composer,
		Budget:      budget,
		EditPlanner: hitPlanner,
	}
	return &oneclick.Worker{Executor: executor}, nil
}

func ensureWorkRoot(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("工作目录必须为绝对路径")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errors.New("工作目录不可用")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("工作目录无效")
	}
	return nil
}

func ensurePrivateDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("媒体临时目录必须为绝对路径")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errors.New("媒体临时目录不可创建")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("媒体临时目录无效")
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, 0o700); err != nil {
			return errors.New("媒体临时目录权限不安全")
		}
		info, err = os.Lstat(dir)
		if err != nil || info.Mode().Perm()&0o077 != 0 {
			return errors.New("媒体临时目录权限不安全")
		}
	}
	return nil
}
