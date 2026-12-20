package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"infinite-canvas/backend/internal/mediakit"
	"io"
	"net/http"
	"net/url"
	"strings"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/loopbackhost"
)

// quoteLinesQuery orders by the explicit composite primary key instead of the
// SQLite-only rowid pseudo column.
func quoteLinesQuery(tx *gorm.DB, quoteID string) *gorm.DB {
	return tx.Model(&BudgetLine{}).Where("quote_id = ?", quoteID).Order("quote_id ASC, name ASC")
}

func writeQuote(w http.ResponseWriter, quote *BudgetQuote, lines []BudgetLine) {
	response := map[string]any{"quote": quote, "lines": lines}
	if len(quote.EditSegments) > 0 {
		response["editSegments"] = quote.EditSegments
	}
	if shots := replicaShotsFromInput(quote.Input); len(shots) != 0 {
		response["replicaShots"] = shots
		if quote.Status == "offered" && quote.JobID == "" && quote.supportsReplicaLimit() {
			response["supportsReplicaLimit"] = true
		}
	}
	writeJSON(w, response)
}

type Authenticate func(*http.Request) (string, error)
type Availability func(context.Context, string) error
type QuoteAvailability func(context.Context, string, string) error

func writeReplicaLimitError(w http.ResponseWriter, err error) {
	if errors.Is(err, errReplicaLimit) {
		http.Error(w, errReplicaLimit.Error(), http.StatusConflict)
		return
	}
	http.Error(w, "仅整片复刻报价支持设置积分上限", http.StatusBadRequest)
}

