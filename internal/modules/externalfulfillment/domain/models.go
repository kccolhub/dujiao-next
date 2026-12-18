package domain

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalid      = errors.New("invalid request")
	ErrUnauthorized = errors.New("invalid or inactive credentials")
	ErrForbidden    = errors.New("account or SKU outside credential scope")
	ErrConflict     = errors.New("allocation conflict")
	ErrOutOfStock   = errors.New("stock unavailable")
	ErrNotFound     = errors.New("credential not found")
)

type Credential struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	Name      string     `gorm:"size:128;not null" json:"name"`
	TokenHash string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	Accounts  string     `gorm:"type:text;not null" json:"accounts"`
	SKUs      string     `gorm:"type:text;not null" json:"skus"`
	Enabled   bool       `gorm:"not null" json:"enabled"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (Credential) TableName() string { return "external_fulfillment_credentials" }

func (c *Credential) Authorized(account, sku string, now time.Time) error {
	if !c.Enabled || (c.ExpiresAt != nil && !now.Before(*c.ExpiresAt)) {
		return ErrUnauthorized
	}
	if !contains(c.Accounts, account) || !contains(c.SKUs, sku) {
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

type Request struct {
	Channel   string `json:"channel"`
	AccountID string `json:"account_id"`
	OrderID   string `json:"order_id"`
	ItemID    string `json:"item_id"`
	SKU       string `json:"sku"`
	UnitIndex int    `json:"unit_index"`
}

// Allocation 永久记录外部订单的分配结果，库存卡密与幂等键均唯一。
type Allocation struct {
	ID             uint    `gorm:"primaryKey"`
	IdempotencyKey string  `gorm:"size:64;uniqueIndex;not null"`
	CredentialID   uint    `gorm:"index;not null"`
	Request        Request `gorm:"embedded;embeddedPrefix:request_"`
	CardSecretID   *uint   `gorm:"uniqueIndex"`
	Code           string  `gorm:"type:text;not null"`
	CreatedAt      time.Time
}

func (Allocation) TableName() string { return "external_fulfillment_allocations" }
