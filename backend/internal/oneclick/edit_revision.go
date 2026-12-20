package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

const revisionStage = "reference-revision"

func readRevision(body io.Reader) (*editLayers, error) {
	raw, err := io.ReadAll(io.LimitReader(body, 1025))
	if err != nil || len(raw) > 1024 {
		return nil, ErrInvalid
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var layers editLayers
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if dec.Decode(&layers) != nil || dec.Decode(new(any)) != io.EOF || !identity.MatchString(layers.Mask) || !identity.MatchString(layers.Correction) {
		return nil, ErrInvalid
	}
	return &layers, nil
}

// Preserve the frozen generation input. Only the two owner-scoped compositing
// layers can be replaced, and the original quote remains an audit record.
func (s *BudgetService) revisionInput(ctx context.Context, job *Job, layers *editLayers) (string, error) {
	if layers == nil {
		return job.Input, nil
	}
	if !strings.HasPrefix(job.Stage, "reference-review-") {
		return "", ErrConflict
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal([]byte(job.Input), &raw) != nil || raw == nil {
		return "", ErrInvalid
	}
	if !identity.MatchString(layers.Mask) || !identity.MatchString(layers.Correction) || s.assets.VerifyOwned(ctx, job.Owner, []string{layers.Mask, layers.Correction}) != nil {
		return "", ErrInvalid
	}
	raw["editMask"], _ = json.Marshal(layers.Mask)
	raw["editCorrection"], _ = json.Marshal(layers.Correction)
	data, err := json.Marshal(raw)
	if err != nil || len(data) > 1<<20 {
		return "", ErrInvalid
	}
	if string(data) == job.Input {
		return "", ErrConflict
	}
	return string(data), nil
}

func applyRevision(current *Job, input string, plan videoPlan, missing []plannedLine, total int64, updates map[string]any) error {
	if !plan.HitMode || total != 0 || len(missing) != 1 || missing[0].name != "reference-merge" || missing[0].stage != "local_compose" {
		return ErrConflict
	}
	current.Stage = revisionStage
	current.Input = input
	current.InputHash = fmt.Sprintf("%x", sha256.Sum256([]byte(input)))
	updates["stage"], updates["input"], updates["input_hash"] = current.Stage, current.Input, current.InputHash
	return nil
}
