package creativestudio

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAdminAccountLifecycle(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()

	account, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "Boss.User", Secret: testPassword, AccountType: "enterprise",
		CompanyName: "Kick Co", DisplayName: "Kick Boss", InitialCredits: 50, OperationID: "create-op-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	if account.Username != "boss.user" || account.AccountType != "enterprise" || account.RegisterSource != "admin_created" ||
		account.Credits != 50 || account.DisplayName != "Kick Boss" || account.PasswordHash != "" {
		t.Fatalf("created account: %#v", account)
	}
	var org Organization
	if err = db.Where("owner_user_id = ?", account.ID).Take(&org).Error; err != nil {
		t.Fatal(err)
	}
	if org.Name != "Kick Co" || org.NormalizedName != "kick co" || org.Status != "active" {
		t.Fatalf("created org: %#v", org)
	}
	var ownerMember OrgMember
	if err = db.Where("org_id = ? AND user_id = ?", org.ID, account.ID).Take(&ownerMember).Error; err != nil || ownerMember.OrgRole != "org_owner" {
		t.Fatalf("owner membership: %#v %v", ownerMember, err)
	}
	var createLedger Ledger
	if err = db.Where("id = ?", "create-op-0001").Take(&createLedger).Error; err != nil {
		t.Fatal(err)
	}
	if createLedger.AccountID != account.ID || createLedger.ActorID != adminID || createLedger.Delta != 50 || createLedger.Reason != "admin_create_credits" {
		t.Fatalf("create ledger: %#v", createLedger)
	}
	var auditCount int64
	db.Model(&Audit{}).Where("action = ? AND target_id = ?", "admin_create_account", account.ID).Count(&auditCount)
	if auditCount != 1 {
		t.Fatalf("admin create audit = %d", auditCount)
	}

	if _, err = store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{Username: "boss.user", Secret: testPassword}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate username = %v", err)
	}
	if _, err = store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{Username: "other.user", Secret: testPassword, InitialCredits: 5, OperationID: "create-op-0001"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate operation id = %v", err)
	}
	if _, err = store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{Username: "boss.dup", Secret: testPassword, AccountType: "enterprise", CompanyName: "  kick   co "}); !errors.Is(err, ErrOrgNameTaken) {
		t.Fatalf("duplicate company = %v", err)
	}
	if _, err = store.AdminCreateAccount(ctx, "not-admin", AdminCreateAccountInput{Username: "nope.user", Secret: testPassword}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin create = %v", err)
	}
	for _, bad := range []AdminCreateAccountInput{
		{Username: "bad.personal", Secret: testPassword, AccountType: "personal", CompanyName: "Nope"},
		{Username: "bad.enterprise", Secret: testPassword, AccountType: "enterprise"},
		{Username: "bad.enterprise2", Secret: testPassword, AccountType: "enterprise", CompanyName: "Dup Co", OrgID: org.ID},
		{Username: "bad.credits", Secret: testPassword, InitialCredits: -1},
		{Username: "bad.op", Secret: testPassword, InitialCredits: 5, OperationID: "short"},
		{Username: "bad.role", Secret: testPassword, Role: "owner"},
		{Username: "bad.type", Secret: testPassword, AccountType: "team"},
		{Username: "bad.secret", Secret: "short"},
	} {
		if _, err = store.AdminCreateAccount(ctx, adminID, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid admin create accepted %#v: %v", bad, err)
		}
	}

	member, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "member.user", Secret: testPassword, AccountType: "enterprise", OrgID: org.ID, DisplayName: "Member One",
	})
	if err != nil {
		t.Fatal(err)
	}
	if member.AccountType != "enterprise" || member.RegisterSource != "admin_created" || member.Credits != 0 {
		t.Fatalf("joined member: %#v", member)
	}
	var memberRow OrgMember
	if err = db.Where("org_id = ? AND user_id = ?", org.ID, member.ID).Take(&memberRow).Error; err != nil || memberRow.OrgRole != "org_member" {
		t.Fatalf("member row: %#v %v", memberRow, err)
	}

	token, logged, err := store.login(ctx, "member.user", testPassword, time.Hour, "198.51.100.7")
	if err != nil {
		t.Fatal(err)
	}
	if logged.LastLoginAt == nil || logged.LastLoginIP != "198.51.100.7" {
		t.Fatalf("login metadata not returned: %#v", logged)
	}
	var savedLogin Account
	if err = db.Where("id = ?", member.ID).Take(&savedLogin).Error; err != nil || savedLogin.LastLoginAt == nil || savedLogin.LastLoginIP != "198.51.100.7" {
		t.Fatalf("stored login metadata: %#v %v", savedLogin, err)
	}
	if _, err = store.Authenticate(ctx, token); err != nil {
		t.Fatal(err)
	}

	if err = store.SetAccountDisabled(ctx, adminID, adminID, true, "self"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("self disable = %v", err)
	}
	if err = store.SetAccountDisabled(ctx, adminID, "missing-account", true, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing disable = %v", err)
	}
	if err = store.SetAccountDisabled(ctx, adminID, member.ID, true, "abuse policy"); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Authenticate(ctx, token); !errors.Is(err, ErrCredentials) {
		t.Fatalf("disabled account session still valid = %v", err)
	}
	var disabled Account
	if err = db.Where("id = ?", member.ID).Take(&disabled).Error; err != nil || !disabled.Disabled || disabled.DisabledReason != "abuse policy" || disabled.DisabledAt == nil {
		t.Fatalf("disabled account fields: %#v %v", disabled, err)
	}
	if err = store.SetAccountDisabled(ctx, adminID, member.ID, false, ""); err != nil {
		t.Fatal(err)
	}
	var enabled Account
	db.Where("id = ?", member.ID).Take(&enabled)
	if enabled.Disabled || enabled.DisabledReason != "" || enabled.DisabledAt != nil {
		t.Fatalf("re-enabled fields: %#v", enabled)
	}

	token, _, err = store.login(ctx, "member.user", testPassword, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.RevokeAccountSessions(ctx, "not-admin", member.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin revoke = %v", err)
	}
	if err = store.RevokeAccountSessions(ctx, adminID, member.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Authenticate(ctx, token); !errors.Is(err, ErrCredentials) {
		t.Fatalf("revoked session valid = %v", err)
	}

	token, _, err = store.login(ctx, "member.user", testPassword, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	const newPassword = "new-example-password-2026"
	if err = store.ResetAccountPassword(ctx, adminID, member.ID, "short"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("weak reset accepted = %v", err)
	}
	if err = store.ResetAccountPassword(ctx, adminID, member.ID, newPassword); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Authenticate(ctx, token); !errors.Is(err, ErrCredentials) {
		t.Fatalf("reset password kept session = %v", err)
	}
	if _, _, err = store.login(ctx, "member.user", testPassword, time.Hour, ""); !errors.Is(err, ErrCredentials) {
		t.Fatalf("old password survived reset = %v", err)
	}
	_, relogged, err := store.login(ctx, "member.user", newPassword, time.Hour, "")
	if err != nil || !relogged.MustChangePassword {
		t.Fatalf("new password login: %#v %v", relogged, err)
	}
	if err = store.ResetAccountPassword(ctx, adminID, "missing-account", newPassword); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing reset = %v", err)
	}

	if err = store.AdjustAccountCredits(ctx, adminID, member.ID, 100, "topup", "adjust-op-0001"); err != nil {
		t.Fatal(err)
	}
	if err = store.AdjustAccountCredits(ctx, adminID, member.ID, 100, "topup", "adjust-op-0001"); err != nil {
		t.Fatal(err)
	}
	if err = store.AdjustAccountCredits(ctx, adminID, member.ID, 90, "topup", "adjust-op-0001"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflicting replay = %v", err)
	}
	if err = store.AdjustAccountCredits(ctx, adminID, member.ID, -500, "refund", "adjust-op-0002"); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("overdraft = %v", err)
	}
	if err = store.AdjustAccountCredits(ctx, adminID, member.ID, -20, "correction", "adjust-op-0003"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		delta  int64
		op     string
		reason string
	}{
		{0, "adjust-op-0004", "zero"},
		{10, "short", "op"},
		{10, "adjust-op-0005", ""},
	} {
		if err = store.AdjustAccountCredits(ctx, adminID, member.ID, bad.delta, bad.reason, bad.op); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid adjustment accepted %#v: %v", bad, err)
		}
	}
	if err = store.AdjustAccountCredits(ctx, "not-admin", member.ID, 10, "x", "adjust-op-0006"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin adjust = %v", err)
	}
	if err = store.AdjustAccountCredits(ctx, adminID, "missing-account", 10, "x", "adjust-op-0007"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing adjust = %v", err)
	}
	var balance Account
	db.Where("id = ?", member.ID).Take(&balance)
	if balance.Credits != 80 {
		t.Fatalf("adjusted balance = %d", balance.Credits)
	}
	var adjustLedgerCount int64
	db.Model(&Ledger{}).Where("account_id = ?", member.ID).Count(&adjustLedgerCount)
	if adjustLedgerCount != 2 {
		t.Fatalf("member ledger count = %d", adjustLedgerCount)
	}

	personal, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "personal.only", Secret: testPassword, DisplayName: "Personal Display",
	})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err = store.login(ctx, "member.user", newPassword, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Authenticate(ctx, token); err != nil {
		t.Fatal(err)
	}

	items, total, err := store.ListAccountsFiltered(ctx, adminID, AccountFilter{AccountType: "enterprise", Page: 1, PageSize: 20})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("enterprise filter: total=%d len=%d %v", total, len(items), err)
	}
	for _, item := range items {
		if item.OrgName != "Kick Co" || item.OrgID != org.ID || (item.OrgRole != "org_owner" && item.OrgRole != "org_member") {
			t.Fatalf("org annotation: %#v", item)
		}
	}
	items, total, err = store.ListAccountsFiltered(ctx, adminID, AccountFilter{Query: "Personal Display"})
	if err != nil || total != 1 || items[0].ID != personal.ID {
		t.Fatalf("query display name: %#v %d %v", items, total, err)
	}
	items, total, err = store.ListAccountsFiltered(ctx, adminID, AccountFilter{OrgID: org.ID})
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("org filter: %d %d %v", total, len(items), err)
	}
	items, total, err = store.ListAccountsFiltered(ctx, adminID, AccountFilter{Page: 1, PageSize: 1})
	if err != nil || total < 3 || len(items) != 1 {
		t.Fatalf("paging filter: total=%d len=%d %v", total, len(items), err)
	}
	if _, _, err = store.ListAccountsFiltered(ctx, adminID, AccountFilter{AccountType: "team"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad account type filter = %v", err)
	}
	if _, _, err = store.ListAccountsFiltered(ctx, adminID, AccountFilter{Status: "paused"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad status filter = %v", err)
	}
	if _, _, err = store.ListAccountsFiltered(ctx, adminID, AccountFilter{PageSize: 500}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized page filter = %v", err)
	}
	if _, _, err = store.ListAccountsFiltered(ctx, "not-admin", AccountFilter{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin filter = %v", err)
	}

	detail, err := store.GetAccountDetail(ctx, adminID, member.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Account.ID != member.ID || len(detail.Organizations) != 1 || detail.Organizations[0].Organization.ID != org.ID ||
		detail.Organizations[0].OrgRole != "org_member" || detail.ActiveSessions < 1 || len(detail.RecentLedger) != 2 {
		t.Fatalf("account detail: %#v", detail)
	}
	if _, err = store.GetAccountDetail(ctx, "not-admin", member.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin detail = %v", err)
	}
	if _, err = store.GetAccountDetail(ctx, adminID, "missing-account"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing detail = %v", err)
	}
}

func TestOrganizationMembersCreditsAndSuspension(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()

	ownerA, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "alpha.owner", Secret: testPassword, AccountType: "enterprise", CompanyName: "Alpha Holdings",
	})
	if err != nil {
		t.Fatal(err)
	}
	ownerB, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "beta.owner", Secret: testPassword, AccountType: "enterprise", CompanyName: "Beta Holdings",
	})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{
		Username: "worker.one", Secret: testPassword, DisplayName: "Worker One",
	})
	if err != nil {
		t.Fatal(err)
	}
	var orgA, orgB Organization
	if err = db.Where("owner_user_id = ?", ownerA.ID).Take(&orgA).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Where("owner_user_id = ?", ownerB.ID).Take(&orgB).Error; err != nil {
		t.Fatal(err)
	}

	if _, _, err = store.ListOrganizations(ctx, "not-admin", "", "", 1, 20); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin list orgs = %v", err)
	}
	if err = store.AddOrgMember(ctx, "not-admin", orgA.ID, worker.ID, "org_member", 0); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin add member = %v", err)
	}
	if _, err = store.ListOrgMembers(ctx, "not-admin", orgA.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin list members = %v", err)
	}
	status := "suspended"
	if _, err = store.UpdateOrganization(ctx, "not-admin", orgA.ID, OrgPatch{Status: &status}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin update org = %v", err)
	}

	if err = store.AddOrgMember(ctx, adminID, orgA.ID, worker.ID, "org_member", 100); err != nil {
		t.Fatal(err)
	}
	var workerAfter Account
	db.Where("id = ?", worker.ID).Take(&workerAfter)
	if workerAfter.AccountType != "enterprise" {
		t.Fatalf("member account type = %q", workerAfter.AccountType)
	}
	if err = store.UpdateOrgMember(ctx, adminID, orgA.ID, worker.ID, "org_manager", 200, "active"); err != nil {
		t.Fatal(err)
	}
	if err = store.UpdateOrgMember(ctx, adminID, orgA.ID, ownerA.ID, "org_manager", 0, "active"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("owner demotion accepted = %v", err)
	}
	if err = store.UpdateOrgMember(ctx, adminID, orgA.ID, worker.ID, "bad-role", 200, "active"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad member role = %v", err)
	}
	if err = store.UpdateOrgMember(ctx, adminID, orgA.ID, worker.ID, "org_manager", -1, "active"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative quota = %v", err)
	}
	if err = store.UpdateOrgMember(ctx, adminID, orgA.ID, worker.ID, "org_manager", 200, "paused"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad member status = %v", err)
	}
	if err = store.UpdateOrgMember(ctx, adminID, orgA.ID, "missing-user", "org_member", 0, "active"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing member update = %v", err)
	}
	if err = store.AddOrgMember(ctx, adminID, orgA.ID, worker.ID, "org_member", 0); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate member = %v", err)
	}
	if err = store.AddOrgMember(ctx, adminID, orgA.ID, "missing-user", "org_member", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing user add = %v", err)
	}
	if err = store.AddOrgMember(ctx, adminID, "missing-org", worker.ID, "org_member", 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing org add = %v", err)
	}

	members, err := store.ListOrgMembers(ctx, adminID, orgA.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("org members: %d %v", len(members), err)
	}
	if members[0].UserID != ownerA.ID || members[0].OrgRole != "org_owner" || members[0].Username != "alpha.owner" {
		t.Fatalf("owner member view: %#v", members[0])
	}
	if members[1].UserID != worker.ID || members[1].OrgRole != "org_manager" || members[1].MonthlyQuota != 200 || members[1].AccountType != "enterprise" {
		t.Fatalf("worker member view: %#v", members[1])
	}
	if _, err = store.ListOrgMembers(ctx, adminID, "missing-org"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing org members = %v", err)
	}

	seatLimit := 2
	if _, err = store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{SeatLimit: &seatLimit}); err != nil {
		t.Fatal(err)
	}
	extra, err := store.AdminCreateAccount(ctx, adminID, AdminCreateAccountInput{Username: "extra.user", Secret: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.AddOrgMember(ctx, adminID, orgA.ID, extra.ID, "org_member", 0); !errors.Is(err, ErrOrgSeatLimit) {
		t.Fatalf("seat limit = %v", err)
	}

	ownerToken, _, err := store.login(ctx, "alpha.owner", testPassword, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	workerToken, _, err := store.login(ctx, "worker.one", testPassword, time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Authenticate(ctx, ownerToken); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Authenticate(ctx, workerToken); err != nil {
		t.Fatal(err)
	}
	updated, err := store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{Status: &status})
	if err != nil || updated.Status != "suspended" {
		t.Fatalf("suspend org: %#v %v", updated, err)
	}
	if _, err = store.Authenticate(ctx, ownerToken); !errors.Is(err, ErrCredentials) {
		t.Fatalf("owner session survived suspension = %v", err)
	}
	if _, err = store.Authenticate(ctx, workerToken); !errors.Is(err, ErrCredentials) {
		t.Fatalf("member session survived suspension = %v", err)
	}
	var remainingSessions int64
	db.Model(&Session{}).Where("account_id IN ?", []string{ownerA.ID, worker.ID}).Count(&remainingSessions)
	if remainingSessions != 0 {
		t.Fatalf("remaining sessions after suspension = %d", remainingSessions)
	}
	if err = store.AddOrgMember(ctx, adminID, orgA.ID, extra.ID, "org_member", 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("add member to suspended org = %v", err)
	}

	active := "active"
	if _, err = store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{Status: &active}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Authenticate(ctx, ownerToken); !errors.Is(err, ErrCredentials) {
		t.Fatalf("suspended session revived = %v", err)
	}
	if _, _, err = store.login(ctx, "alpha.owner", testPassword, time.Hour, ""); err != nil {
		t.Fatal(err)
	}

	dupName := "  beta   holdings "
	if _, err = store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{Name: &dupName}); !errors.Is(err, ErrOrgNameTaken) {
		t.Fatalf("duplicate org rename = %v", err)
	}
	sameName := "ALPHA   holdings"
	renamed, err := store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{Name: &sameName})
	if err != nil || renamed.Name != "ALPHA holdings" {
		t.Fatalf("rename org: %#v %v", renamed, err)
	}
	badDiscount := 500
	if _, err = store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{DiscountBps: &badDiscount}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad discount = %v", err)
	}
	badConcurrency := 0
	if _, err = store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{ConcurrencyLimit: &badConcurrency}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad concurrency = %v", err)
	}
	badStatus := "paused"
	if _, err = store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{Status: &badStatus}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad org status = %v", err)
	}
	contact := "Li Si"
	discount := 8500
	concurrency := 3
	adjusted, err := store.UpdateOrganization(ctx, adminID, orgA.ID, OrgPatch{ContactName: &contact, DiscountBps: &discount, ConcurrencyLimit: &concurrency})
	if err != nil || adjusted.ContactName != "Li Si" || adjusted.DiscountBps != 8500 || adjusted.ConcurrencyLimit != 3 {
		t.Fatalf("org patch: %#v %v", adjusted, err)
	}
	if _, err = store.UpdateOrganization(ctx, adminID, "missing-org", OrgPatch{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing org update = %v", err)
	}

	if err = store.AdjustOrganizationCredits(ctx, "not-admin", orgA.ID, 10, "x", "org-credit-op-01"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin org credit = %v", err)
	}
	if err = store.AdjustOrganizationCredits(ctx, adminID, orgA.ID, 0, "x", "org-credit-op-01"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("zero org credit = %v", err)
	}
	if err = store.AdjustOrganizationCredits(ctx, adminID, orgA.ID, 10, "x", "short"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad org op id = %v", err)
	}
	if err = store.AdjustOrganizationCredits(ctx, adminID, orgA.ID, 200, "monthly topup", "org-credit-op-01"); err != nil {
		t.Fatal(err)
	}
	if err = store.AdjustOrganizationCredits(ctx, adminID, orgA.ID, 200, "monthly topup", "org-credit-op-01"); err != nil {
		t.Fatal(err)
	}
	if err = store.AdjustOrganizationCredits(ctx, adminID, orgA.ID, 100, "monthly topup", "org-credit-op-01"); !errors.Is(err, ErrConflict) {
		t.Fatalf("org credit conflict = %v", err)
	}
	if err = store.AdjustOrganizationCredits(ctx, adminID, orgA.ID, -50, "refund", "org-credit-op-02"); err != nil {
		t.Fatal(err)
	}
	if err = store.AdjustOrganizationCredits(ctx, adminID, orgA.ID, -1000, "too much", "org-credit-op-03"); !errors.Is(err, ErrInsufficientCredits) {
		t.Fatalf("org overdraft = %v", err)
	}
	if err = store.AdjustOrganizationCredits(ctx, adminID, "missing-org", 10, "x", "org-credit-op-04"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing org credit = %v", err)
	}
	var refreshedOrg Organization
	db.Where("id = ?", orgA.ID).Take(&refreshedOrg)
	if refreshedOrg.Credits != 150 {
		t.Fatalf("org credits = %d", refreshedOrg.Credits)
	}
	var orgLedger Ledger
	if err = db.Where("id = ?", "org-credit-op-01").Take(&orgLedger).Error; err != nil {
		t.Fatal(err)
	}
	if orgLedger.AccountID != "org:"+orgA.ID || orgLedger.Delta != 200 || orgLedger.ActorID != adminID {
		t.Fatalf("org ledger: %#v", orgLedger)
	}

	rows, total, err := store.ListOrganizations(ctx, adminID, "", "", 1, 10)
	if err != nil || total != 2 || len(rows) != 2 {
		t.Fatalf("list orgs: %d %d %v", total, len(rows), err)
	}
	rows, total, err = store.ListOrganizations(ctx, adminID, "alpha", "active", 0, 0)
	if err != nil || total != 1 || rows[0].ID != orgA.ID {
		t.Fatalf("query orgs: %#v %d %v", rows, total, err)
	}
	rows, total, err = store.ListOrganizations(ctx, adminID, "", "suspended", 1, 10)
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("suspended orgs: %d %v", total, err)
	}
	if _, _, err = store.ListOrganizations(ctx, adminID, "", "paused", 1, 10); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad org status filter = %v", err)
	}
	if _, _, err = store.ListOrganizations(ctx, adminID, "", "", 1, 201); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad org page size = %v", err)
	}
	rows, total, err = store.ListOrganizations(ctx, adminID, "", "", 1, 1)
	if err != nil || total != 2 || len(rows) != 1 {
		t.Fatalf("paged orgs: %d %d %v", total, len(rows), err)
	}
	if _, total, err = store.ListOrganizations(ctx, adminID, "", "", 0, 20); err != nil || total != 2 {
		t.Fatalf("zero org page default = %d %v", total, err)
	}

	memberships, err := store.ListUserOrganizations(ctx, worker.ID)
	if err != nil || len(memberships) != 1 || memberships[0].Organization.ID != orgA.ID ||
		memberships[0].OrgRole != "org_manager" || memberships[0].Organization.Name != "ALPHA holdings" || memberships[0].Status != "active" {
		t.Fatalf("user orgs: %#v %v", memberships, err)
	}
	ownerMemberships, err := store.ListUserOrganizations(ctx, ownerA.ID)
	if err != nil || len(ownerMemberships) != 1 || ownerMemberships[0].OrgRole != "org_owner" {
		t.Fatalf("owner orgs: %#v %v", ownerMemberships, err)
	}
	empty, err := store.ListUserOrganizations(ctx, ownerB.ID)
	if err != nil || len(empty) != 1 || empty[0].Organization.ID != orgB.ID {
		t.Fatalf("ownerB orgs: %#v %v", empty, err)
	}
	if _, err = store.ListUserOrganizations(ctx, "missing-user"); err != nil {
		t.Fatalf("missing user orgs: %v", err)
	}
	if _, err = store.ListUserOrganizations(ctx, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty user orgs = %v", err)
	}
	var orgAuditCount int64
	db.Model(&Audit{}).Where("action = ? AND target_id = ?", "org_credit_adjust", orgA.ID).Count(&orgAuditCount)
	if orgAuditCount != 2 {
		t.Fatalf("org credit audits = %d", orgAuditCount)
	}
}