// HTTPHandler is an optional adapter; callers provide the authenticated
// session owner, an optional shared BudgetService (so quoting, quote checks
// and execution use the same EditPlanner) and only report availability after
// worker + providers are ready.
func HTTPHandler(q *Queue, auth Authenticate, assets AssetGuard, origin string, shared *BudgetService, available Availability, quoteChecks ...QuoteAvailability) (http.Handler, error) {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || !(parsed.Scheme == "https" || parsed.Scheme == "http") {
		return nil, ErrInvalid
	}
	if parsed.Scheme == "http" {
		if !loopbackhost.IsLoopbackHost(parsed.Hostname()) {
			return nil, ErrInvalid
		}
	}
	if q == nil || auth == nil || assets == nil {
		return nil, ErrInvalid
	}
	var budget *BudgetService
	if available != nil {
		if len(quoteChecks) != 1 || quoteChecks[0] == nil {
			return nil, ErrInvalid
		}
		if shared != nil {
			budget = shared
		} else {
			budget, err = NewBudgetService(q, assets)
			if err != nil {
				return nil, err
			}
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("Vary", "Sec-Fetch-Site")
		if r.Host != parsed.Host || strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
			http.Error(w, "请求来源无效", http.StatusForbidden)
			return
		}
		owner, err := auth(r)
		if err != nil || !identity.MatchString(owner) {
			http.Error(w, "请先登录", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("X-Creative-Workspace-Id") != owner {
			http.Error(w, "账号会话已变化", http.StatusConflict)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/oneclick/jobs")
		if path == "/media-tools" && r.Method == http.MethodGet {
			q.mediaCatalog(w, r, available)
			return
		}
		if path == "/capabilities" && r.Method == http.MethodGet {
			result := map[string]bool{}
			for kind := range validKinds {
				result[kind] = available != nil && available(r.Context(), kind) == nil
			}
			writeJSON(w, map[string]any{"available": result})
			return
		}
		if (path == "" || path == "/hidden") && r.Method == http.MethodGet {
			filter, page, pageSize, filterErr := parseJobListFilter(r.URL.Query(), owner, path == "/hidden")
			if filterErr != nil {
				http.Error(w, "筛选或分页参数无效", http.StatusBadRequest)
				return
			}
			jobs, total, err := q.ListFiltered(r.Context(), filter)
			if err != nil {
				if path == "/hidden" {
					http.Error(w, "已隐藏任务暂不可用", http.StatusInternalServerError)
				} else {
					http.Error(w, "任务不可用", http.StatusInternalServerError)
				}
				return
			}
			labelMediaJobs(jobs)
			writeJSON(w, map[string]any{
				"jobs":     buildJobViews(r.Context(), q, owner, jobs),
				"total":    total,
				"page":     page,
				"pageSize": pageSize,
				"hasNext":  int64(filter.Offset+len(jobs)) < total,
			})
			return
		}
		if r.Method == http.MethodPost && (strings.HasSuffix(path, "/hide") || strings.HasSuffix(path, "/restore")) {
			if r.Header.Get("Origin") != origin {
				http.Error(w, "请求来源无效", http.StatusForbidden)
				return
			}
			hide := strings.HasSuffix(path, "/hide")
			suffix := "/restore"
			if hide {
				suffix = "/hide"
			}
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/"), suffix)
			if err := q.SetHidden(r.Context(), owner, id, hide); err != nil {
				switch {
				case errors.Is(err, ErrNotFound), errors.Is(err, ErrInvalid):
					http.NotFound(w, r)
				case errors.Is(err, ErrConflict):
					http.Error(w, "只有已完成或已失败的任务可以隐藏", http.StatusConflict)
				default:
					http.Error(w, "任务状态暂不可用", http.StatusInternalServerError)
				}
				return
			}
			writeJSON(w, map[string]bool{"hidden": hide})
			return
		}
		if strings.HasPrefix(path, "/quotes/") && r.Method == http.MethodGet {
			id := strings.TrimPrefix(path, "/quotes/")
			if !identity.MatchString(id) {
				http.NotFound(w, r)
				return
			}
			var offer BudgetQuote
			if err := q.db.WithContext(r.Context()).Where("id = ? AND owner = ?", id, owner).Take(&offer).Error; err != nil {
				http.NotFound(w, r)
				return
			}
			var lines []BudgetLine
			if err := quoteLinesQuery(q.db.WithContext(r.Context()), offer.ID).Find(&lines).Error; err != nil {
				http.Error(w, "报价暂不可用", http.StatusInternalServerError)
				return
			}
			writeQuote(w, &offer, lines)
			return
		}
		if strings.HasSuffix(path, "/review") && r.Method == http.MethodPost {
			if r.Header.Get("Origin") != origin {
				http.Error(w, "请求来源无效", http.StatusForbidden)
				return
			}
			q.saveMediaReview(w, r, owner, strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/review"))
			return
		}
		if strings.HasSuffix(path, "/recover") && r.Method == http.MethodPost {
			if r.Header.Get("Origin") != origin {
				http.Error(w, "请求来源无效", http.StatusForbidden)
				return
			}
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/recover")
			job, err := q.Get(r.Context(), owner, id)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if available == nil || available(r.Context(), job.Kind) != nil {
				http.Error(w, "制作服务暂不可用", http.StatusServiceUnavailable)
				return
			}
			if err = q.RetryKnownResults(r.Context(), owner, job.ID); err != nil {
				if errors.Is(err, ErrNotFound) {
					http.NotFound(w, r)
				} else {
					http.Error(w, "任务不能安全恢复，请联系运营人员核对上游状态", http.StatusConflict)
				}
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusAccepted)
			writeJSON(w, map[string]any{"status": "queued"})
			return
		}
		if strings.HasSuffix(path, "/resume") && r.Method == http.MethodPost {
			if r.Header.Get("Origin") != origin {
				http.Error(w, "请求来源无效", http.StatusForbidden)
				return
			}
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/resume")
			if !identity.MatchString(id) {
				http.NotFound(w, r)
				return
			}
			job, err := q.Get(r.Context(), owner, id)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if available == nil || budget == nil || available(r.Context(), job.Kind) != nil {
				http.Error(w, "制作服务暂不可用", http.StatusServiceUnavailable)
				return
			}
			var revision *editLayers
			var take *replicaRevision
			if len(replicaShotsFromInput(job.Input)) > 0 {
				take, err = readReplicaRevision(r.Body)
				if err != nil {
					http.Error(w, "请核对目标版本和本次确认的积分", http.StatusBadRequest)
					return
				}
			} else {
				revision, err = readRevision(r.Body)
			}
			if err != nil {
				http.Error(w, "校正需要同时提供遮罩和校正视频", http.StatusBadRequest)
				return
			}
			var resumed *Job
			if take != nil {
				resumed, err = budget.resume(r.Context(), owner, job.ID, nil, take)
			} else {
				resumed, err = budget.Resume(r.Context(), owner, job.ID, revision)
			}
			if err != nil {
				var validation *sub2APIVideoValidationError
				switch {
				case errors.As(err, &validation):
					http.Error(w, "无法补跑："+validation.Error(), http.StatusBadRequest)
				case errors.Is(err, ErrTooManyActive):
					w.Header().Set("Retry-After", "30")
					http.Error(w, "当前账号排队或制作中的任务过多，请稍后再试", http.StatusTooManyRequests)
				case errors.Is(err, creativestudio.ErrInsufficientCredits):
					http.Error(w, "积分不足，请联系运营人员", http.StatusPaymentRequired)
				case errors.Is(err, ErrNotFound):
					http.NotFound(w, r)
				case errors.Is(err, ErrSubmissionUncertain):
					http.Error(w, "上游结果仍待核对，请先尝试取回或联系运营人员", http.StatusConflict)
				case errors.Is(err, ErrConflict):
					http.Error(w, "当前任务没有可补跑的步骤，或已存在进行中的结算", http.StatusConflict)
				case errors.Is(err, ErrInvalid):
					http.Error(w, "任务参数或素材已变化，无法补跑", http.StatusBadRequest)
				default:
					http.Error(w, "补跑请求暂不可用", http.StatusInternalServerError)
				}
				return
			}
			views := buildJobViews(r.Context(), q, owner, []Job{*resumed})
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusAccepted)
			writeJSON(w, map[string]any{"job": views[0]})
			return
		}
		if (path == "" || path == "/quotes" || strings.HasPrefix(path, "/quotes/")) && r.Method == http.MethodPost {
			if r.Header.Get("Origin") != origin {
				http.Error(w, "请求来源无效", http.StatusForbidden)
				return
			}
			// Direct task submission must never bypass the quote and reservation.
			if path == "" {
				if available == nil {
					http.Error(w, "制作服务暂不可用", http.StatusServiceUnavailable)
					return
				}
				http.Error(w, "请先确认制作报价", http.StatusConflict)
				return
			}
			if strings.HasPrefix(path, "/quotes/") {
				parts := strings.Split(strings.TrimPrefix(path, "/quotes/"), "/")
				if len(parts) != 2 || (parts[1] != "confirm" && parts[1] != "confirm-limited") || !identity.MatchString(parts[0]) {
					http.NotFound(w, r)
					return
				}
				var offer BudgetQuote
				if err := q.db.WithContext(r.Context()).Where("id = ? AND owner = ?", parts[0], owner).Take(&offer).Error; err != nil {
					http.NotFound(w, r)
					return
				}
				limit, err := readReplicaLimit(http.MaxBytesReader(w, r.Body, 256))
				if err != nil || (parts[1] == "confirm-limited") != (limit != nil) {
					http.Error(w, "请提供有效的整片复刻积分上限", http.StatusBadRequest)
					return
				}
				if err := offer.checkReplicaLimit(limit); err != nil {
					writeReplicaLimitError(w, err)
					return
				}
				if offer.Status == "reserved" || offer.Status == "settled" {
					job, err := q.Get(r.Context(), owner, offer.JobID)
					if err != nil {
						http.Error(w, "任务暂不可用", http.StatusServiceUnavailable)
						return
					}
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(http.StatusAccepted)
					writeJSON(w, map[string]any{"job": job})
					return
				}
				if available == nil || available(r.Context(), offer.Kind) != nil {
					http.Error(w, "制作服务暂不可用", http.StatusServiceUnavailable)
					return
				}
				if quoteChecks[0](r.Context(), owner, offer.ID) != nil {
					http.Error(w, "报价对应的制作服务暂不可用", http.StatusServiceUnavailable)
					return
				}
				var job *Job
				if limit == nil {
					job, err = budget.Confirm(r.Context(), owner, offer.ID)
				} else {
					job, err = budget.confirmWithLimit(r.Context(), owner, offer.ID, limit)
				}
				if err != nil {
					switch {
					case errors.Is(err, errReplicaLimit), limit != nil && errors.Is(err, ErrInvalid):
						writeReplicaLimitError(w, err)
					case errors.Is(err, ErrTooManyActive):
						w.Header().Set("Retry-After", "30")
						http.Error(w, "当前账号排队或制作中的任务过多，请稍后再试", http.StatusTooManyRequests)
					case errors.Is(err, creativestudio.ErrInsufficientCredits):
						http.Error(w, "积分不足，请联系运营人员", http.StatusPaymentRequired)
					case errors.Is(err, ErrNotFound):
						http.NotFound(w, r)
					case errors.Is(err, ErrConflict):
						http.Error(w, "报价已过期或模型配置已变化，请重新报价", http.StatusConflict)
					default:
						http.Error(w, "确认失败，请稍后重试", http.StatusInternalServerError)
					}
					return
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusAccepted)
				writeJSON(w, map[string]any{"job": job})
				return
			}
			if available == nil {
				http.Error(w, "制作服务暂不可用", http.StatusServiceUnavailable)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, (1<<20)+4096)
			defer r.Body.Close()
			var input struct {
				Kind  string          `json:"kind"`
				Input json.RawMessage `json:"input"`
			}
			dec := json.NewDecoder(r.Body)
			dec.DisallowUnknownFields()
			if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
				http.Error(w, "任务参数无效", 400)
				return
			}
			if !validKinds[input.Kind] || available(r.Context(), input.Kind) != nil {
				http.Error(w, "制作服务暂不可用", 503)
				return
			}
			quote, lines, err := budget.Quote(r.Context(), owner, input.Kind, input.Input)
			if err != nil {
				var validation *sub2APIVideoValidationError
				if errors.As(err, &validation) {
					http.Error(w, "无法生成报价："+validation.Error(), http.StatusBadRequest)
					return
				}
				if input.Kind == "mediakit" {
					if _, _, e := mediakit.Parse(input.Input); e != nil {
						http.Error(w, e.Error(), 400)
						return
					}
				}
				http.Error(w, "无法生成报价，请检查素材、参数与模型配置", http.StatusBadRequest)
				return
			}
			if quoteChecks[0](r.Context(), owner, quote.ID) != nil {
				http.Error(w, "报价对应的制作服务暂不可用", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			writeQuote(w, quote, lines)
			return
		}
		if strings.HasPrefix(path, "/") && r.Method == http.MethodGet {
			parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
			if len(parts) > 2 || len(parts) == 2 && parts[1] != "history" {
				http.NotFound(w, r)
				return
			}
			job, err := q.Get(r.Context(), owner, parts[0])
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if len(parts) == 2 {
				events, err := q.History(r.Context(), owner, job.ID)
				if err != nil {
					http.NotFound(w, r)
					return
				}
				// Upstream identifiers are used only by server-side recovery.
				for i := range events {
					events[i].ExternalID = ""
				}
				steps, err := q.StepHistory(r.Context(), owner, job.ID)
				if err != nil {
					http.Error(w, "阶段记录暂不可用", http.StatusInternalServerError)
					return
				}
				writeJSON(w, map[string]any{"events": events, "steps": steps})
				return
			}
			var result any
			if job.Status == "completed" && json.Valid([]byte(job.Output)) {
				_ = json.Unmarshal([]byte(job.Output), &result)
			}
			if job.Kind == mediakit.Stage {
				result, err = q.mediaResult(r.Context(), job)
				if err != nil {
					http.Error(w, "视频结果读取失败", 500)
					return
				}
			}
			resume := ResumePreview{}
			if job.Kind == "ad-reference" && job.Status == "failed" && budget != nil {
				if preview, previewErr := budget.ResumePreview(r.Context(), owner, job.ID); previewErr == nil {
					resume = preview
				}
			}
			views := buildJobViews(r.Context(), q, owner, []Job{*job})
			shots := replicaShotsFromInput(job.Input)
			candidates := []replicaAsset{}
			if len(shots) > 0 && budget != nil {
				candidates, err = budget.replicaAssets(r.Context(), job, shots)
				if err != nil {
					http.Error(w, "无法加载镜头版本", http.StatusInternalServerError)
					return
				}
			}
			writeJSON(w, map[string]any{
				"replicaShots": shots, "replicaAssets": candidates,
				"job":          views[0],
				"result":       result,
				"inputSummary": safeInputSummary(job.Kind, job.Input),
				"resume":       resume,
			})
			return
		}
		http.NotFound(w, r)
	}), nil
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

// Only known resource fields are interpreted; executors must revalidate the
// complete typed request and every generated resource before each stage.
func inputReferences(raw json.RawMessage) ([]string, error) {
	var v struct {
		editLayers
		ProductRefs     []string      `json:"productRefs"`
		AvatarRef       string        `json:"avatarRef"`
		ExistingImage   string        `json:"existingImage"`
		ReferenceVideo  string        `json:"referenceVideo"`
		ReferenceVideos []string      `json:"referenceVideos"`
		AudioRefs       []string      `json:"audioRefs"`
		Existing        DramaExisting `json:"existing"`
	}
	if json.Unmarshal(raw, &v) != nil || len(v.ProductRefs) > 4 || len(v.ReferenceVideos) > 5 || len(v.AudioRefs) > 4 || len(v.Existing.Characters) > 12 || len(v.Existing.Shots) > 24 {
		return nil, ErrInvalid
	}
	refs := append([]string{}, v.ProductRefs...)
	refs = append(refs, v.ReferenceVideos...)
	refs = append(refs, v.AudioRefs...)
	for _, x := range []string{v.Mask, v.Correction, v.AvatarRef, v.ExistingImage, v.ReferenceVideo, v.Existing.Scene} {
		if x != "" {
			refs = append(refs, x)
		}
	}
	for _, x := range v.Existing.Characters {
		if x != "" {
			refs = append(refs, x)
		}
	}
	for _, x := range v.Existing.Shots {
		if x != "" {
			refs = append(refs, x)
		}
	}
	for _, x := range refs {
		if !identity.MatchString(x) {
			return nil, ErrInvalid
		}
	}
	return refs, nil
}
