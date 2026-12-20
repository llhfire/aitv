package oneclick

import (
	"context"
	"fmt"
	"strings"
)

type replicaEnhancedMedia interface {
	replicaMedia
	ReplicaKeyframes(context.Context, string, string, string, int, int) ([]int, error)
	ReplicaCaptionWindows(context.Context, string, string, int) ([]EditWindow, error)
	CleanReplicaCaptions(context.Context, string, string, string, int) (string, bool, error)
	RestoreReplicaCaptions(context.Context, string, string, string, string, int) (string, error)
}
type replicaCropMedia interface {
	ReplicaPartCrop(context.Context, string, string, string, ReplicaPart) (string, error)
}
type replicaInspector interface {
	TrackReplicaProducts(context.Context, string, []string, string, string) (ReplicaTracking, error)
	ReviewReplicaDetail(context.Context, ReplicaDetailRequest) (EditReviewResult, error)
	ReadReplicaCaptions(context.Context, string, []string) ([]string, error)
	ReviewReplicaVideo(context.Context, EditReviewRequest) (EditReviewResult, error)
	ReviewReplicaKeyframe(context.Context, string, string, string, string, string) (EditReviewResult, error)
}

type replicaKey struct {
	frame       int
	base, image string
}
type replicaTake struct {
	source, brief, motion string
	keys                  []replicaKey
	cleaned, barsOnly     bool
	tracking              ReplicaTracking
	indices               []int
}

// A catalog photo identifies the design. The moving source establishes
// how the real object is being used, even when its pose differs.
const replicaUseState = "商品图只决定外观。原片决定使用状态与朝向，包括翻盖铰链和开启侧、泵头按压、撕口、取粉接触、膏体出料位置。画面中没有的动作和部件不得补画，商品图的闭合展示不能覆盖原片正在使用的状态。"

func (s ReplicaShot) number() int {
	if s.SourceIndex > 0 {
		return s.SourceIndex
	}
	return s.Index
}

