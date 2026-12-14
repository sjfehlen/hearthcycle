package db

import (
	"context"
	"time"

	"github.com/sjfehlen/hearthcycle/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// recordDayTombstones notes that the given days of an owner were deleted, so the
// change feed can report them. A day deleted twice keeps the later time.
func recordDayTombstones(database *gorm.DB, userID uint, dates []time.Time, deletedAt time.Time) error {
	if userID == 0 || len(dates) == 0 {
		return nil
	}
	stamp := deletedAt.UTC()
	rows := make([]models.DayTombstone, 0, len(dates))
	for _, date := range dates {
		rows = append(rows, models.DayTombstone{UserID: userID, Date: date.UTC(), DeletedAt: stamp})
	}
	return database.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "date"}},
		DoUpdates: clause.AssignmentColumns([]string{"deleted_at"}),
	}).Create(&rows).Error
}

// ListDayTombstonesSince returns the owner's tombstones recorded strictly after
// since, oldest first.
func (repo *DailyLogRepository) ListDayTombstonesSince(ctx context.Context, userID uint, since time.Time) ([]models.DayTombstone, error) {
	var rows []models.DayTombstone
	if err := repo.database.WithContext(ctx).
		Where("user_id = ? AND deleted_at > ?", userID, since.UTC()).
		Order("deleted_at ASC, date ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListUpdatedSince returns the owner's days whose row changed strictly after
// since, oldest change first.
func (repo *DailyLogRepository) ListUpdatedSince(ctx context.Context, userID uint, since time.Time) ([]models.DailyLog, error) {
	var rows []models.DailyLog
	if err := repo.database.WithContext(ctx).
		Where("user_id = ? AND updated_at > ?", userID, since.UTC()).
		Order("updated_at ASC, date ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// StampChangedBy records who last changed the owner's day in dayStart..dayEnd.
// It writes the column alone, so the row's updated_at (the change feed's
// cursor) is left as the write that changed the day set it.
func (repo *DailyLogRepository) StampChangedBy(ctx context.Context, userID uint, dayStart time.Time, dayEnd time.Time, label string) error {
	return repo.database.WithContext(ctx).Model(&models.DailyLog{}).
		Where("user_id = ? AND date >= ? AND date < ?", userID, dayStart, dayEnd).
		UpdateColumn("changed_by", label).Error
}
