package creativepreview

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"gorm.io/gorm"
)

type mediaTag struct {
	Owner, ResourceID, Tag string
}

func (mediaTag) TableName() string { return "creative_media_tags" }

func mediaTagCSRF(r *http.Request, owner string) string {
	cookie, err := r.Cookie("creative_session")
	if err != nil || len(cookie.Value) != 64 {
		return ""
	}
	h := hmac.New(sha256.New, []byte(cookie.Value))
	h.Write([]byte("creative-media-tags-v1:" + owner))
	return hex.EncodeToString(h.Sum(nil))
}

func secureMediaForm(r *http.Request, owner string) bool {
	want := mediaTagCSRF(r, owner)
	return want != "" && hmac.Equal([]byte(want), []byte(r.Form.Get("csrf"))) && r.Form.Get("owner") == owner
}

func validMediaTag(tag string) bool {
	if strings.TrimSpace(tag) != tag || len(tag) == 0 || !utf8.ValidString(tag) || utf8.RuneCountInString(tag) > 32 {
		return false
	}
	for _, r := range tag {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func (s *Server) serveMediaTags(w http.ResponseWriter, r *http.Request) bool {
	api := strings.HasPrefix(r.URL.Path, "/api/materials/tags/")
	if r.URL.Path != "/materials/tags" && !api {
		return false
	}
	if api && r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "请求方法不支持", 405)
		return true
	}
	if (!api && r.Method != http.MethodPost) || s.legacy == nil || s.legacy.db == nil {
		http.NotFound(w, r)
		return true
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") || (r.Method == http.MethodPost && (s.origin == "" || r.Header.Get("Origin") != s.origin)) {
		http.Error(w, "请求来源无效", http.StatusForbidden)
		return true
	}
	account, err := s.store.AuthenticateRequest(r)
	if err != nil {
		http.Error(w, "请先登录", http.StatusUnauthorized)
		return true
	}
	if api {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
	var id, tag, action string
	if api {
		if r.Header.Get("X-Creative-Workspace-Id") != account.ID {
			http.Error(w, "账号会话已变化", 409)
			return true
		}
		id = strings.TrimPrefix(r.URL.Path, "/api/materials/tags/")
		if !canvasID.MatchString(id) {
			http.NotFound(w, r)
			return true
		}
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			var input struct {
				Action string `json:"action"`
				Tag    string `json:"tag"`
			}
			decoder := json.NewDecoder(r.Body)
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
				http.Error(w, "参数无效", 400)
				return true
			}
			action, tag = input.Action, strings.TrimSpace(input.Tag)
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil {
			http.Error(w, "参数无效", 400)
			return true
		}
		if !secureMediaForm(r, account.ID) {
			http.Error(w, "账号会话已变化", 409)
			return true
		}
		id, tag, action = r.Form.Get("resource"), strings.TrimSpace(r.Form.Get("tag")), r.Form.Get("action")
	}
	if !canvasID.MatchString(id) || (r.Method == http.MethodPost && (!validMediaTag(tag) || (action != "add" && action != "remove"))) {
		http.Error(w, "素材或标签无效", 400)
		return true
	}
	store, ok := s.legacy.signer.(creativeMediaStore)
	if !ok {
		http.NotFound(w, r)
		return true
	}
	resource, err := store.LookupResource(r.Context(), account.ID, id)
	if err != nil || resource == nil || resource.UserID != account.ID || resource.ID != id {
		http.NotFound(w, r)
		return true
	}
	if api && r.Method == http.MethodGet {
		tags := []string{}
		if err = s.legacy.db.WithContext(r.Context()).Model(&mediaTag{}).Where("owner = ? AND resource_id = ?", account.ID, id).Order("tag").Pluck("tag", &tags).Error; err != nil {
			http.Error(w, "标签暂不可用", 500)
			return true
		}
		mediaOK(w, map[string]any{"tags": tags})
		return true
	}
	err = s.legacy.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if action == "remove" {
			return tx.Where("owner = ? AND resource_id = ? AND tag = ?", account.ID, id, tag).Delete(&mediaTag{}).Error
		}
		var existing int64
		if err := tx.Model(&mediaTag{}).Where("owner = ? AND resource_id = ? AND tag = ?", account.ID, id, tag).Count(&existing).Error; err != nil {
			return err
		}
		if existing != 0 {
			return nil
		}
		var count int64
		if err := tx.Model(&mediaTag{}).Where("owner = ? AND resource_id = ?", account.ID, id).Count(&count).Error; err != nil {
			return err
		}
		if count >= 16 {
			return gorm.ErrInvalidData
		}
		return tx.Exec("INSERT OR IGNORE INTO creative_media_tags(owner, resource_id, tag) VALUES (?, ?, ?)", account.ID, id, tag).Error
	})
	if err != nil {
		http.Error(w, "标签保存失败，单个素材最多 16 个标签", http.StatusBadRequest)
		return true
	}
	if api {
		mediaOK(w, map[string]any{"saved": true})
		return true
	}
	http.Redirect(w, r, "/materials", http.StatusSeeOther)
	return true
}
