package oneclick

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const replicaEvidence = "product_tracks"

// Persist the geometry with the exact job and input frames. An approved
// keyframe must not be interpreted against a new tracking pass on resume.
type replicaTrackRecord struct {
	Shot     int
	Start    int
	Indices  []int
	Bases    []string
	Product  string
	Tracking ReplicaTracking
	Targets  []int `json:",omitempty"`
}

func (r replicaTrackRecord) description() string {
	var b strings.Builder
	fmt.Fprintf(&b, "原镜头 %02d 商品跟踪", r.Shot)
	for i, f := range r.Tracking.Frames {
		if i >= len(r.Indices) {
			return "商品跟踪记录不完整"
		}
		fmt.Fprintf(&b, " · %.3fs %d件", float64(r.Start+r.Indices[i])/editFPS, len(f.Items))
		for _, v := range f.Items {
			fmt.Fprintf(&b, " #%d %s（%s）", v.ID, v.Anchor, v.position())
			if v.Reappeared {
				b.WriteString("重新入画")
			}
		}
	}
	if parts := r.Tracking.PartRules(); parts != "" {
		b.WriteString("\n" + parts)
	}
	for k, pos := range r.Targets {
		if pos < 0 || pos >= len(r.Indices) {
			return "参考帧记录不完整"
		}
		fmt.Fprintf(&b, " · 目标图%d取自原片%.3fs", k+1, float64(r.Start+r.Indices[pos])/editFPS)
	}
	return b.String()
}

// Revalidate every saved frame against one owned input. A caption detector
// upgrade may find previously missed text. Only an edit with a saved result or receipt may
// then use the original frames, and only if the entire saved set matches.
func (e *Executor) replicaBases(ctx context.Context, job *Job, sh ReplicaShot, product, original, cleaned string, count int) ([]int, []string, *ReplicaTracking, error) {
	var rows []HistoryRecord
	db := e.Queue.db.WithContext(ctx)
	stage := fmt.Sprintf("reference-review-%02d", sh.Index)
	if err := db.Where("owner=? AND job_id=? AND stage=? AND status=?", job.Owner, job.ID, stage, replicaEvidence).Limit(2).Find(&rows).Error; err != nil {
		return nil, nil, nil, ErrSubmissionUncertain
	}
	media := e.Composer.(replicaEnhancedMedia)
	frames := sh.EndFrame - sh.StartFrame
	var saved replicaTrackRecord
	var indices []int
	mismatch := replicaFail("关键帧与原商品跟踪记录不一致，请核对镜头")
	if len(rows) > 0 {
		if len(rows) != 1 || json.Unmarshal([]byte(rows[0].Message), &saved) != nil ||
			saved.Shot != sh.number() || saved.Start != sh.StartFrame || saved.Product != product ||
			(len(saved.Indices) != count && len(saved.Indices) != min(frames, replicaMaxTrackFrames)) || len(saved.Bases) != len(saved.Indices) || saved.Tracking.Validate(len(saved.Indices)) != nil {
			return nil, nil, nil, mismatch
		}
		indices = saved.Indices
		saved.Tracking.frozenTargets = saved.Targets
		if len(saved.Targets) > 0 && len(saved.Tracking.targetPositions(indices, sh.imageCount())) != sh.imageCount() {
			return nil, nil, nil, mismatch
		}
		count = len(indices)
	} else {
		var err error
		if scanner, ok := media.(replicaRiskMedia); ok && sh.imageCount() > 0 {
			count = min(frames, replicaMaxTrackFrames)
			indices, err = scanner.ReplicaRiskFrames(ctx, job.Owner, job.ID, cleaned, frames, count)
			if len(indices) < 2 || indices[0] != 0 || indices[len(indices)-1] != frames-1 {
				return nil, nil, nil, replicaFail("首尾帧观察不完整，未提交生成")
			}
		} else {
			indices, err = media.ReplicaKeyframes(ctx, job.Owner, job.ID, cleaned, frames, count)
		}
		if err != nil || len(indices) != count {
			return nil, nil, nil, replicaFail("未提取到足够的有效动作关键帧")
		}
	}
	for k, f := range indices {
		if f < 0 || f >= frames || k > 0 && f <= indices[k-1] {
			return nil, nil, nil, replicaFail("关键帧超出有效镜头范围")
		}
	}
	extract := func(input string) ([]string, error) {
		bases := make([]string, count)
		for k, f := range indices {
			id, err := media.ReplicaFrame(ctx, job.Owner, job.ID, input, f)
			if err != nil || !identity.MatchString(id) {
				return nil, replicaFail("关键帧提取失败")
			}
			bases[k] = id
		}
		return bases, nil
	}
	bases, err := extract(cleaned)
	if err != nil || len(rows) == 0 {
		return indices, bases, nil, err
	}
	if !slices.Equal(bases, saved.Bases) && sh.Mode == "edit" && sh.Captions && original != cleaned {
		var step Step
		name := fmt.Sprintf("replica-video-%02d", sh.Index)
		if err := db.Where("owner=? AND job_id=? AND name=?", job.Owner, job.ID, name).Limit(1).Find(&step).Error; err != nil {
			return nil, nil, nil, ErrSubmissionUncertain
		}
		ready := step.Status == "ready" && identity.MatchString(step.ResourceID)
		pollable := step.Status == "submitted" && externalIdentity.MatchString(step.ExternalID)
		if ready || pollable {
			bases, err = extract(original)
			if err != nil {
				return nil, nil, nil, err
			}
		}
	}
	if !slices.Equal(bases, saved.Bases) {
		return nil, nil, nil, mismatch
	}
	return indices, bases, &saved.Tracking, nil
}

