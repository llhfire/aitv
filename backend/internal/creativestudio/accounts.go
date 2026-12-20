// Package creativestudio implements account primitives independently of the
// desktop workspace. It must only be enabled with an authenticated tenant
// boundary; it does not make the local desktop profile multi-tenant.
package creativestudio

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const iterations = 600000
const minSecretRunes = 6
const maxCredits int64 = 1000000000

var (
	ErrCredentials        = errors.New("invalid_credentials")
	ErrForbidden          = errors.New("forbidden")
	ErrInvalid            = errors.New("invalid_input")
	ErrConflict           = errors.New("operation_conflict")
	ErrNotFound           = errors.New("not_found")
	ErrUsernameTaken      = errors.New("username_taken")
	ErrOrgNameTaken       = errors.New("org_name_taken")
	ErrRegistrationClosed = errors.New("registration_closed")
	ErrInviteCodeInvalid  = errors.New("invite_code_invalid")
)

type Account struct {
	ID                 string     `gorm:"primaryKey;size:64" json:"id"`
	Username           string     `gorm:"uniqueIndex;not null;size:64" json:"username"`
	PasswordHash       string     `gorm:"not null" json:"-"`
	Role               string     `gorm:"not null;size:16" json:"role"`
	Disabled           bool       `gorm:"not null" json:"disabled"`
	Version            int64      `gorm:"not null" json:"version"`
	Credits            int64      `gorm:"not null" json:"credits"`
	AccountType        string     `gorm:"not null;default:'personal';size:24" json:"accountType"`
	DisplayName        string     `gorm:"not null;default:'';size:80" json:"displayName"`
	RegisterSource     string     `gorm:"not null;default:'admin_created';size:32" json:"registerSource"`
	DisabledReason     string     `gorm:"not null;default:'';size:200" json:"disabledReason"`
	DisabledAt         *time.Time `json:"disabledAt,omitempty"`
	MustChangePassword bool       `gorm:"not null;default:false" json:"mustChangePassword"`
	LastLoginAt        *time.Time `json:"lastLoginAt,omitempty"`
	LastLoginIP        string     `gorm:"not null;default:'';size:64" json:"lastLoginIp"`
	CreatedAt          time.Time  `json:"createdAt"`
	UpdatedAt          time.Time  `json:"updatedAt"`
}

func (Account) TableName() string { return "creative_accounts" }

type Session struct {
	TokenHash string    `gorm:"primaryKey;size:64"`
	AccountID string    `gorm:"not null;index;size:64"`
	Version   int64     `gorm:"not null"`
	ExpiresAt time.Time `gorm:"index;not null"`
	CreatedAt time.Time
}

func (Session) TableName() string { return "creative_sessions" }

type Audit struct {
	ID        string `gorm:"primaryKey;size:64"`
	ActorID   string `gorm:"not null;index;size:64"`
	TargetID  string `gorm:"not null;index;size:64"`
	Action    string `gorm:"not null;size:40"`
	Detail    string `gorm:"not null"`
	CreatedAt time.Time
}

func (Audit) TableName() string { return "creative_audits" }

type Ledger struct {
	ID        string `gorm:"primaryKey;size:100"`
	AccountID string `gorm:"not null;index;size:64"`
	ActorID   string `gorm:"not null;size:64"`
	Delta     int64  `gorm:"not null"`
	Reason    string `gorm:"not null;size:200"`
	CreatedAt time.Time
}

func (Ledger) TableName() string { return "creative_ledger" }

type bootstrapGuard struct {
	ID string `gorm:"primaryKey;size:32"`
}

func (bootstrapGuard) TableName() string { return "creative_bootstrap_guard" }

type Store struct {
	db  *gorm.DB
	now func() time.Time
}

func NewStore(db *gorm.DB) *Store {
	return &Store{db: db, now: func() time.Time { return time.Now().UTC() }}
}

