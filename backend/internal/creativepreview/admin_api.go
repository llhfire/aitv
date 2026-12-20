package creativepreview

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"infinite-canvas/backend/internal/creativestudio"
)

func setAdminResponseHeaders(w http.ResponseWriter) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Vary", "Sec-Fetch-Site")
}

func (s *Server) serveAdminAPI(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if path != "/api/admin" && !strings.HasPrefix(path, "/api/admin/") {
		return false
	}
	setAdminResponseHeaders(w)
	requireWorkspace := path != "/api/admin/analytics/export"
	actor, ok := s.authorizeAdminAPI(w, r, requireWorkspace)
	if !ok {
		return true
	}
	s.dispatchAdminAPI(w, r, actor)
	return true
}

// authorizeAdminAPI enforces the shared admin wall: no cross-site fetch, a
// valid session cookie, the admin role, an optional workspace binding and a
// same-origin Origin header for state-changing methods.
func (s *Server) authorizeAdminAPI(w http.ResponseWriter, r *http.Request, requireWorkspace bool) (*creativestudio.Account, bool) {
	if s == nil || s.store == nil {
		previewError(w, http.StatusServiceUnavailable, "admin_unavailable", "运营后台服务不可用")
		return nil, false
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
		return nil, false
	}
	actor, err := s.store.AuthenticateRequest(r)
	if err != nil || actor == nil {
		previewError(w, http.StatusUnauthorized, "unauthenticated", "请先登录后再访问运营后台")
		return nil, false
	}
	if actor.Role != "admin" {
		previewError(w, http.StatusForbidden, "forbidden", "需要平台管理员权限")
		return nil, false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if s.origin == "" || r.Header.Get("Origin") != s.origin {
			previewError(w, http.StatusForbidden, "origin_forbidden", "请求来源无效")
			return nil, false
		}
	}
	if requireWorkspace {
		if strings.TrimSpace(r.Header.Get("X-Creative-Workspace-Id")) != actor.ID {
			previewError(w, http.StatusConflict, "workspace_session_changed", "工作区会话已切换，请刷新后台后重试")
			return nil, false
		}
	}
	return actor, true
}

func adminMethodNotAllowed(w http.ResponseWriter) {
	previewError(w, http.StatusMethodNotAllowed, "method_not_allowed", "请求方法不支持")
}

func adminNotFound(w http.ResponseWriter) {
	previewError(w, http.StatusNotFound, "not_found", "接口不存在")
}

func adminSegments(path, prefix string) []string {
	rest := strings.TrimPrefix(path, prefix)
	if rest == "" || rest == path {
		return nil
	}
	segments := strings.Split(rest, "/")
	for _, segment := range segments {
		if segment == "" {
			return nil
		}
	}
	return segments
}

