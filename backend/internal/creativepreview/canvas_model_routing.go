package creativepreview

import (
	"context"
	"errors"
	"strings"

	"infinite-canvas/backend/internal/creativestudio"
)

func (s *Server) resolveCanvasStage(ctx context.Context, stage string) (creativestudio.RuntimeModel, error) {
	if s == nil || s.store == nil {
		return creativestudio.RuntimeModel{}, errors.New("模型尚未配置或未验证")
	}
	resolved, err := s.store.ResolveStageModel(ctx, s.modelKeyDir, stage)
	if err != nil || strings.TrimSpace(resolved.Model) == "" || strings.TrimSpace(resolved.Endpoint) == "" || resolved.Secret == "" {
		return creativestudio.RuntimeModel{}, errors.New("模型尚未配置或未验证")
	}
	return resolved, nil
}
func (s *Server) resolveCanvasTextModel(ctx context.Context, requested string) (creativestudio.RuntimeModel, error) {
	if s == nil || s.store == nil {
		return creativestudio.RuntimeModel{}, errors.New("模型尚未配置或未验证")
	}
	try := func(stages []string, matchModel bool) (creativestudio.RuntimeModel, bool) {
		for _, stage := range stages {
			if resolved, err := s.resolveCanvasStage(ctx, stage); err == nil && (!matchModel || resolved.Model == requested) {
				return resolved, true
			}
		}
		return creativestudio.RuntimeModel{}, false
	}
	if requested != "" {
		if resolved, err := s.store.ResolveCatalogTextModel(ctx, s.modelKeyDir, requested); err == nil {
			return resolved, nil
		} else if !errors.Is(err, creativestudio.ErrNotFound) {
			return creativestudio.RuntimeModel{}, errors.New("所选模型不可用")
		}
		if resolved, ok := try(canvasTextStageOrder, true); ok {
			return resolved, nil
		}
		return creativestudio.RuntimeModel{}, errors.New("所选模型不可用")
	}
	if resolved, ok := try(canvasTextFallback, false); ok {
		return resolved, nil
	}
	return creativestudio.RuntimeModel{}, errors.New("模型尚未配置或未验证")
}
