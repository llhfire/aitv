package creativepreview

import (
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"infinite-canvas/backend/internal/commerce"
	"infinite-canvas/backend/internal/mediatools"
)

const (
	commerceMaxRawVideos = 20
	commerceMaxHookItems = 5
)

func commerceMediaFileExtension(mimeType, kind string) string {
	mime := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "video/quicktime":
		return ".mov"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wav", "audio/wave", "audio/x-wav":
		return ".wav"
	case "audio/mp4":
		return ".m4a"
	}
	if kind == "image" {
		return ".png"
	}
	if kind == "audio" {
		return ".wav"
	}
	return ".mp4"
}

func (s *Server) commerceAnalyzeRaw(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		RawVideoIDs []string `json:"rawVideoIds"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	ids := make([]string, 0, len(payload.RawVideoIDs))
	seen := map[string]bool{}
	for _, raw := range payload.RawVideoIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		if !canvasID.MatchString(id) {
			previewError(w, http.StatusBadRequest, "invalid_params", "实拍素材 ID 无效")
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		previewError(w, http.StatusBadRequest, "invalid_params", "请选择至少一条实拍素材")
		return
	}
	if len(ids) > commerceMaxRawVideos {
		previewError(w, http.StatusBadRequest, "invalid_params", "实拍素材数量超出限制（最多 20 条）")
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	ctx := r.Context()
	if len(project.Storyboard) == 0 {
		previewError(w, http.StatusBadRequest, "storyboard_missing", "请先选择脚本版本生成分镜")
		return
	}
	mediaStore, ok := s.canvasMediaStore(w)
	if !ok {
		return
	}
	resourceMimes := make(map[string]string, len(ids))
	for index, id := range ids {
		res, err := mediaStore.LookupResource(ctx, owner, id)
		if err != nil || res == nil || res.UserID != owner || res.ID != id {
			previewError(w, http.StatusNotFound, "resource_not_found", fmt.Sprintf("第 %d 条实拍素材不存在或无权访问", index+1))
			return
		}
		if res.Kind != "video" {
			previewError(w, http.StatusBadRequest, "invalid_media", fmt.Sprintf("第 %d 条素材不是视频，实拍素材仅支持视频", index+1))
			return
		}
		resourceMimes[id] = res.MimeType
	}
	// Persist the selected raw clips before running the slow analysis so the
	// project records the user's choice even if a later media job fails.
	project.RawVideoIDs = ids
	if _, err := s.commerceStore.UpdateProject(ctx, owner, project); err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	release, ok := acquireCreativeToolJob(w)
	if !ok {
		return
	}
	defer release()
	objects, ok := s.creativeToolObjects(w)
	if !ok {
		return
	}
	tmpDir, ok := createCreativeToolTempDir(w)
	if !ok {
		return
	}
	defer os.RemoveAll(tmpDir)
	asrCfg, _, asrOK := s.resolveCreativeASRConfig(ctx, "")
	var rawSegments []commerce.TranscriptSegment
	var pauses []commerce.EDLRemovedSegment
	for index, id := range ids {
		if ctx.Err() != nil {
			writeCreativeToolProcessError(w, ctx.Err(), "request_cancelled", "请求已取消")
			return
		}
		ext := commerceMediaFileExtension(resourceMimes[id], "video")
		videoPath := filepath.Join(tmpDir, fmt.Sprintf("raw-%d%s", index+1, ext))
		if _, err := s.downloadCreativeToolMedia(ctx, objects, owner, id, []string{"video"}, creativeToolMaxVideoBytes, videoPath); err != nil {
			writeCreativeToolDownloadError(w, err, "实拍素材仅支持视频")
			return
		}
		speechSegs, _, err := mediatools.DetectSpeechSegments(ctx, videoPath, mediatools.VADOptions{})
		if err != nil {
			writeCreativeToolProcessError(w, err, "vad_failed", "人声检测失败")
			return
		}
		for i := 1; i < len(speechSegs); i++ {
			if start, end := speechSegs[i-1].EndMs, speechSegs[i].StartMs; end > start {
				pauses = append(pauses, commerce.EDLRemovedSegment{SourceResourceID: id, StartMs: start, EndMs: end, Reason: "silence"})
			}
		}
		transcript := make([]commerce.TranscriptSegment, 0, len(speechSegs))
		if asrOK {
			audioPath, extractErr := extractCreativeAudioTrack(ctx, videoPath, filepath.Join(tmpDir, fmt.Sprintf("raw-%d-16k.wav", index+1)))
			if extractErr != nil {
				writeCreativeToolProcessError(w, extractErr, "audio_extract_failed", "实拍音频提取失败")
				return
			}
			audioFile, openErr := os.Open(audioPath)
			if openErr != nil {
				previewError(w, http.StatusInternalServerError, "resource_read_failed", "音频读取失败")
				return
			}
			result, transcribeErr := mediatools.TranscribeAudio(ctx, nil, asrCfg, filepath.Base(audioPath), audioFile)
			_ = audioFile.Close()
			if transcribeErr != nil {
				if ctx.Err() != nil {
					writeCreativeToolProcessError(w, ctx.Err(), "request_cancelled", "请求已取消")
					return
				}
				previewError(w, http.StatusBadGateway, "asr_failed", commerceAIErrorMessage("实拍语音转写失败", transcribeErr))
				return
			}
			asrSegments := result.Segments
			if len(asrSegments) == 0 || (len(asrSegments) == 1 && strings.TrimSpace(result.Text) != "") {
				if strings.TrimSpace(result.Text) != "" {
					asrSegments = mediatools.DistributeTranscriptToSpeech(result.Text, speechSegs)
				}
			}
			for _, segment := range asrSegments {
				text := strings.TrimSpace(segment.Text)
				if text == "" {
					continue
				}
				startMs := int64(math.Round(segment.Start * 1000))
				endMs := int64(math.Round(segment.End * 1000))
				if startMs < 0 {
					startMs = 0
				}
				if endMs <= startMs {
					endMs = startMs + 500
				}
				transcript = append(transcript, commerce.TranscriptSegment{
					ResourceID: id, StartMs: startMs, EndMs: endMs, Text: text,
				})
			}
		}
		if len(transcript) == 0 {
			for _, segment := range speechSegs {
				transcript = append(transcript, commerce.TranscriptSegment{
					ResourceID: id, StartMs: segment.StartMs, EndMs: segment.EndMs,
				})
			}
		}
		rawSegments = append(rawSegments, transcript...)
	}
	var llm commerce.TextCompleter
	if completer, err := s.commerceTextCompleter(ctx); err == nil {
		llm = completer
	}
	edl, err := commerce.AlignTranscriptToStoryboard(ctx, llm, project.Storyboard, ids, rawSegments, nil)
	if err != nil {
		if ctx.Err() != nil {
			writeCreativeToolProcessError(w, ctx.Err(), "request_cancelled", "请求已取消")
			return
		}
		previewError(w, http.StatusBadGateway, "alignment_failed", commerceAIErrorMessage("剪辑脚本对齐失败", err))
		return
	}
	edl.CutPauses(pauses)
	project.EDL = normalizeCommerceEDL(edl, false)
	saved, err := s.commerceStore.UpdateProject(ctx, owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}

func (s *Server) commerceSaveEDL(w http.ResponseWriter, r *http.Request, owner, projectID string) {
	var payload struct {
		EDL *commerceEDLPayload `json:"edl"`
	}
	if !decodeCommerceBody(w, r, &payload) {
		return
	}
	if payload.EDL == nil {
		previewError(w, http.StatusBadRequest, "invalid_params", "缺少剪辑脚本数据")
		return
	}
	project, found := s.loadCommerceProject(w, r, owner, projectID)
	if !found {
		return
	}
	project.EDL = commerceEDLFromPayload(*payload.EDL, true)
	saved, err := s.commerceStore.UpdateProject(r.Context(), owner, project)
	if err != nil {
		writeCommerceStoreError(w, err)
		return
	}
	mediaOK(w, commerceProjectToDTO(saved))
}
