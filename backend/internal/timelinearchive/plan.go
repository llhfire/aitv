// Package timelinearchive collects original media without rendering the timeline.
package timelinearchive

import (
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"infinite-canvas/backend/internal/cut"
	"infinite-canvas/backend/internal/editing"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/timelinesources"
)

type File struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type Plan struct {
	Name       string `json:"name"`
	Files      []File `json:"files"`
	MediaBytes int64  `json:"mediaBytes"`
	Manifest   string `json:"manifest"`
	SRT        string `json:"srt,omitempty"`
	Text       string `json:"text,omitempty"`
}

func cleanTitle(raw, fallback string) string {
	if strings.Contains(raw, "://") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "data:") {
		return fallback
	}
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, raw)
	runes := []rune(name)
	name = strings.Trim(string(runes[:min(48, len(runes))]), " ._")
	if name == "" {
		return fallback
	}
	return name
}

type lookup struct {
	resources timelinesources.OwnedReadyResourceLookup
	ready     map[string]*model.Resource
}

func (l lookup) OwnedReadyResource(owner, id string) (*model.Resource, error) {
	if res := l.ready[id]; res != nil {
		return res, nil
	}
	res, err := l.resources.OwnedReadyResource(owner, id)
	if err != nil || res == nil || res.UserID != owner || res.ID != id || res.Status != model.ResourceStatusReady || res.Size <= 0 {
		return nil, &timelinesources.Error{Kind: timelinesources.KindPreconditionFailed, Reason: "timeline_source_not_ready", Message: "原文件不存在、尚未就绪或无权访问"}
	}
	l.ready[id] = res
	return res, nil
}

// Prepare snapshots only selected files and portable metadata. Media URLs, node
// contents and storage credentials never enter the archive or the queued job.
func Prepare(owner string, doc map[string]any, project editing.Project, resources timelinesources.OwnedReadyResourceLookup) (Plan, error) {
	title, _ := doc["title"].(string)
	plan := Plan{Name: cleanTitle(title, "时间线") + "-素材包.zip"}
	tracks := map[string]editing.Track{}
	for _, t := range project.Tracks {
		tracks[t.ID] = t
	}
	names := map[string]string{}
	for _, node := range timelinesources.CanvasNodes(doc) {
		data, _ := node.(map[string]any)
		id, _ := data["id"].(string)
		if id != "" {
			names[id], _ = data["title"].(string)
		}
	}
	media := editing.Project{Version: project.Version}
	var subtitles []editing.Subtitle
	clips := slices.Clone(project.Clips)
	slices.SortStableFunc(clips, func(a, b editing.Clip) int {
		return cmp.Compare(a.StartMs, b.StartMs)
	})
	for _, clip := range clips {
		track := tracks[clip.TrackID]
		if clip.Kind == "text" || (track.Visible != nil && !*track.Visible) || (clip.Kind == editing.KindAudio && track.Muted) || clip.DurationMs <= 0 {
			continue
		}
		if clip.StartMs < 0 || clip.DurationMs > editing.MaxDurationMs || clip.StartMs > editing.MaxDurationMs-clip.DurationMs {
			return plan, errors.New("时间线片段时间无效")
		}
		if clip.Kind == editing.KindSubtitle {
			if text := strings.TrimSpace(clip.Text); text != "" {
				subtitles = append(subtitles, editing.Subtitle{StartMs: clip.StartMs, DurationMs: clip.DurationMs, Text: text})
			}
			continue
		}
		speed := cut.Speed(clip.Speed)
		if clip.SourceStartMs < 0 || clip.SourceStartMs > editing.MaxDurationMs || clip.Speed < 0 || speed < editing.MinSpeed || speed > editing.MaxSpeed {
			return plan, errors.New("素材入点或倍速无效")
		}
		clip.Title = cleanTitle(clip.Title, cleanTitle(names[clip.NodeID], fmt.Sprintf("片段%d", len(media.Clips)+1)))
		media.Clips = append(media.Clips, clip)
	}
	if len(media.Clips) == 0 && len(subtitles) == 0 {
		return plan, errors.New("时间线没有可打包的素材或字幕")
	}
	cache := lookup{resources: resources, ready: make(map[string]*model.Resource)}
	if _, err := timelinesources.Resolve(owner, doc, &media, timelinesources.Ports{Resources: cache}, timelinesources.Options{}); err != nil {
		var sourceErr *timelinesources.Error
		if errors.As(err, &sourceErr) && sourceErr.ClipNumber > 0 && sourceErr.ClipNumber <= len(media.Clips) {
			sourceErr.Message = fmt.Sprintf("第 %d 个片段「%s」：%s", sourceErr.ClipNumber, media.Clips[sourceErr.ClipNumber-1].Title, sourceErr.Message)
		}
		return plan, err
	}
	plan.SRT = editing.BuildSubtitleSRT(subtitles)
	var script strings.Builder
	for _, sub := range subtitles {
		script.WriteString(sub.Text + "\n")
	}
	plan.Text = script.String()
	err := plan.collectMedia(media.Clips, tracks, cache.ready)
	return plan, err
}

// Each resource gets one numbered path. Each use retains its own edit points.
func (p *Plan) collectMedia(clips []editing.Clip, tracks map[string]editing.Track, ready map[string]*model.Resource) error {
	var manifest strings.Builder
	manifest.WriteString("\uFEFF")
	writer := csv.NewWriter(&manifest)
	writer.UseCRLF = true
	_ = writer.Write([]string{"序号", "文件", "轨道", "时间线起点(ms)", "时间线终点(ms)", "原始入点(ms)", "原始出点(ms)", "倍速", "音量", "轨道静音"})
	paths := map[string]string{}
	counters := map[string]int{}
	folders := map[string]string{"video": "视频", "audio": "音频", "image": "图片"}
	for index, clip := range clips {
		id := clip.DirectMedia.ID
		if _, seen := paths[id]; !seen {
			res := ready[id]
			folder := folders[clip.DirectMedia.Kind]
			ext := editing.ExtensionForMIME(res.MimeType)
			if ext == "" {
				ext = ".bin"
			}
			counters[folder]++
			path := fmt.Sprintf("%s/%03d_%s%s", folder, counters[folder], strings.TrimSuffix(clip.Title, ext), ext)
			paths[id] = path
			p.Files = append(p.Files, File{ID: id, Path: path, Size: res.Size})
			p.MediaBytes += res.Size
		}
		track := tracks[clip.TrackID]
		label := cleanTitle(track.Label, cleanTitle(clip.TrackID, folders[clip.Kind]))
		if strings.IndexAny(strings.TrimSpace(label), "=+-@") == 0 {
			label = "'" + label
		}
		in, out := "", ""
		if clip.Kind != editing.KindImage {
			in = fmt.Sprint(clip.SourceStartMs)
			out = fmt.Sprint(clip.SourceStartMs + cut.SourceDuration(clip.DurationMs, clip.Speed))
		}
		_ = writer.Write([]string{
			strconv.Itoa(index + 1), paths[id], label, fmt.Sprint(clip.StartMs), fmt.Sprint(clip.StartMs + clip.DurationMs),
			in, out, fmt.Sprint(cut.Speed(clip.Speed)), fmt.Sprint(clip.Volume), strconv.FormatBool(track.Muted),
		})
	}
	writer.Flush()
	p.Manifest = manifest.String()
	return writer.Error()
}
