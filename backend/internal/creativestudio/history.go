package creativestudio

import (
	"context"
	"infinite-canvas/backend/internal/creativehistory"
)

func (s *Store) ListCreativeHistory(ctx context.Context, owner string, page, size int) ([]creativehistory.Task, bool, error) {
	return creativehistory.List(ctx, s.db, owner, page, size)
}

func (s *Store) CreativeHistoryDetails(ctx context.Context, keyDir, owner, id string) (*creativehistory.DetailData, error) {
	return creativehistory.ReadDetails(ctx, s.db, keyDir, owner, id)
}
