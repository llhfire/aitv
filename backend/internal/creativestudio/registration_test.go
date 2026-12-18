package creativestudio

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
)

const testPassword = "example-only-password"

func bootstrapAdminFixture(t *testing.T) (*Store, *gorm.DB, string) {
	t.Helper()
	store, db := fixture(t)
	ctx := context.Background()
	if err := store.BootstrapAdmin(ctx, "admin@example.test", testPassword); err != nil {
		t.Fatal(err)
	}
	var admin Account
	if err := db.Where("username = ?", "admin@example.test").Take(&admin).Error; err != nil {
		t.Fatal(err)
	}
	return store, db, admin.ID
}

func TestRegistrationModesAndEnterpriseDedup(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()

	settings, err := store.GetRegistrationSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Mode != RegistrationModeInviteOnly || settings.DefaultBonusCredits != 0 ||
		settings.DefaultOrgSeatLimit != 10 || settings.CreditYuanRate != 10 {
		t.Fatalf("unexpected defaults: %#v", settings)
	}
	if _, err = store.UpdateRegistrationSettings(ctx, "not-admin", settings); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin settings update = %v", err)
	}
	if _, err = store.UpdateRegistrationSettings(ctx, adminID, RegistrationSettings{Mode: "bad", DefaultOrgSeatLimit: 10, CreditYuanRate: 10}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad mode accepted = %v", err)
	}
	if _, err = store.UpdateRegistrationSettings(ctx, adminID, RegistrationSettings{Mode: RegistrationModeOpen, DefaultOrgSeatLimit: 0, CreditYuanRate: 10}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad seat limit accepted = %v", err)
	}

	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "noinvite", Secret: testPassword, AccountType: "personal"}); !errors.Is(err, ErrInviteCodeInvalid) {
		t.Fatalf("invite_only without code = %v", err)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "ab", Secret: testPassword, AccountType: "personal"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short username accepted = %v", err)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "validname", Secret: "short", AccountType: "personal"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("weak password accepted = %v", err)
	}

	codes, err := store.CreateInviteCodes(ctx, adminID, CreateInviteCodesInput{Kind: "personal", MaxUses: 2, BonusCredits: 7})
	if err != nil || len(codes) != 1 {
		t.Fatalf("create invite: %#v %v", codes, err)
	}
	code := codes[0].Code
	account, err := store.RegisterUser(ctx, RegisterInput{
		Username: "Personal.One", Secret: testPassword, AccountType: "personal",
		DisplayName: "个人一号", InviteCode: strings.ToLower(code), ClientIP: "203.0.113.9",
	})
	if err != nil {
		t.Fatal(err)
	}
	if account.Username != "personal.one" || account.AccountType != "personal" || account.RegisterSource != "invite_code" ||
		account.DisplayName != "个人一号" || account.Credits != 7 || account.PasswordHash != "" {
		t.Fatalf("unexpected registered account: %#v", account)
	}
	var ledger Ledger
	if err := db.Where("id = ?", "register-bonus:"+account.ID).Take(&ledger).Error; err != nil {
		t.Fatal(err)
	}
	if ledger.AccountID != account.ID || ledger.Delta != 7 || ledger.Reason != "register_bonus" {
		t.Fatalf("unexpected register ledger: %#v", ledger)
	}
	var registerAudits int64
	db.Model(&Audit{}).Where("action = ? AND target_id = ?", "register_account", account.ID).Count(&registerAudits)
	if registerAudits != 1 {
		t.Fatalf("register audit count = %d", registerAudits)
	}

	if _, err = store.RegisterUser(ctx, RegisterInput{
		Username: "mismatch", Secret: testPassword, AccountType: "enterprise", CompanyName: "Mismatch Co", InviteCode: code,
	}); !errors.Is(err, ErrInviteCodeInvalid) {
		t.Fatalf("kind mismatch accepted = %v", err)
	}
	var invite InviteCode
	if err = db.Where("code = ?", code).Take(&invite).Error; err != nil || invite.UsedCount != 1 {
		t.Fatalf("used count after mismatch = %d %v", invite.UsedCount, err)
	}
	second, err := store.RegisterUser(ctx, RegisterInput{Username: "personal.two", Secret: testPassword, AccountType: "personal", InviteCode: code})
	if err != nil || second.Credits != 7 {
		t.Fatalf("second use failed: %#v %v", second, err)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "personal.three", Secret: testPassword, AccountType: "personal", InviteCode: code}); !errors.Is(err, ErrInviteCodeInvalid) {
		t.Fatalf("exhausted code accepted = %v", err)
	}

	settings = RegistrationSettings{Mode: RegistrationModeAdminOnly, DefaultBonusCredits: 4, DefaultOrgSeatLimit: 3, CreditYuanRate: 12}
	if _, err = store.UpdateRegistrationSettings(ctx, adminID, settings); err != nil {
		t.Fatal(err)
	}
	openCode, err := store.CreateInviteCodes(ctx, adminID, CreateInviteCodesInput{Kind: "any", MaxUses: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "closed.user", Secret: testPassword, AccountType: "personal", InviteCode: openCode[0].Code}); !errors.Is(err, ErrRegistrationClosed) {
		t.Fatalf("admin_only registration = %v", err)
	}
	var unused InviteCode
	db.Where("code = ?", openCode[0].Code).Take(&unused)
	if unused.UsedCount != 0 {
		t.Fatal("closed registration consumed invite code")
	}

	settings.Mode = RegistrationModeOpen
	if _, err = store.UpdateRegistrationSettings(ctx, adminID, settings); err != nil {
		t.Fatal(err)
	}
	selfAccount, err := store.RegisterUser(ctx, RegisterInput{Username: "self.user", Secret: testPassword, AccountType: "personal"})
	if err != nil {
		t.Fatal(err)
	}
	if selfAccount.RegisterSource != "self" || selfAccount.Credits != 4 || selfAccount.AccountType != "personal" {
		t.Fatalf("open registration account: %#v", selfAccount)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "self.user", Secret: testPassword, AccountType: "personal"}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate username = %v", err)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "personal.company", Secret: testPassword, AccountType: "personal", CompanyName: "Bad Co"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("personal with company accepted = %v", err)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "enterprise.bad", Secret: testPassword, AccountType: "enterprise", CompanyName: "A"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short company accepted = %v", err)
	}

	owner, err := store.RegisterUser(ctx, RegisterInput{
		Username: "enterprise.one", Secret: testPassword, AccountType: "enterprise",
		CompanyName: "  Acme   Studio  ", DisplayName: "Acme Owner",
	})
	if err != nil {
		t.Fatal(err)
	}
	if owner.AccountType != "enterprise" || owner.RegisterSource != "self" || owner.Credits != 0 {
		t.Fatalf("enterprise owner account: %#v", owner)
	}
	var org Organization
	if err = db.Where("owner_user_id = ?", owner.ID).Take(&org).Error; err != nil {
		t.Fatal(err)
	}
	if org.Name != "Acme Studio" || org.NormalizedName != "acme studio" || org.Credits != 4 ||
		org.SeatLimit != 3 || org.Status != "active" || org.DiscountBps != 10000 {
		t.Fatalf("enterprise org: %#v", org)
	}
	var member OrgMember
	if err = db.Where("org_id = ? AND user_id = ?", org.ID, owner.ID).Take(&member).Error; err != nil {
		t.Fatal(err)
	}
	if member.OrgRole != "org_owner" || member.Status != "active" {
		t.Fatalf("enterprise owner membership: %#v", member)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{
		Username: "enterprise.two", Secret: testPassword, AccountType: "enterprise", CompanyName: "ACME   studio",
	}); !errors.Is(err, ErrOrgNameTaken) {
		t.Fatalf("duplicate normalized company accepted = %v", err)
	}

	orgCodes, err := store.CreateInviteCodes(ctx, adminID, CreateInviteCodesInput{Kind: "org_member", OrgID: org.ID, MaxUses: 2, BonusCredits: 9})
	if err != nil {
		t.Fatal(err)
	}
	joined, err := store.RegisterUser(ctx, RegisterInput{
		Username: "member.one", Secret: testPassword, AccountType: "enterprise", InviteCode: orgCodes[0].Code,
	})
	if err != nil {
		t.Fatal(err)
	}
	if joined.AccountType != "enterprise" || joined.RegisterSource != "org_invite" || joined.Credits != 9 {
		t.Fatalf("org invite account: %#v", joined)
	}
	var joinedMember OrgMember
	if err = db.Where("org_id = ? AND user_id = ?", org.ID, joined.ID).Take(&joinedMember).Error; err != nil || joinedMember.OrgRole != "org_member" {
		t.Fatalf("org member row: %#v %v", joinedMember, err)
	}
	limit := 2
	if _, err = store.UpdateOrganization(ctx, adminID, org.ID, OrgPatch{SeatLimit: &limit}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{
		Username: "member.two", Secret: testPassword, AccountType: "enterprise", InviteCode: orgCodes[0].Code,
	}); !errors.Is(err, ErrOrgSeatLimit) {
		t.Fatalf("seat limit breach = %v", err)
	}
	var usedOrgCode InviteCode
	db.Where("code = ?", orgCodes[0].Code).Take(&usedOrgCode)
	if usedOrgCode.UsedCount != 1 {
		t.Fatalf("seat failure consumed invite: %d", usedOrgCode.UsedCount)
	}
}

