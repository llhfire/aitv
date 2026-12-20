package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"strconv"
)

func validDrama(script DramaScript, operation, target string) bool {
	if len(script.Characters) > 12 || len(script.Segments) == 0 || len(script.Segments) > 24 {
		return false
	}
	keys := map[string]bool{}
	for _, person := range script.Characters {
		if !identity.MatchString(person.Key) || len(person.Key) > 48 || keys[person.Key] {
			return false
		}
		keys[person.Key] = true
	}
	for _, segment := range script.Segments {
		for _, key := range segment.Cast {
			if !keys[key] {
				return false
			}
		}
	}
	switch operation {
	case "", "all", "assets", "scene", "compose":
		return true
	case "character":
		return keys[target]
	case "shot":
		index, err := strconv.Atoi(target)
		return err == nil && index >= 0 && index < len(script.Segments)
	default:
		return false
	}
}
func (e *Executor) compose(ctx context.Context, job *Job, shots []string, ratio string) (string, error) {
	var old Step
	err := e.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND name = ?", job.ID, job.Owner, "compose").Take(&old).Error
	if err == nil {
		if old.Status == "ready" {
			if err = e.Assets.VerifyOwned(ctx, job.Owner, []string{old.ResourceID}); err != nil {
				return "", ErrSubmissionUncertain
			}
			if old.Amount > 0 || e.Budget != nil {
				if err = e.commitStep(ctx, job, "compose"); err != nil {
					return "", ErrSubmissionUncertain
				}
			}
			return old.ResourceID, nil
		}
		return "", ErrSubmissionUncertain
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	var amount int64
	var priceErr error
	if e.Budget != nil {
		_, line, err := e.budgetStep(ctx, job, "compose", "local_compose", ResolvedModel{})
		if err != nil {
			return "", ErrSubmissionUncertain
		}
		amount = line.Price
	} else {
		amount, priceErr = e.Prices.Price(ctx, "local_compose")
	}
	if priceErr != nil || amount < 0 {
		return "", ErrDefiniteFailure
	}
	sum := sha256.Sum256([]byte(job.ID + ":compose"))
	reservationID := hex.EncodeToString(sum[:])
	if _, err = e.prepare(ctx, job, "compose", ResolvedModel{Model: "local-ffmpeg", Version: 1}, amount, reservationID); err != nil {
		return "", err
	}
	if amount > 0 && e.Budget == nil {
		if err = e.Credits.ReserveGeneration(ctx, job.Owner, reservationID, amount); err != nil {
			return "", ErrSubmissionUncertain
		}
	}
	if err = e.ensureLease(ctx, job); err != nil {
		return "", ErrSubmissionUncertain
	}
	resource, err := e.Composer.Compose(ctx, job.Owner, job.ID, shots, ratio)
	if err != nil {
		return "", err
	}
	if !identity.MatchString(resource) || e.Assets.VerifyOwned(ctx, job.Owner, []string{resource}) != nil {
		return "", ErrSubmissionUncertain
	}
	err = e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := &Queue{db: tx, now: e.Queue.now}
		if err := q.transition(ctx, job.ID, job.LeaseToken, map[string]any{"stage": "compose"}); err != nil {
			return err
		}
		result := tx.Model(&Step{}).Where("job_id = ? AND owner = ? AND name = ? AND status = ?", job.ID, job.Owner, "compose", "submitting").Updates(map[string]any{"status": "ready", "resource_id": resource, "updated_at": e.Queue.now()})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return "", ErrSubmissionUncertain
	}
	if err = e.commitStep(ctx, job, "compose"); err != nil {
		return "", ErrSubmissionUncertain
	}
	return resource, nil
}
func (e *Executor) runDrama(ctx context.Context, job *Job, script DramaScript, existing DramaExisting, products []string, operation, target, ratio, resolution string) (map[string]any, error) {
	if operation == "" {
		operation = "all"
	}
	characters := map[string]string{}
	for _, p := range script.Characters {
		characters[p.Key] = existing.Characters[p.Key]
	}
	scene := existing.Scene
	shots := make([]string, len(script.Segments))
	copy(shots, existing.Shots)
	for _, p := range script.Characters {
		if operation != "all" && operation != "assets" && !(operation == "character" && p.Key == target) {
			continue
		}
		if characters[p.Key] == "" || operation == "character" {
			prompt := fmt.Sprintf("角色定妆图：%s。外观：%s %s。全身，自然光，无文字。", p.Name, p.Appearance, p.Persona)
			id, err := e.stage(ctx, job, "character-"+p.Key, "image_generate", prompt, nil, 0, "3:4", resolution)
			if err != nil {
				return nil, err
			}
			characters[p.Key] = id
		}
	}
	if (operation == "all" || operation == "assets" || operation == "scene") && (scene == "" || operation == "scene") {
		prompt := script.SceneImagePrompt
		if prompt == "" {
			prompt = script.Setting
		}
		if prompt == "" {
			prompt = "短剧场景全景，无人物，无文字"
		}
		id, err := e.stage(ctx, job, "scene", "image_generate", prompt, nil, 0, ratio, resolution)
		if err != nil {
			return nil, err
		}
		scene = id
	}
	result := map[string]any{"characters": characters, "sceneResourceId": scene, "shotResourceIds": shots}
	if operation == "assets" || operation == "character" || operation == "scene" {
		return result, nil
	}
	if operation != "compose" && scene == "" {
		return nil, ErrDefiniteFailure
	}
	type shotRequest struct {
		index    int
		prompt   string
		refs     []string
		duration int
	}
	var pending []shotRequest
	for i, segment := range script.Segments {
		if operation == "compose" || (operation == "shot" && target != strconv.Itoa(i)) {
			continue
		}
		if shots[i] != "" && operation != "shot" {
			continue
		}
		refs, prompt, err := buildDramaShotRequest(script, segment, products, characters, scene)
		if err != nil {
			return nil, err
		}
		duration := segment.Duration
		pending = append(pending, shotRequest{i, prompt, refs, duration})
	}
	// Bound provider concurrency and drain every started operation before changing
	// job state. An unknown outcome takes precedence over a definite failure:
	// otherwise a sibling's still-billable work could be incorrectly refunded.
	const maxParallelShots = 3
	for start := 0; start < len(pending); start += maxParallelShots {
		end := start + maxParallelShots
		if end > len(pending) {
			end = len(pending)
		}
		type shotResult struct {
			index int
			id    string
			err   error
		}
		results := make(chan shotResult, end-start)
		for _, shot := range pending[start:end] {
			go func(s shotRequest) {
				id, err := e.stage(ctx, job, fmt.Sprintf("shot-%d", s.index), "video_generate", s.prompt, s.refs, s.duration, ratio, resolution)
				results <- shotResult{s.index, id, err}
			}(shot)
		}
		var failure, uncertain error
		for i := start; i < end; i++ {
			r := <-results
			if r.err == nil {
				shots[r.index] = r.id
				continue
			}
			if !errors.Is(r.err, ErrDefiniteFailure) {
				uncertain = errors.Join(uncertain, r.err)
			} else if failure == nil {
				failure = r.err
			}
		}
		if uncertain != nil {
			return nil, uncertain
		}
		if failure != nil {
			return nil, failure
		}
	}
	result["shotResourceIds"] = shots
	if operation == "shot" {
		return result, nil
	}
	for _, id := range shots {
		if id == "" {
			return nil, ErrDefiniteFailure
		}
	}
	final, err := e.compose(ctx, job, shots, ratio)
	if err != nil {
		return nil, err
	}
	result["videoResourceId"] = final
	return result, nil
}
