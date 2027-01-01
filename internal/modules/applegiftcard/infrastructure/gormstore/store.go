package gormstore

import (
	"context"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
)

type Store struct{ db *gorm.DB }

func New(db *gorm.DB) *Store { return &Store{db: db} }

func (s *Store) Insert(ctx context.Context, r *domain.Record) (bool, error) {
	result := s.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "event_key"}}, DoNothing: true}).Create(r)
	return result.RowsAffected == 1, result.Error
}

func (s *Store) List(ctx context.Context, f domain.Filter) ([]domain.Record, int64, error) {
	db := s.db.WithContext(ctx).Model(&domain.Record{})
	if f.ID > 0 {
		db = db.Where("id = ?", f.ID)
	}
	if f.Kind != "" {
		db = db.Where("kind = ?", f.Kind)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		term := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q)) + "%"
		db = db.Where("(LOWER(order_number) LIKE ? ESCAPE '!' OR LOWER(message_id) LIKE ? ESCAPE '!' OR LOWER(sender) LIKE ? ESCAPE '!' OR LOWER(recipient) LIKE ? ESCAPE '!' OR LOWER(mail_to) LIKE ? ESCAPE '!' OR LOWER(pin_masked) LIKE ? ESCAPE '!')", term, term, term, term, term, term)
	}
	var total int64
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]domain.Record, 0)
	err := db.Omit("PreviewEncrypted", "PINEncrypted", "EventKey").Order("id DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error
	return rows, total, err
}

func (s *Store) FindDetail(ctx context.Context, id uint) (*domain.Record, error) {
	var r domain.Record
	result := s.db.WithContext(ctx).Select("id", "kind", "pin_encrypted", "preview_encrypted").Where("id = ?", id).Limit(1).Find(&r)
	if result.Error != nil || result.RowsAffected == 0 {
		return nil, result.Error
	}
	return &r, nil
}