func TestInviteCodeConcurrentConsumption(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()
	codes, err := store.CreateInviteCodes(ctx, adminID, CreateInviteCodesInput{Kind: "personal", MaxUses: 1})
	if err != nil || len(codes) != 1 {
		t.Fatalf("create invite: %v", err)
	}
	const workers = 4
	errs := make([]error, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = store.RegisterUser(ctx, RegisterInput{
				Username: fmt.Sprintf("concurrent-%02d", i), Secret: testPassword,
				AccountType: "personal", InviteCode: codes[0].Code,
			})
		}(i)
	}
	close(start)
	wg.Wait()
	successes, invalid := 0, 0
	for _, workerErr := range errs {
		switch {
		case workerErr == nil:
			successes++
		case errors.Is(workerErr, ErrInviteCodeInvalid):
			invalid++
		default:
			t.Fatalf("unexpected concurrent error: %v", workerErr)
		}
	}
	if successes != 1 || invalid != workers-1 {
		t.Fatalf("concurrent invite outcomes: successes=%d invalid=%d", successes, invalid)
	}
	var invite InviteCode
	if err := db.Where("code = ?", codes[0].Code).Take(&invite).Error; err != nil || invite.UsedCount != 1 {
		t.Fatalf("used count = %d %v", invite.UsedCount, err)
	}
	var registered int64
	db.Model(&Account{}).Where("register_source = ?", "invite_code").Count(&registered)
	if registered != 1 {
		t.Fatalf("registered accounts = %d", registered)
	}
}

