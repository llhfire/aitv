package creativestudio

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

// PromotionAssignment binds one promoted product to one promoter account.
// Promoters can only read their own assignments through self-service APIs;
// administrators manage assignments through /api/admin/promotions/*.
type PromotionAssignment struct {
	ID             string    `gorm:"primaryKey;size:64" json:"id"`
	PromoterUserID string    `gorm:"not null;size:64;index;uniqueIndex:idx_promotion_promoter_product,priority:1" json:"promoterUserId"`
	ProductID      string    `gorm:"not null;size:128;index;uniqueIndex:idx_promotion_promoter_product,priority:2" json:"productId"`
	ProductTitle   string    `gorm:"not null;size:200" json:"productTitle"`
	ShortTitle     string    `gorm:"not null;default:'';size:120" json:"shortTitle"`
	Category       string    `gorm:"not null;default:'';size:80" json:"category"`
	ShopName       string    `gorm:"not null;default:'';size:120" json:"shopName"`
	CoverURL       string    `gorm:"not null;default:'';type:text" json:"coverUrl"`
	SalePrice      float64   `gorm:"not null;default:0" json:"salePrice"`
	Note           string    `gorm:"not null;default:'';size:500" json:"note"`
	AssignedBy     string    `gorm:"not null;size:64" json:"assignedBy"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (PromotionAssignment) TableName() string { return "creative_promotion_assignments" }

type CreatePromotionAssignmentInput struct {
	PromoterUserID string  `json:"promoterUserId"`
	ProductID      string  `json:"productId"`
	ProductTitle   string  `json:"productTitle"`
	ShortTitle     string  `json:"shortTitle"`
	Category       string  `json:"category"`
	ShopName       string  `json:"shopName"`
	CoverURL       string  `json:"coverUrl"`
	SalePrice      float64 `json:"salePrice"`
	Note           string  `json:"note"`
}

// PromoterAssignmentView augments an assignment with the promoter's own
// related commerce project and generated video counts for that product.
type PromoterAssignmentView struct {
	PromotionAssignment
	RelatedProjectCount int64 `json:"relatedProjectCount"`
	RelatedVideoCount   int64 `json:"relatedVideoCount"`
}

type PromoterStats struct {
	AssignedProductCount int64  `json:"assignedProductCount"`
	RelatedProjectCount  int64  `json:"relatedProjectCount"`
	RelatedVideoCount    int64  `json:"relatedVideoCount"`
	LeadCount            int64  `json:"leadCount"`
	OrderCount           int64  `json:"orderCount"`
	GmvFen               int64  `json:"gmvFen"`
	AttributionStatus    string `json:"attributionStatus"`
}

var productIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)

func validPromoterRole(role string) bool {
	return role == "user" || role == "admin" || role == "promoter"
}

func normalizeAssignmentText(value string, limit int, allowEmpty bool) (string, error) {
	trimmed := strings.TrimSpace(value)
	if !allowEmpty && trimmed == "" {
		return "", ErrInvalid
	}
	if utf8.RuneCountInString(trimmed) > limit || hasDisallowedTextControl(trimmed) {
		return "", ErrInvalid
	}
	return trimmed, nil
}

func normalizeAssignmentCoverURL(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", nil
	}
	if len(value) > 2000 || hasControlRune(value) {
		return "", ErrInvalid
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", ErrInvalid
	}
	return value, nil
}

func requirePromoter(tx *gorm.DB, id string) error {
	var count int64
	if err := tx.Model(&Account{}).Where("id = ? AND role = ? AND disabled = ?", id, "promoter", false).Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return ErrForbidden
	}
	return nil
}

// SetAccountRole changes a non-admin-self account role. Roles are enforced on
// every API request from the account row, so changes take effect immediately.
func (s *Store) SetAccountRole(ctx context.Context, actorID, targetID, role string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	targetID = strings.TrimSpace(targetID)
	role = strings.TrimSpace(role)
	if targetID == "" || len(targetID) > 64 || !validPromoterRole(role) || targetID == actorID {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		result := tx.Model(&Account{}).Where("id = ?", targetID).UpdateColumns(map[string]any{"role": role, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrNotFound
		}
		return tx.Create(&Audit{ID: auditID, ActorID: actorID, TargetID: targetID, Action: "account_role_update", Detail: role, CreatedAt: now}).Error
	})
}

// CreatePromotionAssignment binds a promoted product to an active promoter.
func (s *Store) CreatePromotionAssignment(ctx context.Context, actorID string, in CreatePromotionAssignmentInput) (*PromotionAssignment, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, err
	}
	promoterID := strings.TrimSpace(in.PromoterUserID)
	productID := strings.TrimSpace(in.ProductID)
	if promoterID == "" || len(promoterID) > 64 || !productIDPattern.MatchString(productID) {
		return nil, ErrInvalid
	}
	title, err := normalizeAssignmentText(in.ProductTitle, 200, false)
	if err != nil {
		return nil, err
	}
	shortTitle, err := normalizeAssignmentText(in.ShortTitle, 120, true)
	if err != nil {
		return nil, err
	}
	category, err := normalizeAssignmentText(in.Category, 80, true)
	if err != nil {
		return nil, err
	}
	shopName, err := normalizeAssignmentText(in.ShopName, 120, true)
	if err != nil {
		return nil, err
	}
	note, err := normalizeAssignmentText(in.Note, 500, true)
	if err != nil {
		return nil, err
	}
	coverURL, err := normalizeAssignmentCoverURL(in.CoverURL)
	if err != nil {
		return nil, err
	}
	if in.SalePrice < 0 || in.SalePrice > 10000000 {
		return nil, ErrInvalid
	}
	id, err := randomID(16)
	if err != nil {
		return nil, err
	}
	auditID, err := randomID(16)
	if err != nil {
		return nil, err
	}
	now := s.now()
	row := PromotionAssignment{
		ID:             id,
		PromoterUserID: promoterID,
		ProductID:      productID,
		ProductTitle:   title,
		ShortTitle:     shortTitle,
		Category:       category,
		ShopName:       shopName,
		CoverURL:       coverURL,
		SalePrice:      in.SalePrice,
		Note:           note,
		AssignedBy:     actorID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		if err := requirePromoter(tx, promoterID); err != nil {
			return err
		}
		var existing int64
		if err := tx.Model(&PromotionAssignment{}).Where("promoter_user_id = ? AND product_id = ?", promoterID, productID).Count(&existing).Error; err != nil {
			return err
		}
		if existing != 0 {
			return ErrConflict
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return tx.Create(&Audit{
			ID: auditID, ActorID: actorID, TargetID: promoterID,
			Action: "promotion_assign", Detail: productID, CreatedAt: now,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// DeletePromotionAssignment removes an assignment and records an audit entry.
func (s *Store) DeletePromotionAssignment(ctx context.Context, actorID, assignmentID string) error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return err
	}
	assignmentID = strings.TrimSpace(assignmentID)
	if assignmentID == "" || len(assignmentID) > 64 {
		return ErrInvalid
	}
	auditID, err := randomID(16)
	if err != nil {
		return err
	}
	now := s.now()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireAdmin(tx, actorID); err != nil {
			return err
		}
		var row PromotionAssignment
		if err := tx.Where("id = ?", assignmentID).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		result := tx.Where("id = ?", assignmentID).Delete(&PromotionAssignment{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrNotFound
		}
		return tx.Create(&Audit{
			ID: auditID, ActorID: actorID, TargetID: row.PromoterUserID,
			Action: "promotion_unassign", Detail: row.ID + ":" + row.ProductID, CreatedAt: now,
		}).Error
	})
}

// ListPromotionAssignments lists assignments for admin management.
func (s *Store) ListPromotionAssignments(ctx context.Context, actorID, promoterID, query string, page, pageSize int) ([]PromotionAssignment, int64, error) {
	if s == nil || s.db == nil {
		return nil, 0, ErrInvalid
	}
	if err := requireAdmin(s.db.WithContext(ctx), actorID); err != nil {
		return nil, 0, err
	}
	page, pageSize, err := normalizePaging(page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	promoterID = strings.TrimSpace(promoterID)
	if len(promoterID) > 64 {
		return nil, 0, ErrInvalid
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > 120 || hasControlRune(query) {
		return nil, 0, ErrInvalid
	}
	db := s.db.WithContext(ctx).Model(&PromotionAssignment{})
	if promoterID != "" {
		db = db.Where("promoter_user_id = ?", promoterID)
	}
	if query != "" {
		pattern := escapeLikePattern(query)
		db = db.Where("(LOWER(product_title) LIKE ? ESCAPE '\\' OR LOWER(product_id) LIKE ? ESCAPE '\\' OR LOWER(shop_name) LIKE ? ESCAPE '\\' OR LOWER(promoter_user_id) LIKE ? ESCAPE '\\')",
			pattern, pattern, pattern, pattern)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]PromotionAssignment, 0)
	if err := db.Order("created_at DESC, id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

type promotionProjectOutputRow struct {
	ProductID string
	Outputs   string
}

// relatedCounts computes, for one promoter, how many commerce projects and
// rendered output videos match each assigned product. Only the promoter's own
// projects are read, which keeps attribution strictly within the caller's
// tenant boundary.
func (s *Store) relatedCounts(ctx context.Context, promoterID string, productIDs []string) (map[string]int64, map[string]int64, error) {
	projects := map[string]int64{}
	videos := map[string]int64{}
	if len(productIDs) == 0 {
		return projects, videos, nil
	}
	if !s.db.WithContext(ctx).Migrator().HasTable("commerce_projects") {
		return projects, videos, nil
	}
	rows := make([]promotionProjectOutputRow, 0)
	if err := s.db.WithContext(ctx).Table("commerce_projects").
		Select("product_id, outputs").
		Where("owner_id = ? AND product_id IN ?", promoterID, productIDs).
		Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	for _, row := range rows {
		projects[row.ProductID]++
		var outputs []json.RawMessage
		if strings.TrimSpace(row.Outputs) != "" {
			if err := json.Unmarshal([]byte(row.Outputs), &outputs); err != nil {
				continue
			}
		}
		videos[row.ProductID] += int64(len(outputs))
	}
	return projects, videos, nil
}

// ListPromoterAssignments returns only the calling promoter's own assignments
// enriched with their related commerce project/video counts.
func (s *Store) ListPromoterAssignments(ctx context.Context, promoterID string) ([]PromoterAssignmentView, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	if err := requirePromoter(s.db.WithContext(ctx), promoterID); err != nil {
		return nil, err
	}
	rows := make([]PromotionAssignment, 0)
	if err := s.db.WithContext(ctx).Where("promoter_user_id = ?", promoterID).Order("created_at DESC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	productIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		productIDs = append(productIDs, row.ProductID)
	}
	projects, videos, err := s.relatedCounts(ctx, promoterID, productIDs)
	if err != nil {
		return nil, err
	}
	views := make([]PromoterAssignmentView, 0, len(rows))
	for _, row := range rows {
		views = append(views, PromoterAssignmentView{
			PromotionAssignment: row,
			RelatedProjectCount: projects[row.ProductID],
			RelatedVideoCount:   videos[row.ProductID],
		})
	}
	return views, nil
}

// PromoterStats returns the calling promoter's aggregate workbench metrics.
// E-commerce lead/order attribution is reserved for a future signed callback
// integration and is reported honestly as pending_integration.
func (s *Store) PromoterStats(ctx context.Context, promoterID string) (*PromoterStats, error) {
	views, err := s.ListPromoterAssignments(ctx, promoterID)
	if err != nil {
		return nil, err
	}
	stats := &PromoterStats{
		AssignedProductCount: int64(len(views)),
		AttributionStatus:    "pending_integration",
	}
	for _, view := range views {
		stats.RelatedProjectCount += view.RelatedProjectCount
		stats.RelatedVideoCount += view.RelatedVideoCount
	}
	return stats, nil
}
