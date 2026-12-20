package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/mediakit"
)

// Resolve task titles from the same catalog used for quotes, including
// workflows whose last step alone cannot identify the user's action.
func labelMediaJobs(jobs []Job) {
	var labels map[string]string
	for i, j := range jobs {
		if j.Kind != mediakit.Stage {
			continue
		}
		if labels == nil {
			labels = map[string]string{}
			for _, t := range mediakit.Catalog() {
				labels[t.ID] = t.Label
			}
		}
		var input struct {
			Action string `json:"action"`
		}
		if json.Unmarshal([]byte(j.Input), &input) == nil {
			jobs[i].ToolLabel = labels[input.Action]
		}
	}
}

func mediaLine(db *gorm.DB, quoteID, name string) (BudgetLine, error) {
	var price creativestudio.ScenarioPrice
	var cfg creativestudio.ExternalConfig
	if db.Where("provider = ? AND encrypted_key <> '' AND version > 0", mediakit.Stage).Take(&cfg).Error != nil ||
		db.Where("scenario_key = ? AND enabled = ? AND billing_unit = ?", mediakit.PriceKey(name), true, "per_call").Take(&price).Error != nil ||
		price.Version < 1 || price.Credits < 0 || price.Credits > maxBudget {
		return BudgetLine{}, ErrInvalid
	}
	return BudgetLine{QuoteID: quoteID, Name: name, Stage: mediakit.Stage, Model: mediakit.Stage, ModelVersion: cfg.Version, PriceVersion: price.Version, Price: price.Credits, Status: "pending"}, nil
}

// Check the exact credentials and enabled tariff before reserving or sending.
func currentBinding(tx *gorm.DB, line BudgetLine) bool {
	if line.Stage == mediakit.Stage {
		live, err := mediaLine(tx, line.QuoteID, line.Name)
		return err == nil && live.Model == line.Model && live.ModelVersion == line.ModelVersion && live.PriceVersion == line.PriceVersion && live.Price == line.Price
	}
	var model creativestudio.StageModel
	return tx.Where("stage = ? AND verified = ? AND version = ? AND model = ?", line.Stage, true, line.ModelVersion, line.Model).Take(&model).Error == nil
}
func (q *Queue) mediaCatalog(w http.ResponseWriter, r *http.Request, available Availability) {
	ctx := r.Context()
	db := q.db.WithContext(ctx)
	tools := mediakit.Catalog()
	var cfgCount int64
	var prices []creativestudio.ScenarioPrice
	if db.Model(&creativestudio.ExternalConfig{}).Where("provider = ? AND encrypted_key <> '' AND version > 0", mediakit.Stage).Count(&cfgCount).Error != nil ||
		db.Where("scenario_key LIKE ? AND enabled = ? AND billing_unit = ?", "mediakit.%", true, "per_call").Find(&prices).Error != nil {
		http.Error(w, "暂时无法读取视频工具配置", 503)
		return
	}
	amounts := map[string]int64{}
	for _, p := range prices {
		if p.Version > 0 && p.Credits >= 0 && p.Credits <= maxBudget {
			amounts[p.ScenarioKey] = p.Credits
		}
	}
	enabled := map[string]int64{}
	for _, t := range tools {
		var total int64
		ok := true
		for _, step := range t.Steps {
			price, exists := amounts[mediakit.PriceKey(step)]
			if !exists {
				ok = false
				break
			}
			total += price
		}
		if ok && total <= maxBudget {
			enabled[t.ID] = total
		}
	}
	writeJSON(w, map[string]any{"tools": tools, "prices": enabled, "configured": cfgCount == 1, "online": available != nil && available(ctx, mediakit.Stage) == nil})
}

// Only a completed, same-owner drama-script step may supply the upstream ID.
func mediaScriptID(db *gorm.DB, owner, jobID string) (string, error) {
	var step Step
	if db.Table("creative_oneclick_steps AS s").Select("s.text_output").
		Joins("JOIN creative_oneclick_jobs AS j ON j.id=s.job_id AND s.owner=j.owner").
		Where("j.owner=? AND j.id=? AND j.kind=? AND j.status=? AND s.name=? AND s.status=?", owner, jobID, mediakit.Stage, "completed", "drama-script", "ready").Take(&step).Error != nil {
		return "", ErrInvalid
	}
	var out struct {
		Data struct {
			ID string `json:"drama_script_task_id"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(step.TextOutput), &out) != nil || !externalIdentity.MatchString(out.Data.ID) {
		return "", ErrInvalid
	}
	return out.Data.ID, nil
}
func (e *Executor) runMedia(ctx context.Context, job *Job) error {
	in, t, err := mediakit.Parse([]byte(job.Input))
	if err != nil || e.Budget == nil {
		return e.failBeforeCharge(ctx, job)
	}
	script := ""
	if in.ScriptJob != "" {
		script, err = mediaScriptID(e.Queue.db.WithContext(ctx), job.Owner, in.ScriptJob)
		if err != nil {
			return e.failBeforeCharge(ctx, job)
		}
	}
	for _, name := range t.Steps {
		_, err = e.stage(ctx, job, name, mediakit.Stage, script, in.Resources, 0, "", "")
		if err != nil {
			if errors.Is(err, ErrDefiniteFailure) {
				return e.Queue.Fail(ctx, job.ID, job.LeaseToken, "视频处理失败，未提交步骤已退回")
			}
			return err
		}
	}
	summary, _ := json.Marshal(map[string]string{"action": t.ID})
	return e.Queue.Complete(ctx, job.ID, job.LeaseToken, summary)
}
func (q *Queue) mediaResult(ctx context.Context, job *Job) (any, error) {
	in, tool, err := mediakit.Parse([]byte(job.Input))
	if err != nil {
		return nil, err
	}
	job.ToolLabel = tool.Label
	var steps []Step
	if err := q.db.WithContext(ctx).Select("name", "text_output").Where("job_id=? AND owner=? AND status=?", job.ID, job.Owner, "ready").Find(&steps).Error; err != nil {
		return nil, err
	}
	outputs := map[string]json.RawMessage{}
	for _, s := range steps {
		if !json.Valid([]byte(s.TextOutput)) {
			return nil, ErrInvalid
		}
		if s.Name == "drama-script" {
			var out struct {
				Data  map[string]json.RawMessage `json:"data"`
				Files []mediaFile                `json:"files"`
			}
			if json.Unmarshal([]byte(s.TextOutput), &out) != nil || out.Data == nil {
				return nil, ErrInvalid
			}
			var id string
			if json.Unmarshal(out.Data["drama_script_task_id"], &id) == nil && externalIdentity.MatchString(id) {
				out.Data["can_recap"] = json.RawMessage("true")
			}
			delete(out.Data, "drama_script_task_id")
			safe, err := json.Marshal(out)
			if err != nil {
				return nil, err
			}
			outputs[s.Name] = safe
			continue
		}
		outputs[s.Name] = json.RawMessage(s.TextOutput)
	}
	if in.TranscriptJob != "" {
		transcript, err := mediaTranscript(q.db.WithContext(ctx), job.Owner, in)
		if err != nil {
			return nil, err
		}
		outputs["asr-subtitles"] = transcript
	}
	var out reviewOutput
	if job.Status == "completed" && in.Action == "review" {
		if err := json.Unmarshal([]byte(job.Output), &out); err != nil {
			return nil, err
		}
	}
	return map[string]any{"media": map[string]any{"input": in, "outputs": outputs, "review": out.Review}}, nil
}
