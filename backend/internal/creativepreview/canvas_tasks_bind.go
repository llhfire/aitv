package creativepreview

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"infinite-canvas/backend/internal/canvas"
	"infinite-canvas/backend/internal/kernel"
	"infinite-canvas/backend/internal/model"
)

const canvasTaskBindPath = "/api/ops/canvas.task.bind"

// serveCanvasAssets serves the minimal read-only asset endpoints that hydrate
// generated task results in the preview workspace. Generated resources are
// exposed under the "creative-res-" asset id prefix.
func (s *Server) serveCanvasAssets(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	lookup := path == "/api/assets/lookup" || path == "/api/assets/batch"
	parts := strings.Split(path, "/")
	item := len(parts) == 4 && parts[0] == "" && parts[1] == "api" && parts[2] == "assets" && canvasID.MatchString(parts[3])
	if !lookup && !item {
		return false
	}
	account, ok := s.authorizePreviewAccount(w, r)
	if !ok {
		return true
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if lookup {
		if r.Method != http.MethodPost {
			previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
			return true
		}
		if s.origin == "" || r.Header.Get("Origin") != s.origin {
			previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
			return true
		}
		s.lookupCanvasAssets(w, r, account.ID)
		return true
	}
	if r.Method == http.MethodPut {
		s.putCanvasAsset(w, r, account.ID, parts[3])
		return true
	}
	if r.Method != http.MethodGet {
		previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		return true
	}
	store, ok := s.canvasMediaStore(w)
	if !ok {
		return true
	}
	resourceID, valid := strings.CutPrefix(parts[3], canvasTaskAssetPrefix)
	if !valid || !canvasID.MatchString(resourceID) {
		previewError(w, http.StatusNotFound, "asset_not_found", "素材不存在")
		return true
	}
	res, err := store.LookupResource(r.Context(), account.ID, resourceID)
	if err != nil || res == nil || res.Status != model.ResourceStatusReady {
		previewError(w, http.StatusNotFound, "asset_not_found", "素材不存在")
		return true
	}
	mediaOK(w, map[string]any{"asset": canvasAssetFromResource(res)})
	return true
}

// putCanvasAsset acknowledges a workspace asset write receipt for the preview
// workspace. Resource backed assets must reference a ready resource owned by
// the current account.
func (s *Server) putCanvasAsset(w http.ResponseWriter, r *http.Request, userID, pathID string) {
	if s.origin == "" || r.Header.Get("Origin") != s.origin {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		Asset struct {
			ID       string `json:"id"`
			Kind     string `json:"kind"`
			Title    string `json:"title"`
			Category string `json:"category"`
			Status   string `json:"status"`
			Data     struct {
				StorageKey string `json:"storageKey"`
				URL        string `json:"url"`
				DataURL    string `json:"dataUrl"`
			} `json:"data"`
		} `json:"asset"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	if assetID := strings.TrimSpace(req.Asset.ID); assetID != "" && assetID != pathID {
		previewError(w, http.StatusBadRequest, "invalid_params", "素材 ID 与请求路径不一致")
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Asset.Kind))
	resourceID := ""
	if kind == "image" || kind == "video" || kind == "audio" {
		for _, raw := range []string{req.Asset.Data.StorageKey, req.Asset.Data.URL, req.Asset.Data.DataURL} {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			if id, ok := parseCanvasResourceRef(raw); ok {
				resourceID = id
				break
			}
		}
	}
	if resourceID == "" {
		if id, ok := strings.CutPrefix(pathID, canvasTaskAssetPrefix); ok && canvasID.MatchString(id) {
			resourceID = id
		}
	}
	if resourceID != "" {
		store, ok := s.canvasMediaStore(w)
		if !ok {
			return
		}
		res, err := store.LookupResource(r.Context(), userID, resourceID)
		if err != nil || res == nil || res.UserID != userID || res.Status != model.ResourceStatusReady {
			previewError(w, http.StatusNotFound, "asset_not_found", "素材不存在")
			return
		}
	}
	status := strings.TrimSpace(req.Asset.Status)
	if status == "" {
		status = "confirmed"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	receipt := map[string]any{
		"id":        pathID,
		"title":     req.Asset.Title,
		"category":  strings.TrimSpace(req.Asset.Category),
		"status":    status,
		"createdAt": now,
		"updatedAt": now,
	}
	mediaOK(w, map[string]any{"asset": receipt})
}

func (s *Server) lookupCanvasAssets(w http.ResponseWriter, r *http.Request, userID string) {
	store, ok := s.canvasMediaStore(w)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return
	}
	if len(req.IDs) > 100 {
		previewError(w, http.StatusBadRequest, "invalid_params", "素材查询数量超出限制")
		return
	}
	assets := []map[string]any{}
	for _, raw := range req.IDs {
		resourceID, valid := strings.CutPrefix(strings.TrimSpace(raw), canvasTaskAssetPrefix)
		if !valid || !canvasID.MatchString(resourceID) {
			continue
		}
		res, err := store.LookupResource(r.Context(), userID, resourceID)
		if err != nil || res == nil || res.Status != model.ResourceStatusReady {
			continue
		}
		assets = append(assets, canvasAssetFromResource(res))
	}
	mediaOK(w, map[string]any{"assets": assets})
}

func (s *Server) canvasMediaStore(w http.ResponseWriter) (creativeMediaStore, bool) {
	if s == nil || s.legacy == nil || s.legacy.signer == nil {
		previewError(w, http.StatusServiceUnavailable, "media_unavailable", "素材服务不可用")
		return nil, false
	}
	store, ok := s.legacy.signer.(creativeMediaStore)
	if !ok || store == nil {
		previewError(w, http.StatusServiceUnavailable, "media_unavailable", "素材服务不可用")
		return nil, false
	}
	return store, true
}

// canvasAssetFromResource builds the client asset record contract consumed by
// web/src/lib/asset-record.ts parseAssetRecord.
func canvasAssetFromResource(res *model.Resource) map[string]any {
	fileURL := "/api/resources/" + res.ID + "/file"
	storageKey := "resource:" + res.ID
	now := time.Now().UTC().Format(time.RFC3339)
	createdAt, updatedAt := now, now
	if !res.CreatedAt.IsZero() {
		createdAt = res.CreatedAt.UTC().Format(time.RFC3339)
	}
	if !res.UpdatedAt.IsZero() {
		updatedAt = res.UpdatedAt.UTC().Format(time.RFC3339)
	}
	size := canvasNonNegativeInt64(res.Size)
	kind := canvasAssetKind(res)
	title, coverURL := "", ""
	var data map[string]any
	switch kind {
	case "video":
		title = "生成视频"
		data = map[string]any{
			"url": fileURL, "storageKey": storageKey,
			"width": canvasNonNegativeInt(res.Width), "height": canvasNonNegativeInt(res.Height),
			"durationMs": canvasNonNegativeInt64(res.DurationMs), "bytes": size,
			"mimeType": canvasMediaMime(res.MimeType, "video", "video/mp4"),
		}
	case "audio":
		title = "生成音频"
		data = map[string]any{
			"url": fileURL, "storageKey": storageKey,
			"durationMs": canvasNonNegativeInt64(res.DurationMs), "bytes": size,
			"mimeType": canvasMediaMime(res.MimeType, "audio", "audio/mpeg"),
		}
	default:
		kind = "image"
		title = "生成图片"
		coverURL = fileURL
		data = map[string]any{
			"dataUrl": fileURL, "storageKey": storageKey,
			"width": canvasPositiveInt(res.Width, 1024), "height": canvasPositiveInt(res.Height, 1024),
			"bytes": size, "mimeType": canvasMediaMime(res.MimeType, "image", "image/png"),
		}
	}
	return map[string]any{
		"id": canvasTaskAssetID(res.ID), "kind": kind, "title": title, "coverUrl": coverURL,
		"tags": []string{"生成"}, "status": "confirmed", "source": "生成任务",
		"createdAt": createdAt, "updatedAt": updatedAt, "data": data,
	}
}

func canvasAssetKind(res *model.Resource) string {
	kind := strings.ToLower(strings.TrimSpace(res.Kind))
	if kind == "image" || kind == "video" || kind == "audio" {
		return kind
	}
	mime := strings.ToLower(strings.TrimSpace(strings.Split(res.MimeType, ";")[0]))
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	}
	return kind
}

func canvasMediaMime(raw, kind, fallback string) string {
	mime := strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
	if !strings.Contains(mime, "/") || strings.HasSuffix(mime, "/*") {
		return fallback
	}
	if strings.HasPrefix(mime, kind+"/") || mime == "application/octet-stream" {
		return mime
	}
	return fallback
}

func canvasNonNegativeInt(value int) int {
	if value < 0 {
		return 0
	}
	return value
}

func canvasPositiveInt(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func canvasNonNegativeInt64(value int64) int64 {
	if value < 0 {
		return 0
	}
	return value
}

// serveCanvasTaskBind binds a succeeded preview task output onto an existing
// canvas node through the mounted canvas runtime.
func (s *Server) serveCanvasTaskBind(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != canvasTaskBindPath {
		return false
	}
	account, ok := s.authorizePreviewAccount(w, r)
	if !ok {
		return true
	}
	if r.Method != http.MethodPost {
		previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
		return true
	}
	if s.origin == "" || r.Header.Get("Origin") != s.origin {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return true
	}
	rt := s.currentCanvas()
	if s.tasks == nil || s.tasks.db == nil || rt == nil {
		previewError(w, http.StatusServiceUnavailable, "canvas_unavailable", "画布服务不可用")
		return true
	}
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		OpID   string `json:"opId"`
		Params struct {
			CanvasID    string `json:"canvasId"`
			TaskID      string `json:"taskId"`
			NodeID      string `json:"nodeId"`
			OutputIndex int    `json:"outputIndex"`
		} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		previewError(w, http.StatusBadRequest, "invalid_request", "请求参数无效")
		return true
	}
	canvasID := strings.TrimSpace(req.Params.CanvasID)
	taskID := strings.TrimSpace(req.Params.TaskID)
	nodeID := strings.TrimSpace(req.Params.NodeID)
	outputIndex := req.Params.OutputIndex
	if canvasID == "" || taskID == "" || nodeID == "" || outputIndex < 0 {
		previewError(w, http.StatusBadRequest, "invalid_params", "绑定参数无效")
		return true
	}
	effectKey := fmt.Sprintf("attach-node:%s:%s:%d", taskID, nodeID, outputIndex)
	if req.OpID != "" && strings.TrimSpace(req.OpID) != effectKey {
		previewError(w, http.StatusBadRequest, "effect_identity_mismatch", "操作身份与任务绑定不匹配")
		return true
	}
	row, err := s.findCanvasTask(r.Context(), account.ID, taskID)
	if err != nil {
		previewError(w, http.StatusNotFound, "task_not_found", "任务不存在")
		return true
	}
	if row.Status != "succeeded" {
		previewError(w, http.StatusPreconditionFailed, "task_not_succeeded", "任务尚未成功完成")
		return true
	}
	if projectID := strings.TrimSpace(row.ProjectID); projectID != "" && projectID != canvasID {
		previewError(w, http.StatusConflict, "canvas_mismatch", "任务不属于当前画布")
		return true
	}
	patch := canvas.TaskOutputBind{
		CanvasID: canvasID, NodeID: nodeID, TaskID: taskID, OutputIndex: outputIndex, EffectKey: effectKey,
		TaskType: row.Type, TaskPrompt: row.Prompt, TaskModel: row.Model, PendingClientOperationID: row.ClientOperationID,
	}
	if row.CompletedAt != nil {
		patch.TaskCompletedAt = row.CompletedAt.UTC().Format(time.RFC3339)
	}
	if canvasTaskMode(row.Type) == "text" {
		if outputIndex != 0 {
			previewError(w, http.StatusBadRequest, "invalid_params", "文本任务仅支持第 1 个输出")
			return true
		}
		text := canvasTaskFinalText(*row)
		if strings.TrimSpace(text) == "" {
			previewError(w, http.StatusPreconditionFailed, "output_not_ready", "任务结果尚未就绪")
			return true
		}
		patch.MediaType = "text"
		patch.Content = text
	} else {
		store, ok := s.canvasMediaStore(w)
		if !ok {
			return true
		}
		var outputs []canvasTaskOutput
		if raw := strings.TrimSpace(row.OutputsJSON); raw != "" {
			_ = json.Unmarshal([]byte(raw), &outputs)
		}
		var item *canvasTaskOutput
		for index := range outputs {
			if outputs[index].OutputIndex == outputIndex {
				item = &outputs[index]
				break
			}
		}
		if item == nil || strings.TrimSpace(item.ResourceID) == "" {
			previewError(w, http.StatusPreconditionFailed, "output_not_ready", "任务结果尚未就绪")
			return true
		}
		res, lookupErr := store.LookupResource(r.Context(), account.ID, strings.TrimSpace(item.ResourceID))
		if lookupErr != nil || res == nil || res.Status != model.ResourceStatusReady {
			previewError(w, http.StatusPreconditionFailed, "resource_not_ready", "生成素材尚未就绪")
			return true
		}
		assetID := strings.TrimSpace(item.MaterializedAssetID)
		if assetID == "" {
			assetID = canvasTaskAssetID(res.ID)
		}
		mediaType := strings.TrimSpace(item.MediaType)
		if mediaType == "" {
			mediaType = strings.TrimSpace(res.Kind)
		}
		patch.MediaType = mediaType
		patch.AssetID = assetID
		patch.ResourceID = res.ID
		patch.StorageKey = "resource:" + res.ID
		patch.Content = "/api/resources/" + res.ID + "/file"
		patch.MimeType = res.MimeType
		patch.Bytes = res.Size
		patch.Width = res.Width
		patch.Height = res.Height
		patch.DurationMs = res.DurationMs
		if mediaType == "image" && (patch.Width <= 0 || patch.Height <= 0) {
			patch.Width, patch.Height = 1024, 1024
		}
	}
	bindRes, err := rt.BindCanvasTaskOutput(account.ID, patch)
	if err != nil {
		var appErr *kernel.AppError
		if errors.As(err, &appErr) {
			status := appErr.Status
			if status < http.StatusBadRequest {
				status = http.StatusBadRequest
			}
			reason := strings.TrimSpace(string(appErr.Reason))
			if reason == "" {
				reason = "canvas_bind_failed"
			}
			message := appErr.Message
			if message == "" {
				message = "生成结果写入画布失败"
			}
			previewError(w, status, reason, message)
			return true
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			previewError(w, http.StatusNotFound, "not_found", "资源不存在")
			return true
		}
		previewError(w, http.StatusInternalServerError, "canvas_bind_failed", "生成结果写入画布失败")
		return true
	}
	canvasRaw, err := rt.UserCanvasProject(account.ID, canvasID)
	if err != nil {
		previewError(w, http.StatusInternalServerError, "canvas_read_failed", "画布读取失败")
		return true
	}
	receipt := map[string]any{
		"applied": true, "canvasId": canvasID, "nodeId": nodeID, "taskId": taskID, "outputIndex": outputIndex,
		"effectKey": effectKey, "mediaType": patch.MediaType, "assetId": patch.AssetID, "resourceId": patch.ResourceID,
		"storageKey": patch.StorageKey, "content": patch.Content, "revision": bindRes.Revision,
		"alreadyBound": false, "bindingStatus": "bound", "canvas": json.RawMessage(canvasRaw), "node": bindRes.Node,
	}
	mediaOK(w, map[string]any{
		"op": "canvas.task.bind", "opId": effectKey, "replayed": false,
		"revision": bindRes.Revision, "caller": "manual", "result": receipt,
	})
	return true
}
