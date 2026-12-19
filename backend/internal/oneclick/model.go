package oneclick

import "context"

// ResolvedModel is transient process memory only. Callers must not serialize or
// persist Secret; historical tasks should retain only Stage, Model and Version.
type ResolvedModel struct {
	Stage               string `json:"stage"`
	Model               string `json:"model"`
	Version             int64  `json:"version"`
	Endpoint            string `json:"-"`
	Secret              string `json:"-"`
	TaskTypeConstraints bool   `json:"-"`
	VideoProtocol       string `json:"-"`
}

type ModelResolver interface {
	Resolve(context.Context, string) (ResolvedModel, error)
}
