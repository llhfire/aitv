package oneclick

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Revision never accepts a client-provided prompt, source or arbitrary media.
// A version must already belong to this owner's exact job and shot.
type replicaRevision struct {
	ApprovedImages []string `json:"approvedImages,omitempty"`
	Step           string   `json:"replicaStep"`
	Expected       string   `json:"expectedResourceId"`
	Version        string   `json:"version"`
	MaxCredits     *int64   `json:"maxCredits"`
}
type replicaAsset struct {
	CaptionedResourceID string   `json:"captionedResourceId,omitempty"`
	Step                string   `json:"step"`
	Resource            string   `json:"resourceId"`
	Versions            []string `json:"versions"`
	RedoTotal           *int64   `json:"redoTotal,omitempty"`
	RestoreTotal        *int64   `json:"restoreTotal,omitempty"`
}

func readReplicaRevision(body io.Reader) (*replicaRevision, error) {
	data, err := io.ReadAll(io.LimitReader(body, 8193))
	if err != nil || len(data) > 8192 {
		return nil, ErrInvalid
	}
	var v replicaRevision
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if dec.Decode(&v) != nil || dec.Decode(new(any)) != io.EOF || v.MaxCredits == nil || *v.MaxCredits < 0 || *v.MaxCredits > maxBudget {
		return nil, ErrInvalid
	}
	if v.ApprovedImages != nil {
		if v.Step != "" || len(v.ApprovedImages) == 0 || len(v.ApprovedImages) > 3*maxLongSegments {
			return nil, ErrInvalid
		}
		for _, id := range v.ApprovedImages {
			if !identity.MatchString(id) {
				return nil, ErrInvalid
			}
		}
	}
	if v.Step == "" {
		if v.Expected != "" || v.Version != "" {
			return nil, ErrInvalid
		}
	} else if v.Expected != "" && !identity.MatchString(v.Expected) || v.Expected == v.Version || v.Version != "" && !identity.MatchString(v.Version) {
		return nil, ErrInvalid
	}
	return &v, nil
}

const priorPrefix = "prior-"

func dependentVideo(name string) string {
	if suffix, ok := strings.CutPrefix(name, "replica-image-"); ok {
		return "replica-video-" + strings.SplitN(suffix, "-k", 2)[0]
	}
	return ""
}
func replicaMediaStep(name string) bool {
	return strings.HasPrefix(name, "replica-image-") || strings.HasPrefix(name, "replica-video-")
}

// Resolve from the step journal rather than mutable request fields. Archives
// keep the original paid reservation, model and external receipt intact.
func changeReplicaTake(tx *gorm.DB, j *Job, p videoPlan, r *replicaRevision) error {
	found := false
	for _, line := range p.Lines {
		if line.name == r.Step && replicaMediaStep(line.name) {
			found = true
			break
		}
	}
	if !found {
		return ErrInvalid
	}
	scope := func() *gorm.DB {
		return tx.Model(&Step{}).Where("owner=? AND job_id=? AND status=?", j.Owner, j.ID, "ready")
	}
	if r.Expected == "" {
		// A prior take remains recoverable when its replacement failed or
		// was never submitted because its new scene image did not pass.
		var count int64
		if r.Version == "" || scope().Where("name=?", r.Step).Count(&count).Error != nil || count != 0 {
			return ErrConflict
		}
		if err := tx.Where("owner=? AND job_id=? AND name=? AND status=?", j.Owner, j.ID, r.Step, "failed").Delete(&Step{}).Error; err != nil {
			return err
		}
	} else {
		var old Step
		if err := scope().Where("name=? AND resource_id=?", r.Step, r.Expected).Take(&old).Error; err != nil {
			return ErrConflict
		}
	}
	var restored Step
	if r.Version != "" {
		if err := scope().Where("name LIKE ? AND resource_id=?", priorPrefix+r.Step+"-%", r.Version).Take(&restored).Error; err != nil || !replicaPrior(restored.Name, r.Step) {
			return ErrConflict
		}
	}
	rename := func(name, to string, required bool) error {
		res := scope().Where("name=?", name).UpdateColumn("name", to)
		if res.Error != nil {
			return res.Error
		}
		if required && res.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	}
	suffix := "-" + uuid.NewString()
	if err := rename(r.Step, priorPrefix+r.Step+suffix, r.Expected != ""); err != nil {
		return err
	}
	if next := dependentVideo(r.Step); next != "" {
		if err := rename(next, priorPrefix+next+suffix, false); err != nil {
			return err
		}
	}
	if r.Version != "" {
		return rename(restored.Name, r.Step, true)
	}
	return nil
}

