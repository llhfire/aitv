package creativepreview

import (
	"net/http"
	"testing"
	"time"
)

func TestEnterpriseApplicationAPIFlow(t *testing.T) {
	f := newAdminAPIFixture(t, false)

	var cfg struct {
		EnterpriseApplicationEnabled bool `json:"enterpriseApplicationEnabled"`
		LoginMethods                 struct {
			PhoneSMS bool `json:"phoneSms"`
			Wechat   bool `json:"wechat"`
		} `json:"loginMethods"`
	}
	requireAdminOK(t, f.do(http.MethodGet, "/api/auth/config", nil, nil, ""), &cfg)
	if !cfg.EnterpriseApplicationEnabled || cfg.LoginMethods.PhoneSMS || cfg.LoginMethods.Wechat {
		t.Fatalf("unexpected public auth config: %+v", cfg)
	}

	var submitted struct {
		ID          string `json:"id"`
		Status      string `json:"status"`
		CompanyName string `json:"companyName"`
	}
	requireAdminOK(t, f.do(http.MethodPost, "/api/auth/enterprise-applications", map[string]any{
		"companyName": "流光影业", "contactName": "周明", "contactPhone": "13800001111",
		"contactEmail": "zhou@example.test", "note": "团队 8 人",
	}, nil, ""), &submitted)
	if submitted.ID == "" || submitted.Status != "pending" || submitted.CompanyName != "流光影业" {
		t.Fatalf("submit result: %+v", submitted)
	}
	requireAdminError(t, f.do(http.MethodPost, "/api/auth/enterprise-applications", map[string]any{
		"companyName": "流光影业", "contactName": "另一人", "contactPhone": "13800002222",
	}, nil, ""), http.StatusConflict, "application_exists")
	requireAdminError(t, f.do(http.MethodPost, "/api/auth/enterprise-applications", map[string]any{
		"companyName": "流光影业", "contactName": "", "contactPhone": "bad",
	}, nil, ""), http.StatusBadRequest, "invalid_input")

	var list struct {
		Applications []enterpriseApplicationDTO `json:"applications"`
		Total        int64                      `json:"total"`
	}
	requireAdminOK(t, f.adminDo(http.MethodGet, "/api/admin/enterprise-applications?status=pending&query=example", nil), &list)
	if list.Total != 1 || len(list.Applications) != 1 || list.Applications[0].ID != submitted.ID {
		t.Fatalf("admin application list: %+v", list)
	}
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/enterprise-applications", nil, nil, ""), http.StatusUnauthorized, "unauthenticated")

	var review struct {
		Application enterpriseApplicationDTO `json:"application"`
		Organization  adminOrganizationDTO   `json:"organization"`
		InviteCode    struct {
			Code    string `json:"code"`
			Kind    string `json:"kind"`
			OrgID   string `json:"orgId"`
			MaxUses int    `json:"maxUses"`
		} `json:"inviteCode"`
	}
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/enterprise-applications/"+submitted.ID+"/review", map[string]any{
		"decision": "approve", "note": "资料齐全",
	}), &review)
	if review.Application.Status != "approved" || review.Organization.Name != "流光影业" || review.Organization.Status != "active" ||
		review.InviteCode.Code == "" || review.InviteCode.Kind != "org_member" || review.InviteCode.OrgID != review.Organization.ID ||
		review.InviteCode.MaxUses != 10 {
		t.Fatalf("review result: %+v", review)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/enterprise-applications/"+submitted.ID+"/review", map[string]any{
		"decision": "reject",
	}), http.StatusConflict, "conflict")

	// The applicant registers with the issued org invite code and joins the org.
	regRec := f.do(http.MethodPost, "/api/auth/register", map[string]any{
		"accountType": "enterprise", "username": "zhou.enterprise", "password": "long-register-pass-123",
		"companyName": "流光影业", "inviteCode": review.InviteCode.Code, "displayName": "周明",
	}, nil, "")
	var regResult struct {
		UserID string `json:"userId"`
		OrgID  string `json:"orgId"`
	}
	requireAdminOK(t, regRec, &regResult)
	if regResult.OrgID != review.Organization.ID {
		t.Fatalf("registered org = %q, want %q", regResult.OrgID, review.Organization.ID)
	}
}

