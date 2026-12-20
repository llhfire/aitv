package oneclick

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

func (e *Executor) applyReferenceVoice(ctx context.Context, job *Job, final string, products []string, avatar, voiceText, productNote, extraNote string, duration int) (string, error) {
	text := strings.TrimSpace(voiceText)
	if len([]rune(text)) < 4 {
		refs := append([]string{}, products...)
		if avatar != "" {
			refs = append(refs, avatar)
		}
		generated, err := e.stage(ctx, job, "reference-script", "general_text", combineEditPrompt(productNote, extraNote), refs, 0, "", "")
		if err != nil && !errors.Is(err, ErrDefiniteFailure) {
			return "", err
		}
		text = strings.TrimSpace(generated)
	}
	if len([]rune(text)) >= 4 {
		audio, err := e.stage(ctx, job, "reference-voice", "voice_generate", text, nil, 0, "", "")
		if err != nil {
			return "", err
		}
		synced, err := e.stage(ctx, job, "reference-lipsync", "lip_sync", "", []string{final, audio}, duration, "", "")
		if err != nil {
			return "", err
		}
		final = synced
	}
	return final, nil
}

const maxParallelSegments = 3

// runSegmentStages runs up to three segments at once and drains every started
// segment before returning. Unknown outcomes take precedence over definite
// failures so a sibling's still-billable work is never refunded.
func (e *Executor) runSegmentStages(ctx context.Context, job *Job, count int, call func(context.Context, int) (string, error)) ([]string, error) {
	if count <= 0 {
		return nil, ErrDefiniteFailure
	}
	ids := make([]string, count)
	for start := 0; start < count; start += maxParallelSegments {
		end := start + maxParallelSegments
		if end > count {
			end = count
		}
		type segmentResult struct {
			index int
			id    string
			err   error
		}
		results := make(chan segmentResult, end-start)
		for index := start; index < end; index++ {
			go func(index int) {
				id, err := call(ctx, index)
				results <- segmentResult{index, id, err}
			}(index)
		}
		var failure, uncertain error
		for i := start; i < end; i++ {
			result := <-results
			if result.err == nil {
				ids[result.index] = result.id
				continue
			}
			if !errors.Is(result.err, ErrDefiniteFailure) {
				uncertain = errors.Join(uncertain, result.err)
			} else if failure == nil {
				failure = result.err
			}
		}
		if uncertain != nil {
			return nil, uncertain
		}
		if failure != nil {
			return nil, failure
		}
	}
	return ids, nil
}

func (e *Executor) runLongReference(ctx context.Context, job *Job, plan videoPlan, basePrompt string, media []string, ratio string) (string, error) {
	composer, ok := e.Composer.(ReferenceComposer)
	if !ok {
		return "", &definiteFailureError{message: "当前服务暂不支持长视频分段合成"}
	}
	bounds := segmentBounds(plan.Segments)
	segIDs, err := e.runSegmentStages(ctx, job, len(plan.Segments), func(ctx context.Context, index int) (string, error) {
		bound := bounds[index]
		note := referenceSegmentNote(index, len(plan.Segments), plan.Segments[index], bound[0], bound[1], plan.TotalSeconds)
		return e.stage(ctx, job, fmt.Sprintf("reference-new-%02d", index+1), "video_generate", segmentPrompt(basePrompt, note), media, plan.Segments[index], ratio, "720p")
	})
	if err != nil {
		return "", err
	}
	return e.localComposeStep(ctx, job, "reference-merge", func() (string, error) {
		return composer.ComposeGenerated(ctx, job.Owner, job.ID, segIDs, ratio)
	})
}