func (s *Server) dispatchAdminAPI(w http.ResponseWriter, r *http.Request, actor *creativestudio.Account) {
	path := r.URL.Path
	switch path {
	case "/api/admin/users":
		switch r.Method {
		case http.MethodGet:
			s.handleAdminListUsers(w, r, actor)
		case http.MethodPost:
			s.handleAdminCreateUser(w, r, actor)
		default:
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/orgs":
		if r.Method == http.MethodGet {
			s.handleAdminListOrgs(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/enterprise-applications":
		if r.Method == http.MethodGet {
			s.handleAdminListEnterpriseApplications(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/promotions/assignments":
		switch r.Method {
		case http.MethodGet:
			s.handleAdminListPromotionAssignments(w, r, actor)
		case http.MethodPost:
			s.handleAdminCreatePromotionAssignment(w, r, actor)
		default:
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/invites":
		switch r.Method {
		case http.MethodGet:
			s.handleAdminListInvites(w, r, actor)
		case http.MethodPost:
			s.handleAdminCreateInvites(w, r, actor)
		default:
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/settings/registration":
		switch r.Method {
		case http.MethodGet:
			s.handleAdminGetRegSettings(w, r, actor)
		case http.MethodPut:
			s.handleAdminUpdateRegSettings(w, r, actor)
		default:
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/pricing":
		if r.Method == http.MethodGet {
			s.handleAdminListPricing(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/pricing/scenario":
		if r.Method == http.MethodPut {
			s.handleAdminSaveScenario(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/tasks":
		if r.Method == http.MethodGet {
			s.handleAdminListTasks(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/analytics":
		if r.Method == http.MethodGet {
			s.handleAdminAnalytics(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/analytics/export":
		if r.Method == http.MethodGet {
			s.handleAdminAnalyticsExport(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/audits":
		if r.Method == http.MethodGet {
			s.handleAdminListAudits(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	case "/api/admin/models-center":
		if r.Method == http.MethodGet {
			s.handleAdminModelCenter(w, r, actor)
		} else {
			adminMethodNotAllowed(w)
		}
		return
	}

	if segs := adminSegments(path, "/api/admin/users/"); segs != nil {
		switch {
		case len(segs) == 1:
			if r.Method == http.MethodGet {
				s.handleAdminGetUser(w, r, actor, segs[0])
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 2:
			if r.Method != http.MethodPost {
				adminMethodNotAllowed(w)
				return
			}
			switch segs[1] {
			case "status":
				s.handleAdminSetUserStatus(w, r, actor, segs[0])
			case "reset-password":
				s.handleAdminResetUserPassword(w, r, actor, segs[0])
			case "kick":
				s.handleAdminKickUserSessions(w, r, actor, segs[0])
			case "credits":
				s.handleAdminAdjustUserCredits(w, r, actor, segs[0])
			case "role":
				s.handleAdminSetUserRole(w, r, actor, segs[0])
			default:
				adminNotFound(w)
			}
		default:
			adminNotFound(w)
		}
		return
	}
	if segs := adminSegments(path, "/api/admin/orgs/"); segs != nil {
		switch {
		case len(segs) == 1:
			if r.Method == http.MethodPut {
				s.handleAdminUpdateOrg(w, r, actor, segs[0])
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 2 && segs[1] == "credits":
			if r.Method == http.MethodPost {
				s.handleAdminAdjustOrgCredits(w, r, actor, segs[0])
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 2 && segs[1] == "members":
			switch r.Method {
			case http.MethodGet:
				s.handleAdminListOrgMembers(w, r, actor, segs[0])
			case http.MethodPost:
				s.handleAdminAddOrgMember(w, r, actor, segs[0])
			default:
				adminMethodNotAllowed(w)
			}
		case len(segs) == 3 && segs[1] == "members":
			if r.Method == http.MethodPut {
				s.handleAdminUpdateOrgMember(w, r, actor, segs[0], segs[2])
			} else {
				adminMethodNotAllowed(w)
			}
		default:
			adminNotFound(w)
		}
		return
	}
	if segs := adminSegments(path, "/api/admin/enterprise-applications/"); segs != nil {
		if len(segs) == 2 && segs[1] == "review" {
			if r.Method == http.MethodPost {
				s.handleAdminReviewEnterpriseApplication(w, r, actor, segs[0])
			} else {
				adminMethodNotAllowed(w)
			}
		} else {
			adminNotFound(w)
		}
		return
	}
	if segs := adminSegments(path, "/api/admin/promotions/assignments/"); segs != nil {
		if len(segs) == 1 {
			if r.Method == http.MethodDelete {
				s.handleAdminDeletePromotionAssignment(w, r, actor, segs[0])
			} else {
				adminMethodNotAllowed(w)
			}
		} else {
			adminNotFound(w)
		}
		return
	}
	if segs := adminSegments(path, "/api/admin/invites/"); segs != nil {
		if len(segs) == 2 && segs[1] == "status" {
			if r.Method == http.MethodPost {
				s.handleAdminSetInviteStatus(w, r, actor, segs[0])
			} else {
				adminMethodNotAllowed(w)
			}
		} else {
			adminNotFound(w)
		}
		return
	}
	if segs := adminSegments(path, "/api/admin/tasks/"); segs != nil {
		if len(segs) != 3 {
			adminNotFound(w)
			return
		}
		if r.Method != http.MethodPost {
			adminMethodNotAllowed(w)
			return
		}
		s.handleAdminTaskAction(w, r, actor, segs[0], segs[1], segs[2])
		return
	}
	if segs := adminSegments(path, "/api/admin/models-center/"); segs != nil {
		switch {
		case len(segs) == 1 && segs[0] == "channels":
			if r.Method == http.MethodPost {
				s.handleAdminSaveChannel(w, r, actor)
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 2 && segs[0] == "channels":
			if r.Method == http.MethodDelete {
				s.handleAdminDeleteChannel(w, r, actor, segs[1])
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 3 && segs[0] == "channels" && segs[2] == "probe":
			if r.Method == http.MethodPost {
				s.handleAdminProbeChannel(w, r, actor, segs[1])
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 1 && segs[0] == "catalog":
			if r.Method == http.MethodPost {
				s.handleAdminSaveCatalogModel(w, r, actor)
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 2 && segs[0] == "catalog":
			if r.Method == http.MethodDelete {
				s.handleAdminDeleteCatalogModel(w, r, actor, segs[1])
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 2 && segs[0] == "stages" && segs[1] == "bind":
			if r.Method == http.MethodPost {
				s.handleAdminBindStage(w, r, actor)
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 2 && segs[0] == "stages" && segs[1] == "verify":
			if r.Method == http.MethodPost {
				s.handleAdminVerifyStage(w, r, actor)
			} else {
				adminMethodNotAllowed(w)
			}
		case len(segs) == 1 && segs[0] == "external":
			if r.Method == http.MethodPost {
				s.handleAdminSaveExternal(w, r, actor)
			} else {
				adminMethodNotAllowed(w)
			}
		default:
			adminNotFound(w)
		}
		return
	}
	adminNotFound(w)
}

// decodeJSONBody parses one bounded JSON object, rejecting unknown fields and
// trailing documents. An absent body decodes as the zero value so validation
// errors surface as domain 400 responses.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, out any) bool {
	if contentType := strings.TrimSpace(r.Header.Get("Content-Type")); contentType != "" {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || mediaType != "application/json" {
			previewError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "请求格式必须为 JSON")
			return false
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		previewError(w, http.StatusBadRequest, "invalid_json", "请求内容格式不正确")
		return false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		previewError(w, http.StatusBadRequest, "invalid_json", "请求内容只能包含单个 JSON 对象")
		return false
	}
	return true
}

func adminQueryPaging(r *http.Request, defaultSize int) (int, int, error) {
	page, size := 1, defaultSize
	query := r.URL.Query()
	if raw := strings.TrimSpace(query.Get("page")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0, creativestudio.ErrInvalid
		}
		page = value
	}
	if raw := strings.TrimSpace(query.Get("pageSize")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return 0, 0, creativestudio.ErrInvalid
		}
		size = value
	}
	if page < 1 || page > 100000 || size < 1 || size > 200 {
		return 0, 0, creativestudio.ErrInvalid
	}
	return page, size, nil
}

func validAdminReason(raw string) (string, bool) {
	reason := strings.TrimSpace(raw)
	if utf8.RuneCountInString(reason) > 200 || hasUnsafeTextRune(reason) {
		return "", false
	}
	return reason, true
}

func hasUnsafeTextRune(s string) bool {
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || r == 0 || (r < 0x20) || r == 0x7f {
			return true
		}
	}
	return false
}

// writeAdminDomainError maps creativestudio sentinels to stable machine
// reasons and user-facing copy without echoing raw errors or internal paths.
func writeAdminDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, creativestudio.ErrInvalid):
		previewError(w, http.StatusBadRequest, "invalid_input", "请求参数不合法，请检查后重试")
	case errors.Is(err, creativestudio.ErrForbidden):
		previewError(w, http.StatusForbidden, "forbidden", "无权执行该操作")
	case errors.Is(err, creativestudio.ErrNotFound):
		previewError(w, http.StatusNotFound, "not_found", "目标资源不存在")
	case errors.Is(err, creativestudio.ErrConflict):
		previewError(w, http.StatusConflict, "conflict", "操作冲突，请刷新后重试")
	case errors.Is(err, creativestudio.ErrUsernameTaken):
		previewError(w, http.StatusConflict, "username_taken", "该用户名已被占用")
	case errors.Is(err, creativestudio.ErrOrgNameTaken):
		previewError(w, http.StatusConflict, "org_name_taken", "该公司名称已被使用")
	case errors.Is(err, creativestudio.ErrOrgSeatLimit):
		previewError(w, http.StatusConflict, "org_seat_limit", "该企业席位已满")
	case errors.Is(err, creativestudio.ErrInsufficientCredits):
		previewError(w, http.StatusConflict, "insufficient_credits", "积分余额不足")
	case errors.Is(err, creativestudio.ErrExternalConfigMissing):
		previewError(w, http.StatusBadRequest, "external_provider_not_configured", "外部服务尚未配置")
	case errors.Is(err, creativestudio.ErrModelUnverified):
		previewError(w, http.StatusConflict, "model_unverified", "模型配置尚未验证")
	default:
		previewError(w, http.StatusInternalServerError, "admin_operation_failed", "操作失败，请稍后重试")
	}
}

func writeAdminAudit(ctx context.Context, s *Server, actorID, targetID, action, detail string) error {
	if s == nil || s.store == nil || s.store.DB() == nil {
		return creativestudio.ErrInvalid
	}
	id, err := randomHex()
	if err != nil {
		return err
	}
	if len(detail) > 500 {
		detail = detail[:500]
	}
	return s.store.DB().WithContext(ctx).Create(&creativestudio.Audit{
		ID:        id,
		ActorID:   actorID,
		TargetID:  targetID,
		Action:    action,
		Detail:    detail,
		CreatedAt: time.Now().UTC(),
	}).Error
}