func TestInviteCodeAdminCRUD(t *testing.T) {
	store, db, adminID := bootstrapAdminFixture(t)
	ctx := context.Background()

	if _, err := store.CreateInviteCodes(ctx, "not-admin", CreateInviteCodesInput{Kind: "any"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin create = %v", err)
	}
	if _, _, err := store.ListInviteCodes(ctx, "not-admin", 1, 20); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin list = %v", err)
	}
	if err := store.SetInviteCodeDisabled(ctx, "not-admin", "AITV-AAAA-AAAA", true); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin disable = %v", err)
	}

	org := Organization{ID: "org-invite-1", Name: "Org Invite", NormalizedName: "org invite", Status: "active", SeatLimit: 5, DiscountBps: 10000, ConcurrencyLimit: 5, OwnerUserID: adminID}
	if err := db.Create(&org).Error; err != nil {
		t.Fatal(err)
	}
	expires := time.Now().UTC().Add(time.Hour)
	created, err := store.CreateInviteCodes(ctx, adminID, CreateInviteCodesInput{
		Kind: "any", Count: 3, MaxUses: 2, BonusCredits: 5, ExpiresAt: &expires, Note: "团队邀请",
	})
	if err != nil || len(created) != 3 {
		t.Fatalf("batch create: %d %v", len(created), err)
	}
	seen := map[string]bool{}
	for _, code := range created {
		if !strings.HasPrefix(code.Code, "AITV-") || len(code.Code) != 14 || seen[code.Code] {
			t.Fatalf("bad generated code: %q", code.Code)
		}
		seen[code.Code] = true
		if code.Kind != "any" || code.MaxUses != 2 || code.BonusCredits != 5 || code.Note != "团队邀请" || code.CreatedBy != adminID {
			t.Fatalf("unexpected invite row: %#v", code)
		}
	}
	orgCode, err := store.CreateInviteCodes(ctx, adminID, CreateInviteCodesInput{Kind: "org_member", OrgID: org.ID, Count: 1})
	if err != nil || orgCode[0].OrgID != org.ID {
		t.Fatalf("org invite create: %#v %v", orgCode, err)
	}

	past := time.Now().UTC().Add(-time.Minute)
	invalidInputs := []CreateInviteCodesInput{
		{Kind: "unknown"},
		{Kind: "org_member"},
		{Kind: "org_member", OrgID: "missing-org"},
		{Kind: "personal", OrgID: org.ID},
		{Kind: "any", Count: 51},
		{Kind: "any", Count: -1},
		{Kind: "any", MaxUses: -1},
		{Kind: "any", BonusCredits: -1},
		{Kind: "any", Note: strings.Repeat("长", 201)},
		{Kind: "any", ExpiresAt: &past},
	}
	for _, in := range invalidInputs {
		if _, err := store.CreateInviteCodes(ctx, adminID, in); !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrNotFound) {
			t.Fatalf("invalid input accepted %#v: %v", in, err)
		}
	}

	page, total, err := store.ListInviteCodes(ctx, adminID, 1, 2)
	if err != nil || total != 4 || len(page) != 2 {
		t.Fatalf("list invite codes: total=%d rows=%d %v", total, len(page), err)
	}
	secondPage, _, err := store.ListInviteCodes(ctx, adminID, 2, 2)
	if err != nil || len(secondPage) != 2 {
		t.Fatalf("second page: %d %v", len(secondPage), err)
	}
	if _, _, err = store.ListInviteCodes(ctx, adminID, 0, 20); !errors.Is(err, ErrInvalid) {
		t.Fatalf("zero page accepted = %v", err)
	}

	code := created[0].Code
	if err = store.SetInviteCodeDisabled(ctx, adminID, strings.ToLower(code), true); err != nil {
		t.Fatal(err)
	}
	if _, err = store.RegisterUser(ctx, RegisterInput{Username: "disabled.code", Secret: testPassword, AccountType: "personal", InviteCode: code}); !errors.Is(err, ErrInviteCodeInvalid) {
		t.Fatalf("disabled code accepted = %v", err)
	}
	if err = store.SetInviteCodeDisabled(ctx, adminID, code, false); err != nil {
		t.Fatal(err)
	}
	account, err := store.RegisterUser(ctx, RegisterInput{Username: "enabled.code", Secret: testPassword, AccountType: "personal", InviteCode: code})
	if err != nil || account.Credits != 5 {
		t.Fatalf("re-enabled code register: %#v %v", account, err)
	}
	if err = store.SetInviteCodeDisabled(ctx, adminID, "AITV-ZZZZ-ZZZZ", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing code disable = %v", err)
	}
	var auditCount int64
	db.Model(&Audit{}).Where("action = ? AND target_id = ?", "invite_code_create", "invite_codes").Count(&auditCount)
	if auditCount != 1 {
		t.Fatalf("invite create audits = %d", auditCount)
	}
}
