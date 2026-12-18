package creativepreview

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"infinite-canvas/backend/internal/creativestudio"
	"infinite-canvas/backend/internal/database"
)

const adminFixtureSecret = "{{SECRET_admin-fixture-secret-2026}}"

type adminEnvelope struct {
	Code   int             `json:"code"`
	Reason string          `json:"reason"`
	Msg    string          `json:"msg"`
	Data   json.RawMessage `json:"data"`
}

type adminAPIFixture struct {
	t           *testing.T
	ctx         context.Context
	root        string
	origin      string
	store       *creativestudio.Store
	srv         *Server
	admin       *creativestudio.Account
	adminToken  string
	adminCookie *http.Cookie
}

func newAdminAPIFixture(t *testing.T, mountUI bool) *adminAPIFixture {
	t.Helper()
	root := t.TempDir()
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(root, "accounts.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	store := creativestudio.NewStore(db)
	if err := store.Migrate(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := store.BootstrapAdmin(ctx, "admin@example.test", adminFixtureSecret); err != nil {
		t.Fatal(err)
	}
	token, admin, err := store.Login(ctx, "admin@example.test", adminFixtureSecret, 12*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8894"
	srv, err := Open(ctx, store, origin, filepath.Join(root, "canvas"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close(context.Background()) })
	if mountUI {
		assets := fstest.MapFS{
			"index.html":     &fstest.MapFile{Data: []byte(`<!doctype html><html><head><script type="module" src="./static/app.js"></script><link rel="stylesheet" href="./static/app.css"></head><body><div id="root"></div></body></html>`)},
			"static/app.js":  &fstest.MapFile{Data: []byte(`export const loaded = true`)},
			"static/app.css": &fstest.MapFile{Data: []byte(`body { color: black }`)},
		}
		if err := srv.MountCanvasUI(assets); err != nil {
			t.Fatal(err)
		}
	}
	return &adminAPIFixture{
		t: t, ctx: ctx, root: root, origin: origin, store: store, srv: srv,
		admin: admin, adminToken: token,
		adminCookie: &http.Cookie{Name: "creative_session", Value: token},
	}
}

func (f *adminAPIFixture) do(method, path string, body any, cookie *http.Cookie, workspace string) *httptest.ResponseRecorder {
	f.t.Helper()
	var payload io.Reader
	if body != nil {
		var buf bytes.Buffer
		if raw, ok := body.(string); ok {
			buf.WriteString(raw)
		} else if err := json.NewEncoder(&buf).Encode(body); err != nil {
			f.t.Fatal(err)
		}
		payload = &buf
	}
	req := httptest.NewRequest(method, f.origin+path, payload)
	req.RemoteAddr = "127.0.0.1:12345"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if workspace != "" {
		req.Header.Set("X-Creative-Workspace-Id", workspace)
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", f.origin)
	}
	rec := httptest.NewRecorder()
	f.srv.ServeHTTP(rec, req)
	return rec
}

func (f *adminAPIFixture) adminDo(method, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.do(method, path, body, f.adminCookie, f.admin.ID)
}

func decodeAdminEnvelope(t *testing.T, rec *httptest.ResponseRecorder) adminEnvelope {
	t.Helper()
	var env adminEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope (%d): %v %s", rec.Code, err, rec.Body.String())
	}
	return env
}

func requireAdminOK(t *testing.T, rec *httptest.ResponseRecorder, out any) {
	t.Helper()
	env := decodeAdminEnvelope(t, rec)
	if rec.Code != http.StatusOK || env.Code != 0 {
		t.Fatalf("expected 200/code 0, got %d %s", rec.Code, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(env.Data, out); err != nil {
			t.Fatalf("decode data: %v %s", err, string(env.Data))
		}
	}
}

func requireAdminError(t *testing.T, rec *httptest.ResponseRecorder, status int, reason string) {
	t.Helper()
	env := decodeAdminEnvelope(t, rec)
	if rec.Code != status || env.Reason != reason {
		t.Fatalf("expected %d/%s, got %d %s", status, reason, rec.Code, rec.Body.String())
	}
}

func adminTestTodayTime(now time.Time, offset time.Duration) time.Time {
	now = now.UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	t := now.Add(offset)
	if t.Before(dayStart) {
		return dayStart.Add(time.Second)
	}
	return t
}

func (f *adminAPIFixture) seedUserViaAdmin(username string, credits int64) (string, string) {
	f.t.Helper()
	rec := f.adminDo(http.MethodPost, "/api/admin/users", map[string]any{
		"username": username, "password": "long-user-password-123", "accountType": "personal",
		"displayName": strings.Title(username), "initialCredits": credits,
	})
	if rec.Code != http.StatusOK {
		f.t.Fatalf("seed user: %d %s", rec.Code, rec.Body)
	}
	var item struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	}
	requireAdminOK(f.t, rec, &item)
	token, _, err := f.store.Login(f.ctx, username, "long-user-password-123", time.Hour)
	if err != nil {
		f.t.Fatal(err)
	}
	return item.ID, token
}

func TestAdminAuthRegistrationAndUserLifecycle(t *testing.T) {
	f := newAdminAPIFixture(t, false)
	var cfg struct {
		RegistrationMode    string `json:"registrationMode"`
		DefaultBonusCredits int64  `json:"defaultBonusCredits"`
	}
	requireAdminOK(t, f.do(http.MethodGet, "/api/auth/config", nil, nil, ""), &cfg)
	if cfg.RegistrationMode != "invite_only" || cfg.DefaultBonusCredits != 0 {
		t.Fatalf("unexpected auth config: %+v", cfg)
	}
	settingsPayload := map[string]any{"mode": "invite_only", "defaultBonusCredits": 50, "defaultOrgSeatLimit": 3, "creditYuanRate": 10}
	var savedSettings creativestudio.RegistrationSettings
	requireAdminOK(t, f.adminDo(http.MethodPut, "/api/admin/settings/registration", settingsPayload), &savedSettings)
	if savedSettings.Mode != "invite_only" || savedSettings.DefaultBonusCredits != 50 || savedSettings.DefaultOrgSeatLimit != 3 {
		t.Fatalf("settings not saved: %+v", savedSettings)
	}
	requireAdminError(t, f.do(http.MethodPost, "/api/auth/register", map[string]any{
		"accountType": "personal", "username": "needs-invite", "password": "long-register-pass-123",
	}, nil, ""), http.StatusBadRequest, "invite_code_invalid")

	var invites struct {
		Invites []adminInviteDTO `json:"invites"`
	}
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/invites", map[string]any{
		"kind": "personal", "maxUses": 2, "count": 1, "bonusCredits": 20, "expiresInDays": 5, "note": "fixture",
	}), &invites)
	if len(invites.Invites) != 1 || invites.Invites[0].Code == "" {
		t.Fatalf("invite not created: %+v", invites)
	}
	inviteCode := invites.Invites[0].Code
	regRec := f.do(http.MethodPost, "/api/auth/register", map[string]any{
		"accountType": "personal", "username": "invited-user", "password": "long-register-pass-123",
		"inviteCode": inviteCode, "displayName": "受邀用户",
	}, nil, "")
	var regResult struct {
		UserID      string `json:"userId"`
		Username    string `json:"username"`
		AccountType string `json:"accountType"`
		OrgID       string `json:"orgId"`
	}
	requireAdminOK(t, regRec, &regResult)
	if regResult.UserID == "" || regResult.Username != "invited-user" || regResult.AccountType != "personal" || regResult.OrgID != "" {
		t.Fatalf("unexpected register result: %+v", regResult)
	}
	cookies := regRec.Result().Cookies()
	var sessionCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == "creative_session" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("register did not issue session cookie")
	}
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/users", nil, sessionCookie, regResult.UserID), http.StatusForbidden, "forbidden")

	var orgList struct {
		Orgs  []adminOrganizationDTO `json:"orgs"`
		Total int64                  `json:"total"`
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/users", nil), &struct {
		Users []creativestudio.AdminAccountItem `json:"users"`
	}{})
	// Open registration: enterprise company auto-provisions an organization.
	requireAdminOK(t, f.adminDo(http.MethodPut, "/api/admin/settings/registration", map[string]any{
		"mode": "open", "defaultBonusCredits": 30, "defaultOrgSeatLimit": 4, "creditYuanRate": 10,
	}), nil)
	entRec := f.do(http.MethodPost, "/api/auth/register", map[string]any{
		"accountType": "enterprise", "companyName": "Acme Studios", "username": "acme-owner",
		"password": "long-register-pass-123", "displayName": "企业主",
	}, nil, "")
	var ent struct {
		UserID      string `json:"userId"`
		AccountType string `json:"accountType"`
		OrgID       string `json:"orgId"`
	}
	requireAdminOK(t, entRec, &ent)
	if ent.OrgID == "" || ent.AccountType != "enterprise" {
		t.Fatalf("enterprise registration missing org: %+v", ent)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/orgs?query=Acme", nil), &orgList)
	if len(orgList.Orgs) != 1 || orgList.Orgs[0].ID != ent.OrgID || orgList.Orgs[0].Credits != 30 || orgList.Orgs[0].MemberCount != 1 || orgList.Orgs[0].OwnerUsername != "acme-owner" {
		t.Fatalf("unexpected organization list: %+v", orgList)
	}
	requireAdminError(t, f.do(http.MethodPost, "/api/auth/register", map[string]any{
		"accountType": "enterprise", "companyName": " acme studios ", "username": "acme-dup",
		"password": "long-register-pass-123",
	}, nil, ""), http.StatusConflict, "org_name_taken")
	var updatedOrg adminOrganizationDTO
	requireAdminOK(t, f.adminDo(http.MethodPut, "/api/admin/orgs/"+ent.OrgID, map[string]any{
		"seatLimit": 6, "discountBps": 9000, "contactName": "运营联系人",
	}), &updatedOrg)
	if updatedOrg.SeatLimit != 6 || updatedOrg.DiscountBps != 9000 || updatedOrg.ContactName != "运营联系人" {
		t.Fatalf("org update failed: %+v", updatedOrg)
	}
	requireAdminOK(t, f.adminDo(http.MethodPut, "/api/admin/settings/registration", map[string]any{
		"mode": "admin_only", "defaultBonusCredits": 30, "defaultOrgSeatLimit": 4, "creditYuanRate": 10,
	}), nil)
	requireAdminError(t, f.do(http.MethodPost, "/api/auth/register", map[string]any{
		"accountType": "personal", "username": "closed-user", "password": "long-register-pass-123",
	}, nil, ""), http.StatusForbidden, "registration_closed")

	// Admin-created account, credits, disable/kick/reset, org member management.
	var created adminCreateUserResponse
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/users", map[string]any{
		"username": "managed-user", "password": "long-user-password-123", "accountType": "personal",
		"displayName": "受管用户", "initialCredits": 15,
	}), &created)
	if created.ID == "" || created.ID != created.Account.ID || created.Credits != 15 {
		t.Fatalf("created account: %+v", created)
	}
	managedToken, _, err := f.store.Login(f.ctx, "managed-user", "long-user-password-123", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	managedCookie := &http.Cookie{Name: "creative_session", Value: managedToken}
	if rec := f.do(http.MethodGet, "/api/workspace/bootstrap", nil, managedCookie, created.ID); rec.Code != http.StatusOK {
		t.Fatalf("managed bootstrap before disable: %d %s", rec.Code, rec.Body)
	}
	var disabledItem creativestudio.AdminAccountItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/users/"+created.ID+"/status", map[string]any{
		"disabled": true, "reason": "违规测试",
	}), &disabledItem)
	if !disabledItem.Disabled || disabledItem.DisabledReason != "违规测试" {
		t.Fatalf("disable failed: %+v", disabledItem)
	}
	if rec := f.do(http.MethodGet, "/api/workspace/bootstrap", nil, managedCookie, created.ID); rec.Code != http.StatusUnauthorized {
		t.Fatalf("disabled session still valid: %d %s", rec.Code, rec.Body)
	}
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/users/"+created.ID+"/status", map[string]any{"disabled": false}), nil)
	authToken, _, err := f.store.Login(f.ctx, "managed-user", "long-user-password-123", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var kick struct {
		Kicked int `json:"kicked"`
	}
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/users/"+created.ID+"/kick", map[string]any{}), &kick)
	if kick.Kicked < 1 {
		t.Fatalf("kicked = %d, want >=1", kick.Kicked)
	}
	if rec := f.do(http.MethodGet, "/api/workspace/bootstrap", nil, &http.Cookie{Name: "creative_session", Value: authToken}, created.ID); rec.Code != http.StatusUnauthorized {
		t.Fatalf("kicked session still valid: %d", rec.Code)
	}
	var reset struct {
		Reset bool `json:"reset"`
	}
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/users/"+created.ID+"/reset-password", map[string]any{
		"password": "brand-new-password-456",
	}), &reset)
	if !reset.Reset {
		t.Fatal("password reset flag false")
	}
	if _, _, err := f.store.Login(f.ctx, "managed-user", "brand-new-password-456", time.Hour); err != nil {
		t.Fatalf("login after reset: %v", err)
	}
	var adjusted creativestudio.AdminAccountItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/users/"+created.ID+"/credits", map[string]any{
		"delta": 5, "reason": "补偿", "operationId": "op-adjust-test-0001",
	}), &adjusted)
	if adjusted.Credits != 20 {
		t.Fatalf("credits after adjust = %d, want 20", adjusted.Credits)
	}
	var adjustedAgain creativestudio.AdminAccountItem
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/users/"+created.ID+"/credits", map[string]any{
		"delta": 5, "reason": "补偿", "operationId": "op-adjust-test-0001",
	}), &adjustedAgain)
	if adjustedAgain.Credits != 20 {
		t.Fatalf("idempotent adjust changed credits to %d", adjustedAgain.Credits)
	}
	var detail adminAccountDetailDTO
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/users/"+created.ID, nil), &detail)
	if detail.Account.ID != created.ID || len(detail.RecentLedger) < 2 || detail.RecentLedger[0].BalanceAfter != 20 {
		t.Fatalf("unexpected user detail: %+v", detail)
	}
	var members struct {
		Members []adminOrgMemberDTO `json:"members"`
	}
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/orgs/"+ent.OrgID+"/members", map[string]any{
		"userId": created.ID, "orgRole": "org_member", "monthlyQuota": 100,
	}), nil)
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/orgs/"+ent.OrgID+"/members", nil), &members)
	if len(members.Members) != 2 {
		t.Fatalf("org members = %+v", members)
	}
	var memberUpdated adminOrgMemberDTO
	requireAdminOK(t, f.adminDo(http.MethodPut, "/api/admin/orgs/"+ent.OrgID+"/members/"+created.ID, map[string]any{
		"monthlyQuota": 250, "status": "disabled",
	}), &memberUpdated)
	if memberUpdated.MonthlyQuota != 250 || !memberUpdated.Disabled {
		t.Fatalf("member update = %+v", memberUpdated)
	}
	var orgCredited adminOrganizationDTO
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/orgs/"+ent.OrgID+"/credits", map[string]any{
		"delta": 10, "reason": "组织补偿", "operationId": "op-org-adjust-0001",
	}), &orgCredited)
	if orgCredited.Credits != 40 {
		t.Fatalf("org credits = %d, want 40", orgCredited.Credits)
	}
	var inviteList struct {
		Invites []adminInviteDTO `json:"invites"`
		Total   int64            `json:"total"`
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/invites", nil), &inviteList)
	if inviteList.Total < 1 {
		t.Fatal("invite list empty")
	}
	var disabledInvite adminInviteDTO
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/invites/"+inviteCode+"/status", map[string]any{"disabled": true}), &disabledInvite)
	if !disabledInvite.Disabled {
		t.Fatal("invite not disabled")
	}

	// Admin wall: cross-site, origin, workspace binding and role checks.
	req := httptest.NewRequest(http.MethodGet, f.origin+"/api/admin/users", nil)
	req.AddCookie(f.adminCookie)
	req.Header.Set("X-Creative-Workspace-Id", f.admin.ID)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	crossRec := httptest.NewRecorder()
	f.srv.ServeHTTP(crossRec, req)
	requireAdminError(t, crossRec, http.StatusForbidden, "origin_forbidden")
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/users", nil, f.adminCookie, "other-workspace"), http.StatusConflict, "workspace_session_changed")
	req = httptest.NewRequest(http.MethodPost, f.origin+"/api/admin/users/"+created.ID+"/kick", strings.NewReader("{}"))
	req.Host = strings.TrimPrefix(f.origin, "http://")
	req.AddCookie(f.adminCookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Creative-Workspace-Id", f.admin.ID)
	noOriginRec := httptest.NewRecorder()
	f.srv.ServeHTTP(noOriginRec, req)
	requireAdminError(t, noOriginRec, http.StatusForbidden, "origin_forbidden")
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/users", nil, nil, ""), http.StatusUnauthorized, "unauthenticated")
}

func TestAdminModelCenterPricingAndModelLockdown(t *testing.T) {
	t.Setenv("CREATIVE_ALLOW_LOOPBACK_MODELS", "1")
	f := newAdminAPIFixture(t, false)
	const channelKey = "sk-fixture-channel-secret-key-998877"
	const externalKey = "fixture-external-secret-token-6655"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+channelKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-test-4o"},{"id":"text-embed-test"}]}`))
	}))
	defer upstream.Close()
	var channel adminModelChannelDTO
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/models-center/channels", map[string]any{
		"name": "主渠道", "protocol": "openai-compatible", "baseUrl": upstream.URL + "/v1",
		"apiKey": channelKey, "maxConcurrency": 4, "timeoutSec": 45, "enabled": true,
	}), &channel)
	if channel.ID == "" || !channel.HasKey || !strings.Contains(channel.KeyPreview, "****") {
		t.Fatalf("channel save: %+v", channel)
	}
	var probed struct {
		Models []string `json:"models"`
	}
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/models-center/channels/"+channel.ID+"/probe", map[string]any{}), &probed)
	if len(probed.Models) != 2 || probed.Models[0] != "gpt-test-4o" {
		t.Fatalf("probe models = %+v", probed)
	}
	var catalog adminCatalogModelDTO
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/models-center/catalog", map[string]any{
		"channelId": channel.ID, "modelId": "gpt-test-4o", "displayName": "测试模型", "capability": "text",
		"enabled": true, "sortOrder": 1, "costFen": 30, "priceMultiplierBps": 12000, "creditsHint": 12,
		"tags": []string{"推荐", "快速"}, "verified": true,
	}), &catalog)
	if catalog.ID == "" || catalog.ChannelName != "主渠道" || len(catalog.Tags) != 2 || !catalog.Verified {
		t.Fatalf("catalog save: %+v", catalog)
	}
	var stage adminStageBindingDTO
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/models-center/stages/bind", map[string]any{
		"stage": "general_text", "catalogModelId": catalog.ID,
	}), &stage)
	if stage.Stage != "general_text" || stage.Model != "gpt-test-4o" || !stage.Verified || !stage.HasKey {
		t.Fatalf("stage bind: %+v", stage)
	}
	var verified adminStageBindingDTO
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/models-center/stages/verify", map[string]any{"stage": "general_text"}), &verified)
	if !verified.Verified || verified.Version < stage.Version {
		t.Fatalf("stage verify: %+v", verified)
	}
	var external creativestudio.ExternalConfigSummary
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/models-center/external", map[string]any{
		"provider": "tikhub", "endpoint": "https://api.tikhub.io", "key": externalKey,
	}), &external)
	if external.Provider != "tikhub" || !external.HasKey || external.Source != "db" {
		t.Fatalf("external save: %+v", external)
	}
	centerRec := f.adminDo(http.MethodGet, "/api/admin/models-center", nil)
	var center struct {
		Channels []adminModelChannelDTO            `json:"channels"`
		Catalog  []adminCatalogModelDTO            `json:"catalog"`
		Stages   []adminStageBindingDTO            `json:"stages"`
		External []creativestudio.ExternalConfigSummary `json:"external"`
	}
	requireAdminOK(t, centerRec, &center)
	if len(center.Channels) != 1 || len(center.Catalog) != 1 || len(center.Stages) != len(creativestudio.StageDefinitions()) || len(center.External) < 2 {
		t.Fatalf("model center shape: %+v", center)
	}
	centerBody := centerRec.Body.String()
	for _, secret := range []string{channelKey, externalKey, "encryptedKey", "passwordHash"} {
		if strings.Contains(centerBody, secret) {
			t.Fatalf("model center leaked %q: %s", secret, centerBody)
		}
	}
	// Pricing and gross-margin single source.
	var pricing struct {
		Scenarios      []adminScenarioPriceDTO `json:"scenarios"`
		CreditYuanRate int64                   `json:"creditYuanRate"`
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/pricing", nil), &pricing)
	if pricing.CreditYuanRate != 10 || len(pricing.Scenarios) == 0 {
		t.Fatalf("pricing list: %+v", pricing)
	}
	var scenario adminScenarioPriceDTO
	requireAdminOK(t, f.adminDo(http.MethodPut, "/api/admin/pricing/scenario", map[string]any{
		"scenarioKey": "canvas.image_generate", "credits": 20, "costFen": 50, "billingUnit": "per_call", "enabled": true,
	}), &scenario)
	wantMargin := creativestudio.ScenarioGrossMarginPct(20, 50, 10)
	if scenario.Credits != 20 || scenario.CostFen != 50 || scenario.GrossMarginPct != wantMargin || scenario.Category != "canvas" {
		t.Fatalf("scenario saved: %+v want margin %v", scenario, wantMargin)
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/pricing", nil), &pricing)
	foundScenario := false
	for _, row := range pricing.Scenarios {
		if row.ScenarioKey == "canvas.image_generate" && row.Credits == 20 && row.CostFen == 50 && row.GrossMarginPct == wantMargin {
			foundScenario = true
		}
	}
	if !foundScenario {
		t.Fatalf("saved scenario not persisted: %+v", pricing.Scenarios)
	}

	// Frontend model config is read-only managed catalog; custom relays are retired.
	userID, userToken := f.seedUserViaAdmin("model-viewer", 10)
	userCookie := &http.Cookie{Name: "creative_session", Value: userToken}
	configRec := f.do(http.MethodGet, "/api/web/model-config", nil, userCookie, userID)
	if configRec.Code != http.StatusOK {
		t.Fatalf("model-config read: %d %s", configRec.Code, configRec.Body)
	}
	configBody := configRec.Body.String()
	if !strings.Contains(configBody, "测试模型") || !strings.Contains(configBody, `"chat-completion"`) {
		t.Fatalf("published catalog not merged: %s", configBody)
	}
	for _, secret := range []string{channelKey, upstream.URL, "encrypted"} {
		if strings.Contains(configBody, secret) {
			t.Fatalf("model-config leaked %q: %s", secret, configBody)
		}
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		requireAdminError(t, f.do(method, "/api/web/model-config", map[string]any{"channel": "evil"}, f.adminCookie, f.admin.ID), http.StatusForbidden, "managed_models_only")
		requireAdminError(t, f.do(method, "/api/ai/custom/chat/completions", map[string]any{"model": "x"}, userCookie, userID), http.StatusForbidden, "managed_models_only")
	}
	requireAdminError(t, f.do(http.MethodGet, "/api/ai/custom", nil, userCookie, userID), http.StatusForbidden, "managed_models_only")
}

func TestAdminConsoleSPAPassthrough(t *testing.T) {
	f := newAdminAPIFixture(t, true)
	// Anonymous admin pages redirect to the login page.
	for _, path := range []string{"/admin", "/admin/analytics", "/admin/models", "/admin/users"} {
		rec := f.do(http.MethodGet, path, nil, nil, "")
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("anonymous %s: %d %s", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	userID, userToken := f.seedUserViaAdmin("spa-user", 10)
	userCookie := &http.Cookie{Name: "creative_session", Value: userToken}
	for _, path := range []string{"/admin", "/admin/analytics", "/admin/users", "/admin/orgs", "/admin/pricing", "/admin/tasks", "/admin/models", "/admin/audits"} {
		res := f.do(http.MethodGet, path, nil, f.adminCookie, "")
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `/static/app.js`) || !strings.Contains(res.Header().Get("Content-Security-Policy"), "'strict-dynamic'") {
			t.Fatalf("admin spa %s: %d %s", path, res.Code, res.Body)
		}
		bad := f.do(http.MethodGet, path, nil, userCookie, "")
		if bad.Code != http.StatusForbidden {
			t.Fatalf("non-admin spa %s: %d", path, bad.Code)
		}
	}
	// Legacy model page remains reachable via ?legacy=1 and POST form handlers stay live.
	legacy := f.do(http.MethodGet, "/admin/models?legacy=1", nil, f.adminCookie, "")
	if legacy.Code != http.StatusOK || !strings.Contains(legacy.Body.String(), `/admin/models/save`) {
		t.Fatalf("legacy admin/models: %d", legacy.Code)
	}
	spaModels := f.do(http.MethodGet, "/admin/models", nil, f.adminCookie, "")
	if strings.Contains(spaModels.Body.String(), `/admin/models/save`) {
		t.Fatal("/admin/models served legacy HTML instead of SPA")
	}
	// Without a mounted UI, /admin/models keeps the legacy page.
	f.srv.ui = nil
	noUI := f.do(http.MethodGet, "/admin/models", nil, f.adminCookie, "")
	if noUI.Code != http.StatusOK || !strings.Contains(noUI.Body.String(), `/admin/models/save`) {
		t.Fatalf("no-ui legacy models page: %d", noUI.Code)
	}
	_ = userID
}
