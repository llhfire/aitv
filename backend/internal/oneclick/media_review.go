package oneclick

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/mediakit"
)

// A transcript can only be borrowed from a completed standalone ASR job for
// the same immutable resource. Never follow a chain of other reviews.
func mediaTranscript(db *gorm.DB, owner string, in mediakit.Input) (json.RawMessage, error) {
	var job Job
	if db.Select("input").Where("id=? AND owner=? AND kind=? AND status=?", in.TranscriptJob, owner, mediakit.Stage, "completed").Take(&job).Error != nil {
		return nil, ErrInvalid
	}
	prev, _, err := mediakit.Parse([]byte(job.Input))
	if err != nil || prev.Action != "asr-subtitles" || len(in.Resources) != 1 || prev.Resources[0] != in.Resources[0] {
		return nil, ErrInvalid
	}
	var step Step
	if db.Select("text_output").Where("job_id=? AND owner=? AND name=? AND status=?", in.TranscriptJob, owner, "asr-subtitles", "ready").Take(&step).Error != nil {
		return nil, ErrInvalid
	}
	var out struct {
		Data struct {
			Audio     bool              `json:"audio_only"`
			Subtitles []json.RawMessage `json:"subtitles"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(step.TextOutput), &out) != nil || out.Data.Audio || len(out.Data.Subtitles) == 0 {
		return nil, ErrInvalid
	}
	return json.RawMessage(step.TextOutput), nil
}

type reviewState struct {
	Revision int               `json:"revision"`
	Values   map[string]string `json:"values"`
	Notes    map[string]string `json:"notes"`
}
type reviewOutput struct {
	Action string       `json:"action"`
	Review *reviewState `json:"review,omitempty"`
}

func (q *Queue) saveMediaReview(w http.ResponseWriter, r *http.Request, owner, id string) {
	job, err := q.Get(r.Context(), owner, id)
	var out reviewOutput
	if err != nil || job.Kind != mediakit.Stage || job.Status != "completed" || json.Unmarshal([]byte(job.Output), &out) != nil || out.Action != "review" {
		http.NotFound(w, r)
		return
	}
	var state reviewState
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&state) != nil || dec.Decode(new(any)) != io.EOF || state.Values == nil || state.Notes == nil {
		http.Error(w, "核对报告格式无效或内容过长", 400)
		return
	}
	tool, _ := mediakit.Find("review")
	if _, err := mediakit.FormValues(tool, state.Values); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	for k, v := range state.Notes {
		i, e := strconv.Atoi(k)
		if e != nil || i < 0 || i > 100000 || utf8.RuneCountInString(v) > 1000 || privateMediaText.MatchString(v) || strings.ContainsRune(v, 0) {
			http.Error(w, "请检查备注长度，请勿填写网址或凭证", 400)
			return
		}
	}
	version := 0
	if out.Review != nil {
		version = out.Review.Revision
	}
	if state.Revision != version {
		http.Error(w, "核对报告已更新，请重新读取", 409)
		return
	}
	state.Revision++
	out.Review = &state
	raw, err := json.Marshal(out)
	if err != nil || len(raw) > 1<<20 {
		http.Error(w, "核对报告过长", 400)
		return
	}
	result := q.db.WithContext(r.Context()).Model(&Job{}).Where("id=? AND owner=? AND status=? AND output=?", id, owner, "completed", job.Output).UpdateColumn("output", string(raw))
	if result.Error != nil {
		http.Error(w, "报告未保存", 500)
		return
	}
	if result.RowsAffected != 1 {
		http.Error(w, "核对报告已更新，请重新读取", 409)
		return
	}
	writeJSON(w, state)
}
