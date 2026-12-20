// creative-stage-model saves and verifies one stage model in an isolated preview.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

func run(root, stage, model, endpoint, keyEnv string, verify bool, taskTypeConstraints *bool, videoProtocol *string) error {
	if !filepath.IsAbs(root) || stage == "" || model == "" || endpoint == "" || keyEnv == "" {
		return errors.New("参数不完整")
	}
	root = filepath.Clean(root)
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("隔离目录无效")
	}
	marker, err := os.ReadFile(filepath.Join(root, ".creative-preview-only"))
	if err != nil || string(marker) != "creative-preview-v1\n" {
		return errors.New("缺少独立预览标记")
	}
	accountPath := filepath.Join(root, "accounts.sqlite")
	if info, err = os.Lstat(accountPath); err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("独立账号数据库不存在")
	}
	secret := os.Getenv(keyEnv)
	if secret == "" {
		return errors.New("密钥环境变量未设置")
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
	if err = db.Where("role = ? AND disabled = ?", "admin", false).Order("created_at ASC, id ASC").Take(&admin).Error; err != nil {
		return errors.New("管理员账号不存在")
	}
	ctx, keyDir := context.Background(), filepath.Join(root, "model-keys")
	if err = store.SaveStageModel(ctx, admin.ID, keyDir, creativestudio.StageInput{Stage: stage, Model: model, Endpoint: endpoint, Key: secret, TaskTypeConstraints: taskTypeConstraints, VideoProtocol: videoProtocol}); err != nil {
		return fmt.Errorf("保存阶段模型失败: %w", err)
	}
	if verify {
		if err = store.VerifyStageModel(ctx, admin.ID, keyDir, stage, creativestudio.HTTPModelVerifier{}); err != nil {
			return fmt.Errorf("验证阶段模型失败: %w", err)
		}
	}
	fmt.Printf("阶段=%s 模型=%s 已保存并%s\n", stage, model, map[bool]string{true: "验证", false: "待验证"}[verify])
	return nil
}

func main() {
	root := flag.String("root", "", "isolated preview root")
	stage := flag.String("stage", "", "stage id")
	model := flag.String("model", "", "model id")
	endpoint := flag.String("endpoint", "", "model endpoint")
	keyEnv := flag.String("key-env", "", "env var holding model key")
	verify := flag.Bool("verify", true, "verify after saving")
	taskTypeConstraints := flag.Bool("task-type-constraints", false, "declare explicit Seedance task-type constraints for this stage binding")
	videoProtocol := flag.String("video-protocol", "", "declare optional video protocol for video_generate/video_edit (empty clears; e.g. sub2api)")
	flag.Parse()
	var constraints *bool
	var protocol *string
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "task-type-constraints":
			constraints = taskTypeConstraints
		case "video-protocol":
			protocol = videoProtocol
		}
	})
	if err := run(*root, *stage, *model, *endpoint, *keyEnv, *verify, constraints, protocol); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
