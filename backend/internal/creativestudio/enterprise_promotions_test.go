package creativestudio

import (
	"context"
	"errors"
	"testing"
)

func TestEnterpriseApplicationReviewProvisioning(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()

	app, err := store.SubmitEnterpriseApplication(ctx, EnterpriseApplicationInput{
		CompanyName: "  Star   Media ", ContactName: "张三", ContactPhone: "138 0000 0000",
		ContactEmail: "ops@example.test", Note: "团队 20 人",
	})
	if err != nil {
		t.Fatal(err)
	}
	if app.Status != "pending" || app.CompanyName != "Star Media" || app.NormalizedName != "star media" {
		t.Fatalf("submitted application = %#v", app)
	}
	if _, err := store.SubmitEnterpriseApplication(ctx, EnterpriseApplicationInput{
		CompanyName: "star media", ContactName: "李四", ContactPhone: "13900000000",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate pending = %v", err)
	}
	for _, bad := range []EnterpriseApplicationInput{
		{CompanyName: "", ContactName: "张三", ContactPhone: "13800000000"},
		{CompanyName: "Bad Phone Co", ContactName: "张三", ContactPhone: "abc"},
		{CompanyName: "Bad Email Co", ContactName: "张三", ContactPhone: "13800000000", ContactEmail: "not-an-email"},
		{CompanyName: "No Contact Co", ContactPhone: "13800000000"},
	} {
		if _, err := store.SubmitEnterpriseApplication(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid application %#v = %v", bad, err)
		}
	}
	if _, _, _, err := store.ReviewEnterpriseApplication(ctx, "not-admin", app.ID, "approve", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin review = %v", err)
	}
	reviewed, org, invite, err := store.ReviewEnterpriseApplication(ctx, adminID, app.ID, "approve", "资料齐全")
	if err != nil {
		t.Fatal(err)
	}
	if reviewed.Status != "approved" || reviewed.ReviewedBy != adminID || reviewed.ReviewedAt == nil {
		t.Fatalf("reviewed application = %#v", reviewed)
	}
	if org == nil || org.Name != "Star Media" || org.Status != "active" || org.SeatLimit != 10 || org.ContactName != "张三" {
		t.Fatalf("provisioned org = %#v", org)
	}
	if invite == nil || invite.Kind != "org_member" || invite.OrgID != org.ID || invite.MaxUses != 10 {
		t.Fatalf("provisioned invite = %#v", invite)
	}
	if _, _, _, err := store.ReviewEnterpriseApplication(ctx, adminID, app.ID, "reject", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("second review = %v", err)
	}
	if _, err := store.SubmitEnterpriseApplication(ctx, EnterpriseApplicationInput{
		CompanyName: "STAR MEDIA", ContactName: "王五", ContactPhone: "13700000000",
	}); !errors.Is(err, ErrOrgNameTaken) {
		t.Fatalf("existing org name = %v", err)
	}
	if _, err := store.SubmitEnterpriseApplication(ctx, EnterpriseApplicationInput{
		CompanyName: "Reject Co", ContactName: "赵六", ContactPhone: "13600000000",
	}); err != nil {
		t.Fatal(err)
	}
	rows, total, err := store.ListEnterpriseApplications(ctx, adminID, "pending", "reject", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("pending list = %#v total=%d", rows, total)
	}
	rejected, rOrg, rInvite, err := store.ReviewEnterpriseApplication(ctx, adminID, rows[0].ID, "reject", "资料不完整")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != "rejected" || rOrg != nil || rInvite != nil {
		t.Fatalf("reject result = %#v %#v %#v", rejected, rOrg, rInvite)
	}
	var auditCount int64
	db.Model(&Audit{}).Where("action = ?", "enterprise_application_review").Count(&auditCount)
	if auditCount != 2 {
		t.Fatalf("review audit count = %d", auditCount)
	}
}

func TestPromoterRoleAndAssignmentIsolation(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()

	promoterA, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "promoter.a", Secret: testPassword, Role: "promoter", AccountType: "personal",
	})
	if err != nil {
		t.Fatal(err)
	}
	promoterB, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "promoter.b", Secret: testPassword, Role: "promoter", AccountType: "personal",
	})
	if err != nil {
		t.Fatal(err)
	}
	normalUser, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "normal.c", Secret: testPassword, Role: "user", AccountType: "personal",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetAccountRole(ctx, adminID, normalUser.ID, "promoter"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAccountRole(ctx, adminID, normalUser.ID, "user"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAccountRole(ctx, adminID, adminID, "promoter"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("self role change = %v", err)
	}
	if err := store.SetAccountRole(ctx, "not-admin", normalUser.ID, "promoter"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin role change = %v", err)
	}

	matched, total, err := store.ListAccountsFiltered(ctx, adminID, AccountFilter{Role: "promoter", Page: 1, PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(matched) != 2 {
		t.Fatalf("promoter filter = %#v total=%d", matched, total)
	}

	if _, err := store.CreatePromotionAssignment(ctx, adminID, CreatePromotionAssignmentInput{
		PromoterUserID: normalUser.ID, ProductID: "sku-1", ProductTitle: "精华",
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("assign to non-promoter = %v", err)
	}
	assignA, err := store.CreatePromotionAssignment(ctx, adminID, CreatePromotionAssignmentInput{
		PromoterUserID: promoterA.ID, ProductID: "sku-1", ProductTitle: "修护精华", ShopName: "官方旗舰店", SalePrice: 199,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreatePromotionAssignment(ctx, adminID, CreatePromotionAssignmentInput{
		PromoterUserID: promoterA.ID, ProductID: "sku-1", ProductTitle: "重复商品",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate assignment = %v", err)
	}
	if _, err := store.CreatePromotionAssignment(ctx, adminID, CreatePromotionAssignmentInput{
		PromoterUserID: promoterB.ID, ProductID: "sku-2", ProductTitle: "面霜",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreatePromotionAssignment(ctx, promoterA.ID, CreatePromotionAssignmentInput{
		PromoterUserID: promoterA.ID, ProductID: "sku-3", ProductTitle: "越权",
	}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("promoter admin create = %v", err)
	}

	if err := db.Exec("CREATE TABLE commerce_projects (id text primary key, owner_id text, product_id text, outputs text)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO commerce_projects (id, owner_id, product_id, outputs) VALUES (?,?,?,?)",
		"proj-a1", promoterA.ID, "sku-1", `[{"id":"v1"},{"id":"v2"}]`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO commerce_projects (id, owner_id, product_id, outputs) VALUES (?,?,?,?)",
		"proj-b1", promoterB.ID, "sku-1", `[{"id":"v3"}]`).Error; err != nil {
		t.Fatal(err)
	}

	viewA, err := store.ListPromoterAssignments(ctx, promoterA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(viewA) != 1 || viewA[0].ID != assignA.ID || viewA[0].ProductID != "sku-1" {
		t.Fatalf("promoter A view = %#v", viewA)
	}
	if viewA[0].RelatedProjectCount != 1 || viewA[0].RelatedVideoCount != 2 {
		t.Fatalf("promoter A related counts = %#v", viewA[0])
	}
	viewB, err := store.ListPromoterAssignments(ctx, promoterB.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(viewB) != 1 || viewB[0].ProductID != "sku-2" || viewB[0].RelatedProjectCount != 0 {
		t.Fatalf("promoter B view = %#v", viewB)
	}
	if _, err := store.ListPromoterAssignments(ctx, normalUser.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("normal user promoter read = %v", err)
	}
	if _, err := store.ListPromoterAssignments(ctx, adminID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("admin promoter read = %v", err)
	}
	stats, err := store.PromoterStats(ctx, promoterA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stats.AssignedProductCount != 1 || stats.RelatedProjectCount != 1 || stats.RelatedVideoCount != 2 ||
		stats.LeadCount != 0 || stats.OrderCount != 0 || stats.AttributionStatus != "pending_integration" {
		t.Fatalf("promoter stats = %#v", stats)
	}
	if err := store.DeletePromotionAssignment(ctx, promoterA.ID, assignA.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("promoter delete = %v", err)
	}
	if err := store.DeletePromotionAssignment(ctx, adminID, assignA.ID); err != nil {
		t.Fatal(err)
	}
	viewA, err = store.ListPromoterAssignments(ctx, promoterA.ID)
	if err != nil || len(viewA) != 0 {
		t.Fatalf("promoter A after delete = %#v %v", viewA, err)
	}
}