func (s *BudgetService) replicaAssets(ctx context.Context, job *Job, shots []ReplicaShot) ([]replicaAsset, error) {
	var plan videoPlan
	if len(shots) == 0 {
		return nil, nil
	}
	if err := plan.useReplicaTimeline(shots, shots[len(shots)-1].EndFrame); err != nil {
		return nil, err
	}
	db := s.queue.db.WithContext(ctx)
	if !db.Migrator().HasTable(&Step{}) {
		return []replicaAsset{}, nil
	}
	var steps []Step
	if err := db.Where("owner=? AND job_id=?", job.Owner, job.ID).Order("created_at DESC").Find(&steps).Error; err != nil {
		return nil, err
	}
	ready := map[string]string{}
	canEdit := job.Status == "failed"
	for _, step := range steps {
		switch step.Status {
		case "ready":
			ready[step.Name] = step.ResourceID
		case "failed":
		default:
			canEdit = false
		}
	}
	var prices map[string]int64
	if canEdit {
		var open int64
		if err := db.Model(&BudgetQuote{}).Where("owner=? AND job_id=? AND status=?", job.Owner, job.ID, "reserved").Count(&open).Error; err != nil {
			return nil, err
		}
		if open == 0 {
			lines, _, err := buildBudgetLines(db, job.Kind, []byte(job.Input), plan.Lines, "")
			if err == nil {
				prices = map[string]int64{}
				for _, l := range lines {
					prices[l.Name] = l.Price
				}
			}
		}
	}
	captioned := map[string]string{}
	if db.Migrator().HasTable(&HistoryRecord{}) {
		var rows []HistoryRecord
		if err := db.Where("owner=? AND job_id=? AND status=?", job.Owner, job.ID, captionRestored).Order("created_at ASC").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			var c captionBinding
			if json.Unmarshal([]byte(row.Message), &c) == nil && identity.MatchString(c.Output) && identity.MatchString(c.Raw) {
				captioned[c.Raw] = c.Output
			}
		}
	}
	out := []replicaAsset{}
	for _, l := range plan.Lines {
		name := l.name
		if !replicaMediaStep(name) {
			continue
		}
		asset := replicaAsset{CaptionedResourceID: captioned[ready[name]], Step: name, Resource: ready[name], Versions: []string{}}
		seen := map[string]bool{ready[name]: true}
		for _, step := range steps {
			if step.Status == "ready" && replicaPrior(step.Name, name) && !seen[step.ResourceID] && identity.MatchString(step.ResourceID) {
				asset.Versions = append(asset.Versions, step.ResourceID)
				seen[step.ResourceID] = true
			}
		}
		if asset.Resource == "" && len(asset.Versions) == 0 {
			continue
		}
		if prices != nil {
			var base int64
			for _, line := range plan.Lines {
				_, done := ready[line.name]
				if line.name != name && (!done || line.name == dependentVideo(name)) {
					base += prices[line.name]
				}
			}
			if asset.Resource != "" {
				redo := base + prices[name]
				asset.RedoTotal = &redo
			}
			if len(asset.Versions) > 0 {
				asset.RestoreTotal = &base
			}
		}
		out = append(out, asset)
	}
	return out, nil
}

func replicaPrior(key, name string) bool {
	suffix, ok := strings.CutPrefix(key, priorPrefix+name+"-")
	return ok && uuid.Validate(suffix) == nil && len(suffix) == 36
}

const captionRestored = "caption_restored"

type captionBinding struct {
	Raw, Output string
	BarsOnly    bool `json:",omitempty"`
}

func (e *Executor) restoreReplicaCandidate(ctx context.Context, job *Job, sh ReplicaShot, source, raw string, barsOnly bool) (string, error) {
	id, err := e.Composer.(replicaEnhancedMedia).RestoreReplicaCaptions(ctx, job.Owner, job.ID, source, raw, sh.EndFrame-sh.StartFrame)
	if err != nil || id == raw || !identity.MatchString(id) || e.Assets.VerifyOwned(ctx, job.Owner, []string{id}) != nil {
		return "", replicaFail("字幕或黑边回填失败，已保留生成原稿")
	}
	b, _ := json.Marshal(captionBinding{Raw: raw, Output: id, BarsOnly: barsOnly})
	if e.logReview(ctx, job, sh.Index-1, captionRestored, string(b)) != nil {
		return "", ErrSubmissionUncertain
	}
	return id, nil
}
