// creative-model-import stages an existing BeefTV video model in an isolated
// preview; it never sends credentials to the browser or enables an unverified model.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
	"infinite-canvas/backend/internal/localcrypto"
	"os"
	"path/filepath"
	"strings"
)

func run(root, source string) error {
	if !filepath.IsAbs(root) || !filepath.IsAbs(source) {
		return errors.New("路径必须为绝对路径")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0077 != 0 {
		return errors.New("预览目录无效")
	}
	marker, err := os.ReadFile(filepath.Join(root, ".creative-preview-only"))
	if err != nil || string(marker) != "creative-preview-v1\n" {
		return errors.New("缺少独立预览标记")
	}
	b, err := os.ReadFile(filepath.Join(source, "local-model-config.json"))
	if err != nil {
		return errors.New("旧模型配置不可读取")
	}
	var e struct {
		EncryptedConfig string `json:"encryptedConfig"`
	}
	if json.Unmarshal(b, &e) != nil {
		return errors.New("旧模型配置无效")
	}
	plain, err := localcrypto.Decrypt(source, e.EncryptedConfig)
	if err != nil {
		return errors.New("旧模型配置无法解密")
	}
	var config struct {
		Config struct {
			Channels []struct {
				ID, BaseURL, APIKey string
				Enabled             bool
			}
		}
	}
	if json.Unmarshal([]byte(plain), &config) != nil {
		return errors.New("旧模型配置无效")
	}
	type channelConfig struct{ endpoint, key string }
	channels := map[string]channelConfig{}
	for _, channel := range config.Config.Channels {
		if channel.Enabled && channel.APIKey != "" {
			switch channel.ID {
			case "research-sub2api-video", "research-sub2api-image", "research-qwen4", "research-deepseek":
				channels[channel.ID] = channelConfig{endpoint: strings.TrimRight(channel.BaseURL, "/"), key: channel.APIKey}
			}
		}
	}
	if channels["research-sub2api-video"].endpoint == "" {
		return errors.New("旧视频模型未配置")
	}
	accountPath := filepath.Join(root, "accounts.sqlite")
	info, err = os.Lstat(accountPath)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("独立账号数据库不存在")
	}
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: accountPath})
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	store := creativestudio.NewStore(db)
	if err = store.Migrate(); err != nil {
		return err
	}
	var admin creativestudio.Account
	if err = db.Where("username = ? AND role = ? AND disabled = ?", "admin@admin.com", "admin", false).Take(&admin).Error; err != nil {
		return errors.New("管理员账号不存在")
	}
	stages, err := store.ListStageModels(context.Background(), admin.ID)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for _, stage := range stages {
		existing[stage.Stage] = stage.Model != ""
	}
	plans := []struct{ stage, channel, model string }{
		{"video_generate", "research-sub2api-video", "doubao-seedance-2-5-flash"},
		{"video_edit", "research-sub2api-video", "doubao-seedance-2-5-flash"},
		{"image_generate", "research-sub2api-image", "doubao-seedream-5-0-pro"}, {"image_edit", "research-sub2api-image", "doubao-seedream-5-0-pro"},
		{"drama_draft", "research-qwen4", "qwen4-max"}, {"drama_rewrite", "research-qwen4", "qwen4-max"},
		{"voice_generate", "research-qwen4", "qwen3-tts-flash"},
		{"skit_review", "research-qwen4", "qwen4-max"}, {"general_text", "research-qwen4", "qwen4-max"},
		{"drama_review", "research-deepseek", "deepseek-v4-pro"}, {"skit_draft", "research-deepseek", "deepseek-v4-pro"},
	}
	added := 0
	for _, plan := range plans {
		if existing[plan.stage] {
			continue
		}
		channel, ok := channels[plan.channel]
		if !ok || channel.endpoint == "" {
			continue
		}
		if plan.channel == "research-sub2api-video" {
			// Video task creation uses /api/v3; /v1 is only the catalog path.
			channel.endpoint = strings.TrimSuffix(channel.endpoint, "/v1")
			if !strings.HasSuffix(channel.endpoint, "/api/v3") {
				channel.endpoint += "/api/v3"
			}
		}
		if err = store.SaveStageModel(context.Background(), admin.ID, filepath.Join(root, "model-keys"), creativestudio.StageInput{Stage: plan.stage, Model: plan.model, Endpoint: channel.endpoint, Key: channel.key}); err != nil {
			return errors.New("模型暂存失败")
		}
		added++
	}
	fmt.Printf("模型阶段新增=%d；已有配置未覆盖，公网验证前保持停用\n", added)
	return nil
}
func main() {
	root := flag.String("root", "", "isolated preview root")
	source := flag.String("beeftv-config", "", "existing encrypted BeefTV configuration directory")
	flag.Parse()
	if err := run(*root, *source); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
