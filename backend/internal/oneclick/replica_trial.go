package oneclick

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// The product photo occupies the first reference slot. Freeze the additional
// scene images only on new quotes, never when replaying an existing job.
const replicaEditTargets = min(2, maxEditImageRefs-1)

// Selection is against the owner's frozen source plan, never client timecodes.
type trialSelection struct {
	Index     int    `json:"index"`
	Keyframes int    `json:"keyframes"`
	Mode      string `json:"mode"`
	Note      string `json:"note"`
	Captions  bool   `json:"captions"`
}

// A quote is only a source of frozen frame ranges. Reading it never confirms,
// reserves or extends it. A trial must receive its own quote and confirmation.
func (s *BudgetService) trialSource(ctx context.Context, owner string, jobID, quoteID json.RawMessage) (string, string, error) {
	if (jobID == nil) == (quoteID == nil) || !identity.MatchString(owner) {
		return "", "", ErrInvalid
	}
	raw := jobID
	if quoteID != nil {
		raw = quoteID
	}
	var id string
	if json.Unmarshal(raw, &id) != nil || !identity.MatchString(id) {
		return "", "", ErrInvalid
	}
	if jobID != nil {
		parent, err := s.queue.Get(ctx, owner, id)
		if err != nil || parent.Kind != "ad-reference" || parent.Mode != "replica" {
			return "", "", ErrInvalid
		}
		return parent.ID, parent.Input, nil
	}
	var offer BudgetQuote
	err := s.queue.db.WithContext(ctx).
		Where("id = ? AND owner = ? AND kind = ? AND status = ?", id, owner, "ad-reference", "offered").
		Take(&offer).Error
	if err != nil || offer.JobID != "" || !s.queue.now().Before(offer.ExpiresAt) {
		return "", "", ErrInvalid
	}
	return offer.ID, offer.Input, nil
}

func (s *BudgetService) trialInput(ctx context.Context, owner string, input json.RawMessage) (map[string]json.RawMessage, error) {
	var req struct {
		ReferenceMode string `json:"referenceMode"`
		Trial         struct {
			SourceJobID   json.RawMessage  `json:"sourceJobId"`
			SourceQuoteID json.RawMessage  `json:"sourceQuoteId"`
			Shots         []trialSelection `json:"shots"`
		} `json:"replicaTrial"`
	}
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || req.ReferenceMode != "replica" || len(req.Trial.Shots) < 1 || len(req.Trial.Shots) > 3 {
		return nil, ErrInvalid
	}
	parentID, frozen, err := s.trialSource(ctx, owner, req.Trial.SourceJobID, req.Trial.SourceQuoteID)
	if err != nil {
		return nil, err
	}
	var in replicaInput
	if json.Unmarshal([]byte(frozen), &in) != nil || in.Parent != "" || in.ReferenceMode != "replica" || len(in.Shots) == 0 {
		return nil, ErrInvalid
	}
	var source videoPlan
	if source.useReplicaTimeline(in.Shots, in.Shots[len(in.Shots)-1].EndFrame) != nil {
		return nil, ErrInvalid
	}
	byIndex := map[int]trialSelection{}
	for _, t := range req.Trial.Shots {
		if t.Index < 1 || byIndex[t.Index].Index != 0 || (t.Mode == "edit" && t.Keyframes != 0) || !validReplicaSettings(t.Mode, t.Keyframes, t.Note) {
			return nil, ErrInvalid
		}
		if t.Mode == "edit" {
			t.Keyframes = replicaEditTargets
		}
		byIndex[t.Index] = t
	}
	var selected []ReplicaShot
	index := 0
	for _, orig := range in.Shots {
		if orig.SourceIndex != 0 {
			return nil, ErrInvalid
		}
		t, ok := byIndex[orig.Index]
		if !ok {
			if n := len(selected); n > 0 && selected[n-1].Kind == "pass" {
				selected[n-1].EndFrame = orig.EndFrame
			} else {
				selected = append(selected, ReplicaShot{EditWindow: orig.EditWindow, Kind: "pass"})
			}
			continue
		}
		if orig.Kind != "video" {
			return nil, ErrInvalid
		}
		delete(byIndex, orig.Index)
		index++
		selected = append(selected, ReplicaShot{EditWindow: orig.EditWindow, Kind: "video", Seconds: orig.Seconds, Index: index, SourceIndex: orig.Index, Mode: t.Mode, Keyframes: t.Keyframes, Note: strings.TrimSpace(t.Note), Captions: t.Captions})
	}
	if len(byIndex) > 0 {
		return nil, ErrInvalid
	}
	in.Parent, in.Shots, in.Enhanced = parentID, selected, true
	b, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	err = json.Unmarshal(b, &raw)
	return raw, err
}

func validReplicaSettings(mode string, n int, note string) bool {
	return len(note) <= 1500 && !strings.Contains(note, "://") && ((mode == "edit" && n >= 0 && n <= replicaEditTargets) || (mode == "reference" && (n == 2 || n == 3)))
}

func (s ReplicaShot) imageCount() int {
	if s.Mode == "edit" {
		return s.Keyframes
	}
	return max(1, s.Keyframes)
}
func (s ReplicaShot) videoStage() string {
	if s.Mode == "edit" {
		return "video_edit"
	}
	return "video_generate"
}
func (p videoPlan) generatedShot(i int) ReplicaShot {
	for _, shot := range p.ReplicaShots {
		if shot.Index == i+1 {
			return shot
		}
	}
	return ReplicaShot{}
}
func replicaImageName(i, k int) string {
	name := fmt.Sprintf("replica-image-%02d", i+1)
	if k > 0 {
		name += fmt.Sprintf("-k%02d", k+1)
	}
	return name
}
func (s ReplicaShot) productionLines() []plannedLine {
	lines := []plannedLine{{fmt.Sprintf("replica-prompt-%02d", s.Index), "general_text"}}
	for k := 0; k < s.imageCount(); k++ {
		lines = append(lines, plannedLine{replicaImageName(s.Index-1, k), "image_edit"})
	}
	if s.Seconds > 0 {
		lines = append(lines, plannedLine{fmt.Sprintf("replica-video-%02d", s.Index), s.videoStage()})
	}
	return lines
}

func validReplicaRefs(r StageRequest) bool {
	if len(r.References) < 2 || len(r.References) > 5 || r.SourceVideo == "" || r.SourceVideo != r.References[0] {
		return false
	}
	var input replicaInput
	if json.Unmarshal(r.Input, &input) != nil || len(input.ProductRefs) != 1 || input.ProductRefs[0] != r.References[1] || input.ReferenceVideo == r.SourceVideo {
		return false
	}
	if len(input.Shots) == 0 {
		return r.Model.Stage == "video_generate" && len(r.References) == 3
	}
	for _, shot := range input.Shots {
		name := fmt.Sprintf("replica-video-%02d", shot.Index)
		if shot.Kind == "video" && (r.Step == name || strings.HasPrefix(r.Step, name+"-")) {
			duration := shot.Seconds
			if shot.Mode == "edit" {
				if !validReplicaSettings(shot.Mode, shot.Keyframes, shot.Note) {
					return false
				}
				duration = -1 // prepareVideoStage normalizes all edit requests.
			}
			if r.Model.Stage != shot.videoStage() || len(r.References) != 2+shot.imageCount() || r.Duration != duration {
				return false
			}
			seen := map[string]bool{}
			for _, id := range r.References {
				if !identity.MatchString(id) || seen[id] {
					return false
				}
				seen[id] = true
			}
			return true
		}
	}
	return false
}