func (e *Executor) runReferenceEditLong(ctx context.Context, job *Job, plan videoPlan, video string, products []string, avatar string, audios []string, newVoice bool, voiceText, productNote, extraNote string) (string, error) {
	composer, ok := e.Composer.(ReferenceComposer)
	if !ok {
		return "", &definiteFailureError{message: "当前服务暂不支持长视频分段合成"}
	}
	segIDs, err := composer.SplitEditSource(ctx, job.Owner, job.ID, video, plan.Segments)
	if err != nil || len(segIDs) != len(plan.Segments) {
		return "", &definiteFailureError{message: "原视频分段失败，未计费步骤已退回"}
	}
	basePrompt := combineEditPrompt(productNote, extraNote)
	bounds := segmentBounds(plan.Segments)
	editedIDs, err := e.runSegmentStages(ctx, job, len(plan.Segments), func(ctx context.Context, index int) (string, error) {
		bound := bounds[index]
		note := editSegmentNote(index, len(plan.Segments), plan.Segments[index], bound[0], bound[1])
		refs := []string{segIDs[index]}
		if avatar != "" {
			refs = append(refs, avatar)
		}
		refs = append(refs, products...)
		refs = append(refs, audios...)
		return e.stageSource(ctx, job, fmt.Sprintf("reference-edit-%02d", index+1), "video_edit", segmentPrompt(basePrompt, note), refs, 0, "", "", segIDs[index])
	})
	if err != nil {
		return "", err
	}
	final, err := e.localComposeStep(ctx, job, "reference-merge", func() (string, error) {
		return composer.ComposeEdited(ctx, job.Owner, job.ID, video, editedIDs)
	})
	if err != nil {
		return "", err
	}
	if newVoice {
		return e.applyReferenceVoice(ctx, job, final, products, avatar, voiceText, productNote, extraNote, plan.TotalSeconds)
	}
	return final, nil
}

func (e *Executor) runReferenceEditHits(ctx context.Context, job *Job, plan videoPlan, video string, products []string, avatar string, audios []string, newVoice bool, voiceText, productNote, extraNote string) (string, error) {
	if len(plan.EditSegments) == 0 || plan.TotalSeconds < segmentMinSec {
		return "", &definiteFailureError{message: "命中片段计划无效"}
	}
	basePrompt := combineEditPrompt(productNote, extraNote)
	buildRefs := func(sourceID string) []string {
		refs := []string{sourceID}
		if avatar != "" {
			refs = append(refs, avatar)
		}
		refs = append(refs, products...)
		refs = append(refs, audios...)
		return refs
	}
	if err := e.checkEditTools(plan); err != nil {
		return "", &definiteFailureError{message: "本次编辑需要可用的时间线和复核服务"}
	}
	images := buildRefs(video)[1:]
	images = images[:len(images)-len(audios)]
	if hitPlanWholeVideo(plan) {
		final, err := e.stageSource(ctx, job, "reference-edit", "video_edit", plan.hitEditPrompt(basePrompt, 0), buildRefs(video), 0, "", "", "")
		if err != nil {
			return "", err
		}
		if e.EditReviewer != nil {
			ids := []string{final}
			if err = e.reviewEdits(ctx, job, plan, []string{video}, ids, images, basePrompt); err != nil {
				return "", err
			}
			final, err = e.Composer.(TimelineComposer).ComposeEditedTimeline(ctx, job.Owner, job.ID, video, plan.TotalSeconds, []EditedTimelineClip{{EndSec: plan.TotalSeconds, Windows: plan.EditWindows[0], ResourceID: ids[0]}})
			if err != nil {
				return "", &definiteFailureError{message: "原片音画合成失败，已保留生成片段"}
			}
		}
		if newVoice {
			return e.applyReferenceVoice(ctx, job, final, products, avatar, voiceText, productNote, extraNote, plan.TotalSeconds)
		}
		return final, nil
	}
	splitter, ok := e.Composer.(EditRangeSplitter)
	if !ok {
		return "", &definiteFailureError{message: "当前服务暂不支持原视频片段切分"}
	}
	timeline, ok := e.Composer.(TimelineComposer)
	if !ok {
		return "", &definiteFailureError{message: "当前服务暂不支持原视频时间线合成"}
	}
	segments := plan.EditSegments
	segIDs, err := splitter.SplitEditWindows(ctx, job.Owner, job.ID, video, segments, plan.EditWindows)
	if err != nil || len(segIDs) != len(segments) {
		return "", &definiteFailureError{message: "原视频命中片段切分失败，未计费步骤已退回"}
	}
	editedIDs, err := e.runSegmentStages(ctx, job, len(segments), func(ctx context.Context, index int) (string, error) {
		return e.stageSource(ctx, job, fmt.Sprintf("reference-edit-%02d", index+1), "video_edit", plan.hitEditPrompt(basePrompt, index), buildRefs(segIDs[index]), 0, "", "", segIDs[index])
	})
	if err != nil {
		return "", err
	}
	if err = e.reviewEdits(ctx, job, plan, segIDs, editedIDs, images, basePrompt); err != nil {
		return "", err
	}
	clips := make([]EditedTimelineClip, len(segments))
	for i, segment := range segments {
		clips[i] = EditedTimelineClip{StartSec: segment.StartSec, EndSec: segment.EndSec, ResourceID: editedIDs[i]}
		if i < len(plan.EditWindows) {
			clips[i].Windows = plan.EditWindows[i]
		}
	}
	final, err := e.localComposeStep(ctx, job, "reference-merge", func() (string, error) {
		return timeline.ComposeEditedTimeline(ctx, job.Owner, job.ID, video, plan.TotalSeconds, clips)
	})
	if err != nil {
		return "", err
	}
	if newVoice {
		return e.applyReferenceVoice(ctx, job, final, products, avatar, voiceText, productNote, extraNote, plan.TotalSeconds)
	}
	return final, nil
}

