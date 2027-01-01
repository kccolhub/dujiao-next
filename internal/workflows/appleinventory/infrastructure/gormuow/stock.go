package gormuow

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	apple "github.com/dujiao-next/internal/modules/applegiftcard/domain"
	card "github.com/dujiao-next/internal/modules/cardsecret/domain"
	cards "github.com/dujiao-next/internal/modules/cardsecret/infrastructure/gormstore"
	product "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Inventory struct{ db *gorm.DB }

func New(db *gorm.DB) *Inventory { return &Inventory{db} }

func labelOf(values map[string]any, fallback string) string {
	for _, locale := range []string{"zh-CN", "zh-TW", "en-US"} {
		if s, ok := values[locale].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return fallback
}
func target(tx *gorm.DB, b *apple.Binding, lock bool) error {
	var p product.Product
	var sku product.ProductSKU
	q := tx.Session(&gorm.Session{})
	if lock {
		q = q.Clauses(clause.Locking{Strength: "SHARE"}).Session(&gorm.Session{})
	}
	err := q.Where("id=? AND deleted_at IS NULL AND is_active=? AND is_mapped=? AND fulfillment_type=?", b.ProductID, true, false, constants.FulfillmentTypeAuto).Take(&p).Error
	if err != nil {
		return err
	}
	err = q.Where("id=? AND product_id=? AND is_active=? AND deleted_at IS NULL", b.SKUID, p.ID, true).Take(&sku).Error
	if err != nil {
		return err
	}
	b.Label = labelOf(p.TitleJSON, p.Slug) + " / " + sku.SKUCode
	if spec := labelOf(sku.SpecValuesJSON, ""); spec != "" && spec != sku.SKUCode {
		b.Label += " · " + spec
	}
	b.Valid = true
	return nil
}

func (s *Inventory) Bindings(ctx context.Context) ([]apple.Binding, error) {
	db := s.db.WithContext(ctx)
	result := []apple.Binding{}
	if err := db.Order("amount").Find(&result).Error; err != nil {
		return nil, err
	}
	for i := range result {
		if err := target(db, &result[i], false); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	return result, nil
}
func (s *Inventory) SaveBinding(ctx context.Context, b apple.Binding) (apple.Binding, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := target(tx, &b, true); err != nil && (b.Enabled || !errors.Is(err, gorm.ErrRecordNotFound)) {
			return err
		}
		if !b.Enabled {
			result := tx.Model(&apple.Binding{}).Where("amount=? AND sku_id=? AND product_id=?", b.Amount, b.SKUID, b.ProductID).Updates(map[string]any{"enabled": false, "updated_by": b.UpdatedBy})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
			return nil
		}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "amount"}}, UpdateAll: true}).Create(&b).Error
	})
	return b, err
}

// Match the previously displayed SKU too, so a stale dialog cannot remove
// another operator's replacement binding. Stock and history are independent.
func (s *Inventory) Unbind(ctx context.Context, amount string, sku uint) error {
	result := s.db.WithContext(ctx).Where("amount=? AND sku_id=?", amount, sku).Delete(&apple.Binding{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// Automatic and manual stocking both read the policy from the same database.
// Only an explicit opt-in can bypass review. Never infer verification from it.
func strictReview(db *gorm.DB) (bool, error) {
	var policy apple.ReviewPolicy
	if err := db.Where("id = ?", 1).Limit(1).Find(&policy).Error; err != nil {
		return true, err
	}
	return !policy.AllowUnverified, nil
}

func (s *Inventory) StrictReview(ctx context.Context) (bool, error) {
	return strictReview(s.db.WithContext(ctx))
}

func (s *Inventory) SetStrictReview(ctx context.Context, strict bool, admin uint) error {
	policy := apple.ReviewPolicy{ID: 1, AllowUnverified: !strict, UpdatedBy: admin}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"allow_unverified", "updated_by", "updated_at"}),
	}).Create(&policy).Error
}

// A locked record and mapping protect against duplicate clicks and stale
// targets. The unique PIN index arbitrates races with manual/CSV imports.
func (s *Inventory) Stock(ctx context.Context, id, expectedSKU, adminID uint, approve bool, decrypt func(string) (string, error)) (string, error) {
	status := "pending"
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var r apple.Record
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND kind=?", id, "received").Take(&r).Error; err != nil {
			return err
		}
		if r.StockID != 0 {
			status = r.StockStatus
			return nil
		}
		var b apple.Binding
		err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where("amount=?", r.Amount).Take(&b).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			status = "unbound"
			return nil
		}
		if err != nil {
			return err
		}
		if !b.Enabled {
			status = "disabled"
			return nil
		}
		if expectedSKU != 0 && expectedSKU != b.SKUID {
			status = "changed"
			return nil
		}
		if !r.Verified && !(adminID > 0 && approve) {
			strict, err := strictReview(tx.Clauses(clause.Locking{Strength: "SHARE"}))
			if err != nil {
				return err
			}
			if strict {
				status = "review"
				return nil
			}
		}
		if err = target(tx, &b, true); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				status = "invalid"
				return nil
			}
			return err
		}
		pin, err := decrypt(r.PINEncrypted)
		if err != nil {
			return err
		}
		now := time.Now()
		row := card.Secret{ProductID: b.ProductID, SKUID: b.SKUID, Status: card.StatusAvailable, Secret: pin, CreatedAt: now, UpdatedAt: now}
		created, err := cards.New(tx).CreateBatch([]card.Secret{row})
		if err != nil {
			return err
		}
		var actual card.Secret
		if err = tx.Select("id", "product_id", "sku_id").Where("apple_pin_hash=?", card.AppleFingerprint(pin)).Take(&actual).Error; err != nil {
			return err
		}
		status = "duplicate"
		label := b.Label
		if created == 1 {
			status = "stocked"
			batch := card.Batch{ProductID: b.ProductID, SKUID: b.SKUID, BatchNo: fmt.Sprintf("APPLE-US-%d", id), Source: card.SourceAppleMail, AppleRecordID: &id, TotalCount: 1}
			if adminID != 0 {
				batch.CreatedBy = &adminID
			}
			if err = cards.NewBatch(tx).Create(&batch); err != nil {
				return err
			}
			if err = tx.Model(&card.Secret{}).Where("id=?", actual.ID).Update("batch_id", batch.ID).Error; err != nil {
				return err
			}
		} else if actual.SKUID != b.SKUID {
			existing := apple.Binding{ProductID: actual.ProductID, SKUID: actual.SKUID}
			if err = target(tx, &existing, false); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			label = existing.Label
		}
		return tx.Model(&r).Updates(map[string]any{"stock_status": status, "stock_id": actual.ID, "product_id": actual.ProductID, "sku_id": actual.SKUID, "stock_label": label, "processed_at": now, "processed_by": adminID}).Error
	})
	return status, err
}