func (e *Executor) trackNewShot(ctx context.Context, job *Job, sh ReplicaShot, indices []int, bases []string, product, brief string) (ReplicaTracking, error) {
	t, err := e.EditReviewer.(replicaInspector).TrackReplicaProducts(ctx, job.Owner, bases, product, brief)
	if err != nil || t.Validate(len(bases)) != nil || t.Summary() == "" {
		return ReplicaTracking{}, replicaFail(fmt.Sprintf("原镜头 %02d 未能确认商品位置或身份，未提交本镜生成", sh.number()))
	}
	targets := t.targetPositions(indices, sh.imageCount())
	if len(targets) != sh.imageCount() {
		return ReplicaTracking{}, replicaFail("可见商品的有效姿态不足，未提交参考图或视频生成")
	}
	data, err := json.Marshal(replicaTrackRecord{Targets: targets, Shot: sh.number(), Start: sh.StartFrame, Indices: indices, Bases: bases, Product: product, Tracking: t})
	if err != nil || e.logReview(ctx, job, sh.Index-1, replicaEvidence, string(data)) != nil {
		return ReplicaTracking{}, ErrSubmissionUncertain
	}
	return t, nil
}

// Use the original frame as the spatial reference even for mirrored selfies.
// Give the renderer visible extents rather than inferring the size of a hidden box.
func trackedPrompt(prefix string, t ReplicaTracking, indices []int, selected int) string {
	for _, detailed := range []bool{true, false} {
		prompt := prefix + trackInstruction(t, indices, selected, detailed)
		if ValidEditPrompt(prompt, "") {
			return prompt
		}
	}
	// Never drop an item or truncate an instruction in the middle of a shot.
	return ""
}