func (e *Executor) prepareReplicaShot(ctx context.Context, job *Job, s ReplicaShot, source, product, brief, ratio string) (replicaTake, error) {
	t := replicaTake{source: source, brief: "只按指定范围更换可见商品外观。默认限于印刷，明确换款时按商品图换色和材质。仅在明确指定新形状时改变轮廓，保持原有握持点和占画尺度，完整清除被替换的旧包装。没有商品的区域保持原样。" + s.Note}
	media := e.Composer.(replicaEnhancedMedia)

	frames := s.EndFrame - s.StartFrame
	if s.Captions {
		cleaned, barsOnly, err := media.CleanReplicaCaptions(ctx, job.Owner, job.ID, source, frames)
		if err != nil || !identity.MatchString(cleaned) {
			return t, replicaFail("字幕分离失败，未提交本镜头")
		}
		t.source, t.cleaned, t.barsOnly = cleaned, cleaned != source, barsOnly
	}
	n := max(2, s.imageCount())
	if s.Mode == "edit" && frames > 6*editFPS {
		n = 3
	}
	indices, bases, prior, err := e.replicaBases(ctx, job, s, product, source, t.source, n)
	if err != nil {
		return t, err
	}
	i := s.Index - 1
	name := fmt.Sprintf("replica-prompt-%02d", s.Index)
	var count int64
	if err := e.Queue.db.WithContext(ctx).Model(&Step{}).Where("job_id=? AND owner=? AND name=?", job.ID, job.Owner, name).Count(&count).Error; err != nil {
		return t, ErrSubmissionUncertain
	}
	prompt := t.brief
	if count == 0 && t.cleaned {
		if err := e.recordCues(ctx, job, s, source, frames); err != nil {
			return t, err
		}
	}
	observe := t.brief
	request := s.Note
	if s.SourceIndex == 0 {
		observe += "\n本镜范围仅依据原画面和以下用户说明：" + truncateUTF8(brief, 9000)
		request = combineEditPrompt(s.Note, brief)
	}
	var tracking ReplicaTracking
	if prior != nil {
		tracking = *prior
	} else {
		tracking, err = e.trackNewShot(ctx, job, s, indices, bases, product, observe)
		if err != nil {
			return t, err
		}
	}
	t.tracking, t.indices = tracking, indices
	targets := tracking.targetPositions(indices, s.imageCount())
	if len(targets) != s.imageCount() {
		return t, replicaFail("参考图与有效商品姿态不匹配")
	}
	if parts := tracking.PartRules(); parts != "" {
		t.brief += "\n" + parts
		prompt += "\n" + parts
	}
	if s.SourceIndex == 0 {
		prompt += "\n仅提取以下要求中与本镜已编号实物有关的换款和保留要求。不得带入其他场景、背景商品或营销文案：" + truncateUTF8(brief, 6000)
	}
	prompt += fmt.Sprintf("\n原镜头 %02d 的顺序观察资料：%s", s.number(), tracking.Summary())
	direction, err := e.stage(ctx, job, name, "general_text", prompt, nil, 0, "", "")
	if err != nil {
		return t, err
	}
	caption := "保留原画面的字样与位置，不要新增文字。"
	if t.cleaned {
		caption = "保持无字幕画面。只保留原场景固有文字与商品印刷，不绘制字幕、水印、价格浮层。"
	}
	// Keep the shot-specific instruction in the audit too. An explicit
	// change of container must not be classified as accidental drift.
	t.brief += "\n本镜任务范围：" + truncateUTF8(direction, 2400)
	rules := t.brief + "\n商品图可见信息：" + tracking.Product + "\n" + caption + "\n" + replicaUseState + "\n按实际可见面匹配新设计，勿将正面图案复制到侧面。即使原片为镜像自拍，直接可见的新商标仍须与商品图字序、字形朝向一致，只随实物旋转和透视变化，禁止左右镜像或反字。不要翻转整幅画面。保留数量、相对尺寸、透视、接触位置和原始开合状态，手指遮挡、反光随动作变化。人物可见范围和画面四边保持原样。严禁从商品图引入场景或新增商品。"
	t.motion = fmt.Sprintf("视频1是唯一的动作和构图依据，图片1指定目标商品外观。从视频1首帧已有姿势直接开始，禁止补拍准备动作。逐帧保留眼睛、嘴形开合、托握手和另一只手的动作。按视频1的时间在前%.3f秒原速完成原有运动，后续仅保持最后一帧，不能把动作拉长到补尾区域。", float64(frames)/editFPS)
	if s.Mode == "edit" {
		t.motion = "直接编辑原视频，包装以外画面逐帧保留。整件换色时从首帧起覆盖所有可见侧壁、边缘和底座；快速翻转和短时遮挡期间也不得闪现原色或旧图案，保留真实反光。" + t.motion
	}
	for k, pos := range targets {
		at := float64(indices[pos]) / editFPS
		still := fmt.Sprintf("图1是当前时刻%.3f秒的原始画面，图2仅提供商品设计。严格以图1为准，不引入其他时刻的动作、商品和背景。保持图1的表情、嘴形和手势。\n%s", at, rules)
		refs := []string{bases[pos], product}
		if surface := tracking.hiddenSurfaceRules(pos, request); surface != "" {
			// Omit both the front photo and the shot-wide copy. They show a
			// different pose. Video and quality checks still use the product.
			refs = []string{bases[pos]}
			still = fmt.Sprintf("图1是当前时刻%.3f秒唯一的原始画面。人物、嘴形、手势、背景和画面四边保持原样。\n%s\n%s", at, caption, surface)
		} else if part, ok := tracking.FeaturedPart(pos + 1); ok {
			media, ok := e.Composer.(replicaCropMedia)
			if !ok {
				return t, replicaFail("缺少商品细节裁切服务")
			}
			crop, err := media.ReplicaPartCrop(ctx, job.Owner, job.ID, product, part)
			if err != nil || !identity.MatchString(crop) || crop == product || crop == bases[pos] {
				return t, replicaFail("商品细节参考图提取失败")
			}
			refs = append(refs, crop)
			still += fmt.Sprintf("\n图3是图2中商品#%d的%s局部放大。只用于核对字形与色彩，不复制其大小、角度、手势或背景。", part.ID, part.Name)
		}
		still += "\n只编辑图1当前可见部分。保持原有倾角和运动模糊，不要为了展示正面改变当前姿态。整件换色时，所有露出的侧壁、边缘和底座均须按指定颜色连贯替换，保留真实光影。"
		still = trackedPrompt(still, tracking, indices, pos)
		if still == "" {
			return t, replicaFail("参考图跟踪要求过长，请精简本镜说明")
		}
		img, err := e.stage(ctx, job, replicaImageName(i, k), "image_edit", still, refs, 0, ratio, "")
		if err != nil {
			return t, err
		}
		t.keys = append(t.keys, replicaKey{indices[pos], bases[pos], img})
		t.motion += fmt.Sprintf("图片%d对应%.3f秒，约束该姿态的商品部件外观，沿用视频1的动作和遮挡，不定格、不切镜。", k+2, at)
	}
	t.motion += "\n" + rules + "\n全程按握持、提绳和相对运动跟踪每件实物，前后交叉也不换号，任何可见面不得出现旧字，离镜头较远、面积较小或被挡住一部分的已编号商品也须同样替换。仅未编号的背景陈列品维持原样。"
	t.motion = trackedPrompt(t.motion, tracking, indices, -1)
	if t.motion == "" {
		return t, replicaFail("视频跟踪要求过长，请精简本镜说明")
	}
	return t, nil
}

func (e *Executor) recordCues(ctx context.Context, job *Job, s ReplicaShot, source string, frames int) error {
	media := e.Composer.(replicaEnhancedMedia)
	windows, err := media.ReplicaCaptionWindows(ctx, job.Owner, source, frames)
	msg := "原字幕按字形回填，文字未核实"
	if err == nil && len(windows) > 0 && len(windows) <= 12 {
		var ids []string
		for _, w := range windows {
			id, err := media.ReplicaFrame(ctx, job.Owner, job.ID, source, (w.StartFrame+w.EndFrame-1)/2)
			if err != nil {
				break
			}
			ids = append(ids, id)
		}
		if len(ids) == len(windows) {
			texts, err := e.EditReviewer.(replicaInspector).ReadReplicaCaptions(ctx, job.Owner, ids)
			if err == nil && len(texts) == len(windows) {
				var cues []string
				for k, w := range windows {
					text := strings.TrimSpace(texts[k])
					if text == "" {
						text = "待核实"
					}
					cues = append(cues, fmt.Sprintf("%.3f–%.3fs %s", float64(s.StartFrame+w.StartFrame)/editFPS, float64(s.StartFrame+w.EndFrame)/editFPS, text))
				}
				msg = strings.Join(cues, " / ")
			}
		}
	}
	if e.logReview(ctx, job, s.Index-1, "caption_timeline", fmt.Sprintf("原镜头 %02d 字幕识别 · %s", s.number(), msg)) != nil {
		return ErrSubmissionUncertain
	}
	return nil
}
