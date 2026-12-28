package domain

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/shared/money"
)

var (
	ErrInvalid      = errors.New("invalid request")
	ErrUnauthorized = errors.New("invalid or inactive credentials")
	ErrForbidden    = errors.New("SKU outside credential scope")
	ErrConflict     = errors.New("allocation conflict")
	ErrOutOfStock   = errors.New("stock unavailable")
	ErrNotFound     = errors.New("credential not found")
)

type Credential struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Name      string     `gorm:"size:128;not null" json:"name"`
	TokenHash string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	Accounts  string     `gorm:"type:text;not null" json:"-"` // Legacy NOT NULL column in existing test databases.
	SKUs      string     `gorm:"type:text;not null" json:"skus"`
	Enabled   bool       `gorm:"not null" json:"enabled"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (Credential) TableName() string { return "external_fulfillment_credentials" }

func (c *Credential) Authorized(sku string, now time.Time) error {
	if !c.Enabled || (c.ExpiresAt != nil && !now.Before(*c.ExpiresAt)) {
		return ErrUnauthorized
	}
	if !contains(c.SKUs, sku) {
		return ErrForbidden
	}
	return nil
}

func contains(list, value string) bool {
	for _, entry := range strings.Split(list, ",") {
		if entry == value {
			return true
		}
	}
	return false
}

// CatalogSKU is the public product information granted to a fulfillment application.
type CatalogSKU struct {
	SKU         string `json:"sku"`
	SKUCode     string `json:"sku_code"`
	ProductName string `json:"product_name"`
	Name        string `json:"name"`
	Price       string `json:"price"`
	Available   int64  `json:"available"`
	Active      bool   `json:"active"`
}

type Request struct {
	SKU string `json:"sku"`
}

// ConsumedCard holds the SKU values read in the inventory transaction.
type ConsumedCard struct {
	CardSecretID uint
	Code         string       `json:"-"`
	CostPrice    money.Amount `json:"-"`
	PaidAmount   money.Amount `json:"-"`
}

// Allocation 永久记录外部订单的分配结果，库存卡密与幂等键均唯一。
type Allocation struct {
	ID             uint    `gorm:"primaryKey"`
	IdempotencyKey string  `gorm:"size:64;uniqueIndex;not null"`
	CredentialID   uint    `gorm:"index;not null"`
	Request        Request `gorm:"embedded;embeddedPrefix:request_"`
	CardSecretID   *uint   `gorm:"uniqueIndex"`
	Code           string  `gorm:"type:text;not null"`
	// Existing allocations have NULL snapshots until an explicit backfill. Zero is a valid price.
	CostPrice  *money.Amount `gorm:"type:decimal(20,2)" json:"-"`
	PaidAmount *money.Amount `gorm:"type:decimal(20,2)" json:"-"`
	CreatedAt  time.Time
}

func (Allocation) TableName() string { return "external_fulfillment_allocations" }
