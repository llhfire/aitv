package oneclick

import "context"
import "encoding/json"

// ProviderRouter binds only server-selected stage names to explicit adapters.
// Registration is intentionally static; clients cannot select providers.
type ProviderRouter struct{ stages map[string]StageProvider }

func NewProviderRouter(stages map[string]StageProvider) (*ProviderRouter, error) {
	if len(stages) == 0 {
		return nil, ErrInvalid
	}
	copied := make(map[string]StageProvider, len(stages))
	for stage, provider := range stages {
		if !identity.MatchString(stage) || provider == nil {
			return nil, ErrInvalid
		}
		s, ok := provider.(interface{ Supports(string) bool })
		if !ok || !s.Supports(stage) {
			return nil, ErrInvalid
		}
		copied[stage] = provider
	}
	return &ProviderRouter{stages: copied}, nil
}
func (r *ProviderRouter) Supports(stage string) bool {
	if r == nil {
		return false
	}
	p, ok := r.stages[stage]
	if !ok {
		return false
	}
	s, ok := p.(interface{ Supports(string) bool })
	return ok && s.Supports(stage)
}
func (r *ProviderRouter) SupportsModel(stage, name string) bool {
	if !r.Supports(stage) {
		return false
	}
	if s, ok := r.stages[stage].(interface{ SupportsModel(string, string) bool }); ok {
		return s.SupportsModel(stage, name)
	}
	return true
}
func (r *ProviderRouter) SupportsInput(stage, name string, input json.RawMessage) bool {
	if !r.SupportsModel(stage, name) {
		return false
	}
	if p, ok := r.stages[stage].(interface {
		SupportsInput(string, string, json.RawMessage) bool
	}); ok {
		return p.SupportsInput(stage, name, input)
	}
	return true
}
func (r *ProviderRouter) Submit(ctx context.Context, req StageRequest) (string, error) {
	if !r.Supports(req.Model.Stage) {
		return "", ErrDefiniteFailure
	}
	return r.stages[req.Model.Stage].Submit(ctx, req)
}
func (r *ProviderRouter) Await(ctx context.Context, req StageRequest, id string) (string, error) {
	if !r.Supports(req.Model.Stage) {
		return "", ErrSubmissionUncertain
	}
	return r.stages[req.Model.Stage].Await(ctx, req, id)
}
