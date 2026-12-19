// Package modelregistry adapts verified server-side stage configuration to jobs.
package modelregistry

import (
	"context"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/oneclick"
)

type Resolver struct {
	Store  *creativestudio.Store
	KeyDir string
}

func (r Resolver) Resolve(ctx context.Context, stage string) (oneclick.ResolvedModel, error) {
	if r.Store == nil {
		return oneclick.ResolvedModel{}, creativestudio.ErrModelUnverified
	}
	model, err := r.Store.ResolveStageModel(ctx, r.KeyDir, stage)
	if err != nil {
		return oneclick.ResolvedModel{}, err
	}
	return oneclick.ResolvedModel{Stage: model.Stage, Model: model.Model, Version: model.Version, Endpoint: model.Endpoint, Secret: model.Secret, TaskTypeConstraints: model.TaskTypeConstraints, VideoProtocol: model.VideoProtocol}, nil
}

var _ oneclick.ModelResolver = Resolver{}

type Prices struct{ Store *creativestudio.Store }

func (p Prices) Price(ctx context.Context, stage string) (int64, error) {
	if p.Store == nil {
		return 0, creativestudio.ErrInvalid
	}
	return p.Store.StagePrice(ctx, stage)
}

var _ oneclick.PricePort = Prices{}
