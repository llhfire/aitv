package commerce

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GoodsCacheTTL is the lifetime of a cached Douyin goods lookup.
const GoodsCacheTTL = 24 * time.Hour

var (
	ErrInvalid  = errors.New("invalid_input")
	ErrNotFound = errors.New("not_found")
)

// Store persists commerce projects and cached goods records. Every project
// operation is scoped by the authenticated owner ID.
type Store struct {
	db  *gorm.DB
	now func() time.Time
}

func NewStore(db *gorm.DB) *Store {
	return &Store{db: db, now: func() time.Time { return time.Now().UTC() }}
}

func (s *Store) Migrate() error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	return s.db.AutoMigrate(&CommerceProject{}, &GoodsCache{})
}

func randomID(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func validOwner(ownerID string) bool {
	return ownerID != "" && len(ownerID) <= 64 && strings.TrimSpace(ownerID) == ownerID
}

func (s *Store) CreateProject(ctx context.Context, ownerID string, project CommerceProject) (CommerceProject, error) {
	if s == nil || s.db == nil || !validOwner(ownerID) {
		return CommerceProject{}, ErrInvalid
	}
	project.Name = strings.TrimSpace(project.Name)
	if project.Name == "" || utf8.RuneCountInString(project.Name) > 200 {
		return CommerceProject{}, ErrInvalid
	}
	if project.ID == "" {
		id, err := randomID(16)
		if err != nil {
			return CommerceProject{}, err
		}
		project.ID = id
	} else if len(project.ID) > 64 || strings.TrimSpace(project.ID) != project.ID {
		return CommerceProject{}, ErrInvalid
	}
	if project.Status == "" {
		project.Status = "draft"
	}
	if len(project.Status) > 32 {
		return CommerceProject{}, ErrInvalid
	}
	now := s.now()
	project.OwnerID = ownerID
	project.Version = 1
	project.CreatedAt = now
	project.UpdatedAt = now
	if project.Storyboard == nil {
		project.Storyboard = []StoryboardShot{}
	}
	if project.RawVideoIDs == nil {
		project.RawVideoIDs = []string{}
	}
	if project.Outputs == nil {
		project.Outputs = []OutputVideoRecord{}
	}
	if project.EDL.AspectRatio == "" {
		project.EDL.AspectRatio = "9:16"
	}
	if project.EDL.TargetFPS == 0 {
		project.EDL.TargetFPS = 30
	}
	if err := s.db.WithContext(ctx).Create(&project).Error; err != nil {
		return CommerceProject{}, err
	}
	return project, nil
}

func (s *Store) ListProjects(ctx context.Context, ownerID string) ([]CommerceProject, error) {
	if s == nil || s.db == nil || !validOwner(ownerID) {
		return nil, ErrInvalid
	}
	rows := []CommerceProject{}
	if err := s.db.WithContext(ctx).
		Where("owner_id = ?", ownerID).
		Order("updated_at DESC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *Store) GetProject(ctx context.Context, ownerID, id string) (CommerceProject, error) {
	if s == nil || s.db == nil || !validOwner(ownerID) || id == "" {
		return CommerceProject{}, ErrInvalid
	}
	var project CommerceProject
	err := s.db.WithContext(ctx).Where("id = ? AND owner_id = ?", id, ownerID).Take(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return CommerceProject{}, ErrNotFound
	}
	if err != nil {
		return CommerceProject{}, err
	}
	return project, nil
}

// GetProjectByShareToken returns the project that owns a public share token.
// A missing token or unknown project returns ErrInvalid / ErrNotFound.
func (s *Store) GetProjectByShareToken(ctx context.Context, token string) (CommerceProject, error) {
	token = strings.TrimSpace(token)
	if s == nil || s.db == nil || token == "" || len(token) > 64 || strings.TrimSpace(token) != token {
		return CommerceProject{}, ErrInvalid
	}
	var project CommerceProject
	err := s.db.WithContext(ctx).Where("share_token = ?", token).Take(&project).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return CommerceProject{}, ErrNotFound
	}
	if err != nil {
		return CommerceProject{}, err
	}
	return project, nil
}

func (s *Store) UpdateProject(ctx context.Context, ownerID string, project CommerceProject) (CommerceProject, error) {
	if s == nil || s.db == nil || !validOwner(ownerID) || project.ID == "" {
		return CommerceProject{}, ErrInvalid
	}
	project.Name = strings.TrimSpace(project.Name)
	if project.Name == "" || utf8.RuneCountInString(project.Name) > 200 {
		return CommerceProject{}, ErrInvalid
	}
	if len(project.Status) > 32 {
		return CommerceProject{}, ErrInvalid
	}
	var saved CommerceProject
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing CommerceProject
		err := tx.Where("id = ? AND owner_id = ?", project.ID, ownerID).Take(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		next := project
		next.OwnerID = ownerID
		next.CreatedAt = existing.CreatedAt
		next.UpdatedAt = s.now()
		next.Version = existing.Version + 1
		if next.Status == "" {
			next.Status = existing.Status
		}
		if next.Storyboard == nil {
			next.Storyboard = []StoryboardShot{}
		}
		if next.RawVideoIDs == nil {
			next.RawVideoIDs = []string{}
		}
		if next.Outputs == nil {
			next.Outputs = []OutputVideoRecord{}
		}
		if next.EDL.Items == nil {
			next.EDL.Items = []EDLItem{}
		}
		if next.EDL.Subtitles == nil {
			next.EDL.Subtitles = []EDLSubtitle{}
		}
		if next.EDL.RemovedSegments == nil {
			next.EDL.RemovedSegments = []EDLRemovedSegment{}
		}
		if err := tx.Model(&CommerceProject{}).
			Where("id = ? AND owner_id = ? AND version = ?", existing.ID, ownerID, existing.Version).
			Select("*").
			Updates(&next).Error; err != nil {
			return err
		}
		saved = next
		return nil
	})
	if err != nil {
		return CommerceProject{}, err
	}
	return saved, nil
}

func (s *Store) DeleteProject(ctx context.Context, ownerID, id string) error {
	if s == nil || s.db == nil || !validOwner(ownerID) || id == "" {
		return ErrInvalid
	}
	result := s.db.WithContext(ctx).Where("id = ? AND owner_id = ?", id, ownerID).Delete(&CommerceProject{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// GetCachedGoods returns the cached goods record when present and unexpired.
// A missing or expired entry returns (nil, nil).
func (s *Store) GetCachedGoods(ctx context.Context, key string) (*GoodsInfo, error) {
	key = strings.TrimSpace(key)
	if s == nil || s.db == nil || key == "" || len(key) > 128 {
		return nil, ErrInvalid
	}
	var row GoodsCache
	err := s.db.WithContext(ctx).Where("key = ?", key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !row.ExpiresAt.After(s.now()) {
		return nil, nil
	}
	goods := row.Goods
	return &goods, nil
}

func (s *Store) PutCachedGoods(ctx context.Context, key string, goods GoodsInfo) error {
	key = strings.TrimSpace(key)
	if s == nil || s.db == nil || key == "" || len(key) > 128 {
		return ErrInvalid
	}
	now := s.now()
	row := GoodsCache{
		Key:       key,
		Goods:     goods,
		ExpiresAt: now.Add(GoodsCacheTTL),
		UpdatedAt: now,
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"goods", "expires_at", "updated_at"}),
	}).Create(&row).Error
}
