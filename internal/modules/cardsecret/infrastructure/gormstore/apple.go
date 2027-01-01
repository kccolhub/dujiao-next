package gormstore

import (
	"github.com/dujiao-next/internal/modules/cardsecret/domain"
	"gorm.io/gorm"
)

// Preserve historical rows including sold/deleted PINs. If a PIN already had
// duplicates, index a single representative without changing any stock status.
func BackfillApplePINs(db *gorm.DB) error {
	var rows []domain.Secret
	return db.Select("id", "secret").Where("apple_pin_hash IS NULL AND UPPER(TRIM(secret)) LIKE ?", "X%").FindInBatches(&rows, 500, func(tx *gorm.DB, _ int) error {
		for _, row := range rows {
			hash := domain.AppleFingerprint(row.Secret)
			if hash == nil {
				continue
			}
			if err := tx.Model(&domain.Secret{}).Where("id = ? AND apple_pin_hash IS NULL AND NOT EXISTS (SELECT 1 FROM card_secrets WHERE apple_pin_hash = ?)", row.ID, *hash).UpdateColumn("apple_pin_hash", *hash).Error; err != nil {
				return err
			}
		}
		return nil
	}).Error
}