// localComposeStep executes a local-only merge step. Local failures are never
// billable, so the step is marked failed and its budget line refunded.
func (e *Executor) localComposeStep(ctx context.Context, job *Job, name string, run func() (string, error)) (string, error) {
	var old Step
	err := e.Queue.db.WithContext(ctx).Where("job_id = ? AND owner = ? AND name = ?", job.ID, job.Owner, name).Take(&old).Error
	if err == nil {
		if old.Status == "ready" {
			if err = e.Assets.VerifyOwned(ctx, job.Owner, []string{old.ResourceID}); err != nil {
				return "", ErrSubmissionUncertain
			}
			if old.Amount > 0 || e.Budget != nil {
				if err = e.commitStep(ctx, job, name); err != nil {
					return "", ErrSubmissionUncertain
				}
			}
			return old.ResourceID, nil
		}
		if old.Status == "failed" {
			if old.Amount > 0 || e.Budget != nil {
				if err = e.refundStep(ctx, job, name); err != nil {
					return "", ErrSubmissionUncertain
				}
			}
			return "", &definiteFailureError{message: "视频拼接失败，已完成分段已保留，可补跑未完成步骤"}
		}
		return "", ErrSubmissionUncertain
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	var amount int64
	if e.Budget != nil {
		_, line, err := e.budgetStep(ctx, job, name, "local_compose", ResolvedModel{})
		if err != nil {
			return "", ErrSubmissionUncertain
		}
		amount = line.Price
	} else {
		var priceErr error
		amount, priceErr = e.Prices.Price(ctx, "local_compose")
		if priceErr != nil || amount < 0 {
			return "", ErrDefiniteFailure
		}
	}
	sum := sha256.Sum256([]byte(job.ID + ":" + name))
	reservationID := hex.EncodeToString(sum[:])
	if _, err = e.prepare(ctx, job, name, ResolvedModel{Model: "local-ffmpeg", Version: 1}, amount, reservationID); err != nil {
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
	resource, runErr := run()
	if runErr != nil || !identity.MatchString(resource) || e.Assets.VerifyOwned(ctx, job.Owner, []string{resource}) != nil {
		if e.markStageFailed(ctx, job, name) != nil || e.refundStep(ctx, job, name) != nil {
			return "", ErrSubmissionUncertain
		}
		return "", &definiteFailureError{message: "视频拼接失败，已完成分段已保留，可补跑未完成步骤"}
	}
	err = e.Queue.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := &Queue{db: tx, now: e.Queue.now}
		if err := q.transition(ctx, job.ID, job.LeaseToken, map[string]any{"stage": name}); err != nil {
			return err
		}
		result := tx.Model(&Step{}).Where("job_id = ? AND owner = ? AND name = ? AND status = ?", job.ID, job.Owner, name, "submitting").Updates(map[string]any{"status": "ready", "resource_id": resource, "updated_at": e.Queue.now()})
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
	if err = e.commitStep(ctx, job, name); err != nil {
		return "", ErrSubmissionUncertain
	}
	return resource, nil
}
