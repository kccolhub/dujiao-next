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
		db = db.Where("(LOWER(order_number) LIKE ? ESCAPE '!' OR LOWER(message_id) LIKE ? ESCAPE '!' OR LOWER(sender) LIKE ? ESCAPE '!' OR LOWER(sender_name) LIKE ? ESCAPE '!' OR LOWER(quoted_recipient) LIKE ? ESCAPE '!' OR LOWER(recipient) LIKE ? ESCAPE '!' OR LOWER(mail_to) LIKE ? ESCAPE '!' OR LOWER(pin_masked) LIKE ? ESCAPE '!')", term, term, term, term, term, term, term, term)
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

func (s *Store) BackfillDisplayFields(ctx context.Context, derive func(*domain.Record) error) error {
	db := s.db.WithContext(ctx)
	var batch []domain.Record
	var firstErr error
	result := db.Select("id", "kind", "sender", "verified", "preview_encrypted").
		Where("kind = ? AND sender_name IS NULL AND preview_encrypted <> ''", "received").
		FindInBatches(&batch, 25, func(_ *gorm.DB, _ int) error {
			for i := range batch {
				r := &batch[i]
				if err := derive(r); err != nil {
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				if err := db.Model(&domain.Record{}).Where("id = ? AND sender_name IS NULL", r.ID).
					UpdateColumns(map[string]any{"sender_name": r.SenderName, "quoted_recipient": r.QuotedRecipient}).Error; err != nil {
					return err
				}
			}
			return nil
		})
	if result.Error != nil {
		return result.Error
	}
	return firstErr
}
