package gormstore

import (
	"context"
	"errors"
	"time"

	"github.com/dujiao-next/internal/modules/externalfulfillment/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Consume 在分配事务中从指定 SKU 的共享库存消费一张卡密。
type Consume func(*gorm.DB, string, time.Time) (uint, string, error)
type Count func(*gorm.DB, string) (int64, error)

type Store struct {
	db      *gorm.DB
	consume Consume
	count   Count
}

func New(db *gorm.DB, consume Consume, count Count) *Store {
	return &Store{db: db, consume: consume, count: count}
}

func (s *Store) Stock(ctx context.Context, tokenHash, account, sku string, now time.Time) (int64, error) {
	db := s.db.WithContext(ctx)
	var credential domain.Credential
	err := db.Where("token_hash = ?", tokenHash).First(&credential).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, domain.ErrUnauthorized
	}
	if err != nil {
		return 0, err
	}
	if err = credential.Authorized(account, sku, now); err != nil {
		return 0, err
	}
	return s.count(db, sku)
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
		if err = credential.Authorized(request.AccountID, request.SKU, now); err != nil {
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
		secretID, content, err := s.consume(tx, request.SKU, now)
		if err != nil {
			return err
		}
		record.CardSecretID, record.Code = &secretID, content
		if err = tx.Save(&record).Error; err != nil {
			return err
		}
		code = content
		return nil
	})
	if err != nil {
		return "", err
	}
	return code, nil
}