func trackInstruction(t ReplicaTracking, indices []int, selected int, detailed bool) string {
	var b strings.Builder
	if detailed {
		b.WriteString("\n以观众看到的画面为准，人物左右手不等于画面左右。位置从左上角起算，中心与宽高均按画面宽高的百分比估计，仅指可见部分。跟随原手势和倾角，不换手、不为展示商标摆正或放大商品。保留遮挡，不要把坐标、编号和框线画到画面上。")
	}
	for i, frame := range t.Frames {
		if selected >= 0 && selected != i {
			continue
		}
		fmt.Fprintf(&b, "\n%.3f秒，%s，可见%d件。", float64(indices[i])/editFPS, frame.Pose, len(frame.Items))
		for _, item := range frame.Items {
			fmt.Fprintf(&b, "#%d %s位于%s", item.ID, item.Anchor, item.position())
			if detailed {
				box := item.Box
				fmt.Fprintf(&b, "（中心%.1f%%,%.1f%%，宽%.1f%%高%.1f%%）",
					float64(box[0]+box[2])/20, float64(box[1]+box[3])/20, float64(box[2]-box[0])/10, float64(box[3]-box[1])/10)
			}
			fmt.Fprintf(&b, "，%s，遮挡%s。", item.editFace(t.Parts, frame.Frame), item.Occlusion)
			if id := frame.pressedWithin(item); id != 0 {
				fmt.Fprintf(&b, "#%d仍在#%d范围内，保持原有按压和遮挡，禁止移开并排展示或露出被挡部位。", item.ID, id)
			}
			item.writeContactRules(&b, t.Parts, frame.Frame)
			for _, part := range t.Parts {
				if part.visibleAt(frame.Frame, item.ID) {
					if part.hasPrint() && !part.printVisible(frame.Frame, item) {
						b.WriteString(part.viewRule(frame.Frame, item) + "。")
					} else {
						b.WriteString("可见" + part.Name + "。")
					}
				}
			}
			if item.Reappeared {
				b.WriteString("重新入画时仍须保留新设计。")
			}
		}
	}
	return b.String()
}

// Preserve overlap only where the pose documents pressure and the smaller
// visible region is fully contained. Never infer depth from overlap alone.
func (frame ReplicaTrackFrame) pressedWithin(item ReplicaTrackItem) int {
	if !strings.ContainsAny(item.Occlusion+item.Face+frame.Pose, "按压贴蘸") {
		return 0
	}
	a := item.Box
	for _, other := range frame.Items {
		b := other.Box
		if item.ID != other.ID && a != b && a[0] >= b[0] && a[1] >= b[1] && a[2] <= b[2] && a[3] <= b[3] {
			return other.ID
		}
	}
	return 0
}

// A full frame protects timing, hands, motion and surroundings. The paired
// original-resolution crops protect product identity. Both gates must pass.
func (e *Executor) checkTrackedCandidate(ctx context.Context, r ReplicaDetailRequest, full func() (EditReviewResult, error)) (EditReviewResult, error) {
	type result struct {
		v   EditReviewResult
		err error
	}
	detail := make(chan result, 1)
	go func() {
		v, err := e.EditReviewer.(replicaInspector).ReviewReplicaDetail(ctx, r)
		detail <- result{v, err}
	}()
	whole, err := full()
	local := <-detail
	var issues []string
	add := func(label string, v EditReviewResult, err error) {
		if info := completedReview(err); info != "" {
			issues = append(issues, label+info)
		}
		var reason inspectionFailure
		switch {
		case errors.Is(err, errDetailTarget):
			issues = append(issues, label+errDetailTarget.Error())
		case errors.As(err, &reason):
			issues = append(issues, label+reason.Error())
		case errors.Is(err, errInspectionIncomplete):
			issues = append(issues, label+"逐项证据缺失或格式无效")
		case errors.Is(err, errInspectionServiceTimeout):
			issues = append(issues, label+errInspectionServiceTimeout.Error())
		case errors.Is(err, context.Canceled):
			issues = append(issues, label+"复核已取消")
		case errors.Is(err, context.DeadlineExceeded):
			issues = append(issues, label+"复核超时")
		case err != nil || !v.Passed && len(v.Issues) == 0:
			issues = append(issues, label+"未能确认，请复核")
		case len(v.Issues) > 0:
			issues = append(issues, label+truncateUTF8(strings.Join(v.Issues, "、"), 1850))
		}
	}
	add("全画面 · ", whole, err)
	add("商品局部 · ", local.v, local.err)
	if len(issues) == 0 && ctx.Err() != nil {
		add("", EditReviewResult{}, ctx.Err())
	}
	return EditReviewResult{Passed: len(issues) == 0, Issues: issues}, nil
}