// DB exposes the underlying metadata database handle so sibling domain stores
// (such as the commerce workbench) can share the same workspace database.
func (s *Store) DB() *gorm.DB {
	if s == nil {
		return nil
	}
	return s.db
}
func (s *Store) Migrate() error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	return s.db.AutoMigrate(&Account{}, &Session{}, &Audit{}, &Ledger{}, &GenerationReservation{}, &StageModel{}, &StagePrice{}, &ExternalConfig{}, &bootstrapGuard{}, &legacyImport{}, &LegacyLedger{}, &LegacyAudit{}, &Organization{}, &OrgMember{}, &InviteCode{}, &SystemSetting{}, &ModelChannel{}, &CatalogModel{}, &ScenarioPrice{}, &EnterpriseApplication{}, &PromotionAssignment{})
}
func NormalizeUsername(s string) string {
	return strings.ToLower(strings.TrimSpace(norm.NFKC.String(s)))
}
func validUsername(s string) bool {
	if utf8.RuneCountInString(s) < 3 || utf8.RuneCountInString(s) > 64 {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func validNewSecret(s string) bool {
	return utf8.RuneCountInString(s) >= minSecretRunes && len([]byte(s)) <= 512
}
func randomID(n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func hashSecret(secret string) (string, error) {
	if !validNewSecret(secret) {
		return "", ErrInvalid
	}
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return "", err
	}
	h := pbkdf2.Key([]byte(secret), salt, iterations, 32, sha256.New)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations, hex.EncodeToString(salt), hex.EncodeToString(h)), nil
}
func verifySecret(secret, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" || len([]byte(secret)) > 512 {
		return false
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds < iterations || rounds > 1000000 {
		return false
	}
	salt, e1 := hex.DecodeString(parts[2])
	want, e2 := hex.DecodeString(parts[3])
	if e1 != nil || e2 != nil || len(salt) != 16 || len(want) != 32 {
		return false
	}
	got := pbkdf2.Key([]byte(secret), salt, rounds, 32, sha256.New)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// BootstrapAdmin only creates an initial account in an empty account table.
func (s *Store) BootstrapAdmin(ctx context.Context, username, secret string) error {
	username = NormalizeUsername(username)
	if !validUsername(username) {
		return ErrInvalid
	}
	hash, err := hashSecret(secret)
	if err != nil {
		return err
	}
	id, err := randomID(16)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		guard := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&bootstrapGuard{ID: "initial"})
		if guard.Error != nil {
			return guard.Error
		}
		if guard.RowsAffected != 1 {
			return ErrConflict
		}
		var n int64
		if err := tx.Model(&Account{}).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return ErrConflict
		}
		return tx.Create(&Account{ID: id, Username: username, PasswordHash: hash, Role: "admin", AccountType: "personal", RegisterSource: "admin_created"}).Error
	})
}
func (s *Store) CreateAccount(ctx context.Context, actorID, username, secret string) error {
	username = NormalizeUsername(username)
	if !validUsername(username) {
		return ErrInvalid
	}
	// Reject unauthorized callers before performing an expensive password hash;
	// the transaction repeats the check to handle concurrent role changes.
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	hash, err := hashSecret(secret)
	if err != nil {
		return err
	}
	id, err := randomID(16)
	if err != nil {
		return err
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		if err := tx.Create(&Account{ID: id, Username: username, PasswordHash: hash, Role: "user", AccountType: "personal", RegisterSource: "admin_created"}).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: id, Action: "create_account"}).Error
	})
}
func requireAdmin(tx *gorm.DB, id string) error {
	var count int64
	if err := tx.Model(&Account{}).Where("id = ? AND role = ? AND disabled = ?", id, "admin", false).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return ErrForbidden
	}
	return nil
}

func (s *Store) ListAccounts(ctx context.Context, actorID string) ([]Account, error) {
	rows, _, err := s.ListAccountsPage(ctx, actorID, 1, 200)
	return rows, err
}

