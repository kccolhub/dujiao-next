package gormstore

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/externalfulfillment/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Consume 在分配事务中从指定 SKU 的共享库存消费一张卡密。
type Consume func(*gorm.DB, string, time.Time) (domain.ConsumedCard, error)
type Count func(*gorm.DB, string) (int64, error)
type Describe func(*gorm.DB, string) (*domain.CatalogSKU, error)

type Store struct {
	db       *gorm.DB
	consume  Consume
	count    Count
	describe Describe
}

func New(db *gorm.DB, consume Consume, count Count, describe Describe) *Store {
	return &Store{db: db, consume: consume, count: count, describe: describe}
}

func (s *Store) Stock(ctx context.Context, tokenHash, sku string, now time.Time) (int64, error) {
	db := s.db.WithContext(ctx)
	var credential domain.Credential
	err := db.Where("token_hash = ?", tokenHash).First(&credential).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, domain.ErrUnauthorized
	}
	if err != nil {
		return 0, err
	}
	if err = credential.Authorized(sku, now); err != nil {
		return 0, err
	}
	return s.count(db, sku)
}

func (s *Store) Catalog(ctx context.Context, tokenHash string, now time.Time) ([]domain.CatalogSKU, error) {
	db := s.db.WithContext(ctx)
	var credential domain.Credential
	err := db.Where("token_hash = ?", tokenHash).First(&credential).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	result := make([]domain.CatalogSKU, 0)
	for _, sku := range strings.Split(credential.SKUs, ",") {
		if err = credential.Authorized(sku, now); err != nil {
			return nil, err
		}
		item, err := s.describe(db, sku)
		if err != nil {
			return nil, err
		}
		if item != nil {
			result = append(result, *item)
		}
	}
	return result, nil
}

func (s *Store) List(ctx context.Context) ([]domain.Credential, error) {
	result := make([]domain.Credential, 0)
	err := s.db.WithContext(ctx).Order("id desc").Find(&result).Error
	return result, err
}

func (s *Store) Create(ctx context.Context, c *domain.Credential) error {
	return s.db.WithContext(ctx).Create(c).Error
}

func (s *Store) Update(ctx context.Context, id uint, update func(*domain.Credential) error) (*domain.Credential, error) {
	var c domain.Credential
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&c, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if err = update(&c); err != nil {
			return err
		}
		return tx.Save(&c).Error
	})
	return &c, err
}

func (s *Store) Allocate(ctx context.Context, tokenHash, key string, request domain.Request, now time.Time) (string, error) {
	var code string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var credential domain.Credential
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("token_hash = ?", tokenHash).First(&credential).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if err = credential.Authorized(request.SKU, now); err != nil {
			return err
		}

		record := domain.Allocation{IdempotencyKey: key, CredentialID: credential.ID, Request: request}
		insert := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "idempotency_key"}}, DoNothing: true}).Create(&record)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected == 0 {
			var existing domain.Allocation
			if err = tx.Where("idempotency_key = ?", key).First(&existing).Error; err != nil {
				return err
			}
			if existing.CredentialID != credential.ID || existing.Request != request {
				return domain.ErrConflict
			}
			code = existing.Code
			return nil
		}
		card, err := s.consume(tx, request.SKU, now)
		if err != nil {
			return err
		}
		record.CardSecretID, record.Code = &card.CardSecretID, card.Code
		record.CostPrice, record.PaidAmount = &card.CostPrice, &card.PaidAmount
		if err = tx.Save(&record).Error; err != nil {
			return err
		}
		code = card.Code
		return nil
	})
	if err != nil {
		return "", err
	}
	return code, nil
}