func TestPromoterAPIRoleIsolation(t *testing.T) {
	f := newAdminAPIFixture(t, true)

	createPromoter := func(username string) (string, string, *http.Cookie) {
		rec := f.adminDo(http.MethodPost, "/api/admin/users", map[string]any{
			"username": username, "password": "long-user-password-123", "role": "promoter",
			"accountType": "personal", "displayName": username,
		})
		var created struct {
			ID string `json:"id"`
		}
		requireAdminOK(t, rec, &created)
		token, _, err := f.store.Login(f.ctx, username, "long-user-password-123", time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return created.ID, token, &http.Cookie{Name: "creative_session", Value: token}
	}
	promoterA, _, cookieA := createPromoter("promoter.a")
	promoterB, _, cookieB := createPromoter("promoter.b")
	normalID, normalToken := f.seedUserViaAdmin("normal.user", 10)

	var assignA, assignB struct {
		Assignment adminPromotionAssignmentDTO `json:"assignment"`
	}
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/promotions/assignments", map[string]any{
		"promoterUserId": promoterA, "productId": "sku-100", "productTitle": "修护精华", "salePrice": 199,
	}), &assignA)
	requireAdminOK(t, f.adminDo(http.MethodPost, "/api/admin/promotions/assignments", map[string]any{
		"promoterUserId": promoterB, "productId": "sku-200", "productTitle": "保湿面霜",
	}), &assignB)
	if assignA.Assignment.ID == "" || assignA.Assignment.ProductID != "sku-100" {
		t.Fatalf("created assignment A: %+v", assignA)
	}
	requireAdminError(t, f.adminDo(http.MethodPost, "/api/admin/promotions/assignments", map[string]any{
		"promoterUserId": normalID, "productId": "sku-300", "productTitle": "非法归属",
	}), http.StatusForbidden, "forbidden")

	var listA struct {
		Assignments []map[string]any `json:"assignments"`
		Total       int              `json:"total"`
	}
	requireAdminOK(t, f.do(http.MethodGet, "/api/promoter/assignments", nil, cookieA, promoterA), &listA)
	if listA.Total != 1 || len(listA.Assignments) != 1 || listA.Assignments[0]["productId"] != "sku-100" {
		t.Fatalf("promoter A list: %+v", listA)
	}
	var listB struct {
		Assignments []map[string]any `json:"assignments"`
		Total       int              `json:"total"`
	}
	requireAdminOK(t, f.do(http.MethodGet, "/api/promoter/assignments", nil, cookieB, promoterB), &listB)
	if listB.Total != 1 || len(listB.Assignments) != 1 || listB.Assignments[0]["productId"] != "sku-200" {
		t.Fatalf("promoter B list: %+v", listB)
	}
	var stats struct {
		AssignedProductCount int64  `json:"assignedProductCount"`
		RelatedVideoCount    int64  `json:"relatedVideoCount"`
		AttributionStatus    string `json:"attributionStatus"`
	}
	requireAdminOK(t, f.do(http.MethodGet, "/api/promoter/stats", nil, cookieA, promoterA), &stats)
	if stats.AssignedProductCount != 1 || stats.AttributionStatus != "pending_integration" {
		t.Fatalf("promoter A stats: %+v", stats)
	}

	// Wrong workspace binding for the same cookie must be rejected.
	requireAdminError(t, f.do(http.MethodGet, "/api/promoter/assignments", nil, cookieA, promoterB), http.StatusConflict, "workspace_session_changed")
	// Promoter cannot read another promoter's data by any caller-supplied param.
	var spoofed struct {
		Assignments []map[string]any `json:"assignments"`
		Total       int              `json:"total"`
	}
	requireAdminOK(t, f.do(http.MethodGet, "/api/promoter/assignments?promoterUserId="+promoterB, nil, cookieA, promoterA), &spoofed)
	if spoofed.Total != 1 || spoofed.Assignments[0]["productId"] != "sku-100" {
		t.Fatalf("promoter A spoof response: %+v", spoofed)
	}

	normalCookie := &http.Cookie{Name: "creative_session", Value: normalToken}
	requireAdminError(t, f.do(http.MethodGet, "/api/promoter/assignments", nil, normalCookie, normalID), http.StatusForbidden, "forbidden")
	requireAdminError(t, f.do(http.MethodGet, "/api/promoter/stats", nil, f.adminCookie, f.admin.ID), http.StatusForbidden, "forbidden")
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/promotions/assignments", nil, cookieA, promoterA), http.StatusForbidden, "forbidden")
	requireAdminError(t, f.do(http.MethodGet, "/api/admin/enterprise-applications", nil, cookieA, promoterA), http.StatusForbidden, "forbidden")

	// Server-rendered React page access: promoter allowed, regular user denied.
	pageRec := f.do(http.MethodGet, "/promoter", nil, cookieA, "")
	if pageRec.Code != http.StatusOK {
		t.Fatalf("promoter page status = %d %s", pageRec.Code, pageRec.Body.String())
	}
	if denied := f.do(http.MethodGet, "/promoter", nil, normalCookie, ""); denied.Code != http.StatusForbidden {
		t.Fatalf("normal user promoter page status = %d %s", denied.Code, denied.Body.String())
	}
	adminPage := f.do(http.MethodGet, "/admin/promotions", nil, f.adminCookie, "")
	if adminPage.Code != http.StatusOK {
		t.Fatalf("admin promotions page status = %d %s", adminPage.Code, adminPage.Body.String())
	}

	requireAdminOK(t, f.adminDo(http.MethodDelete, "/api/admin/promotions/assignments/"+assignA.Assignment.ID, nil), nil)
	var afterDelete struct {
		Assignments []map[string]any `json:"assignments"`
		Total       int              `json:"total"`
	}
	requireAdminOK(t, f.do(http.MethodGet, "/api/promoter/assignments", nil, cookieA, promoterA), &afterDelete)
	if afterDelete.Total != 0 || len(afterDelete.Assignments) != 0 {
		t.Fatalf("promoter A after unassign: %+v", afterDelete)
	}
}