// ListAccountsPage keeps large account directories bounded without hiding
// accounts beyond the first page from an authorized operator.
func (s *Store) ListAccountsPage(ctx context.Context, actorID string, page, pageSize int) ([]Account, int64, error) {
	if page < 1 || page > 100000 || pageSize < 1 || pageSize > 200 {
		return nil, 0, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, 0, err
	}
	var total int64
	if err := s.db.WithContext(ctx).Model(&Account{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Account
	if err := s.db.WithContext(ctx).Select("id", "username", "role", "disabled", "version", "credits", "account_type", "display_name", "register_source", "disabled_reason", "disabled_at", "must_change_password", "last_login_at", "last_login_ip", "created_at", "updated_at").Order("created_at ASC, id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}
func (s *Store) Login(ctx context.Context, username, secret string, ttl time.Duration) (string, *Account, error) {
	return s.login(ctx, username, secret, ttl, "")
}

func (s *Store) login(ctx context.Context, username, secret string, ttl time.Duration, clientIP string) (string, *Account, error) {
	username = NormalizeUsername(username)
	if !validUsername(username) || len([]byte(secret)) > 512 || ttl <= 0 || ttl > 30*24*time.Hour {
		return "", nil, ErrCredentials
	}
	var account Account
	err := s.db.WithContext(ctx).Where("username = ?", username).Take(&account).Error
	// Perform the same costly derivation for unknown accounts.
	encoded := account.PasswordHash
	if err != nil {
		encoded = "pbkdf2-sha256$600000$00000000000000000000000000000000$0000000000000000000000000000000000000000000000000000000000000000"
	}
	if !verifySecret(secret, encoded) || err != nil || account.Disabled {
		return "", nil, ErrCredentials
	}
	token, err := randomID(32)
	if err != nil {
		return "", nil, err
	}
	digest := sha256.Sum256([]byte(token))
	now := s.now()
	row := Session{TokenHash: hex.EncodeToString(digest[:]), AccountID: account.ID, Version: account.Version, ExpiresAt: now.Add(ttl), CreatedAt: now}
	if err = s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return "", nil, err
	}
	if len(clientIP) > 64 {
		clientIP = ""
	}
	if updateErr := s.db.WithContext(ctx).Model(&Account{}).Where("id = ?", account.ID).UpdateColumns(map[string]any{"last_login_at": now, "last_login_ip": clientIP}).Error; updateErr != nil {
		return "", nil, updateErr
	}
	account.LastLoginAt = &now
	account.LastLoginIP = clientIP
	account.PasswordHash = ""
	return token, &account, nil
}

// IssueSession creates a fresh session for an already authenticated account
// (for example immediately after self-registration) without re-verifying the
// password. Disabled accounts never receive a session.
func (s *Store) IssueSession(ctx context.Context, accountID string, ttl time.Duration) (string, error) {
	if s == nil || s.db == nil || ttl <= 0 || ttl > 30*24*time.Hour {
		return "", ErrInvalid
	}
	var account Account
	if err := s.db.WithContext(ctx).Where("id = ?", accountID).Take(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", ErrNotFound
		}
		return "", err
	}
	if account.Disabled {
		return "", ErrForbidden
	}
	token, err := randomID(32)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(token))
	now := s.now()
	row := Session{TokenHash: hex.EncodeToString(digest[:]), AccountID: account.ID, Version: account.Version, ExpiresAt: now.Add(ttl), CreatedAt: now}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return "", err
	}
	return token, nil
}

func (s *Store) Authenticate(ctx context.Context, token string) (*Account, error) {
	if len(token) != 64 {
		return nil, ErrCredentials
	}
	if _, err := hex.DecodeString(token); err != nil {
		return nil, ErrCredentials
	}
	digest := sha256.Sum256([]byte(token))
	var session Session
	if err := s.db.WithContext(ctx).Where("token_hash = ? AND expires_at > ?", hex.EncodeToString(digest[:]), s.now()).Take(&session).Error; err != nil {
		return nil, ErrCredentials
	}
	var account Account
	if err := s.db.WithContext(ctx).Where("id = ? AND disabled = ? AND version = ?", session.AccountID, false, session.Version).Take(&account).Error; err != nil {
		return nil, ErrCredentials
	}
	account.PasswordHash = ""
	return &account, nil
}
func (s *Store) Logout(ctx context.Context, token string) error {
	digest := sha256.Sum256([]byte(token))
	return s.db.WithContext(ctx).Where("token_hash = ?", hex.EncodeToString(digest[:])).Delete(&Session{}).Error
}
func (s *Store) Grant(ctx context.Context, actorID, accountID, operationID, reason string, amount int64) error {
	reason = strings.TrimSpace(reason)
	if amount <= 0 || amount > maxCredits || len(reason) == 0 || len(reason) > 200 || len(operationID) < 8 || len(operationID) > 100 {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var old Ledger
		err := tx.Where("id = ?", operationID).Take(&old).Error
		if err == nil {
			if old.AccountID == accountID && old.ActorID == actorID && old.Delta == amount && old.Reason == reason {
				return nil
			}
			return ErrConflict
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		result := tx.Model(&Account{}).Where("id = ? AND credits <= ?", accountID, maxCredits-amount).UpdateColumn("credits", gorm.Expr("credits + ?", amount))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrInvalid
		}
		if err := tx.Create(&Ledger{ID: operationID, AccountID: accountID, ActorID: actorID, Delta: amount, Reason: reason}).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: accountID, Action: "grant_credits", Detail: operationID}).Error
	})
}
