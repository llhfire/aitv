package oneclick

import "gorm.io/gorm"

// MigrateAll creates or updates every oneclick table through portable GORM
// schema definitions shared by SQLite and PostgreSQL.
func MigrateAll(db *gorm.DB) error {
	if db == nil {
		return ErrInvalid
	}
	return db.AutoMigrate(&Job{}, &Event{}, &HistoryRecord{}, &HiddenJob{}, &BudgetQuote{}, &BudgetLine{}, &Step{}, &openAIResult{})
}
