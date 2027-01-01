package domain

import "time"

// Binding maps one US face value to exactly one local SKU.
type Binding struct {
	Amount    string    `gorm:"primaryKey;size:20" json:"amount"`
	ProductID uint      `json:"product_id"`
	SKUID     uint      `gorm:"column:sku_id;uniqueIndex" json:"sku_id"`
	Label     string    `json:"label"`
	Enabled   bool      `json:"enabled"`
	Valid     bool      `gorm:"-" json:"valid"`
	UpdatedBy uint      `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (Binding) TableName() string { return "apple_gift_card_bindings" }

// Record is an observation of one email, never a sellable inventory item.
type Record struct {
	Verified         bool       `gorm:"default:false" json:"verified"`
	StockStatus      string     `gorm:"size:16" json:"stock_status"`
	StockID          uint       `json:"stock_id"`
	ProductID        uint       `json:"product_id"`
	SKUID            uint       `gorm:"column:sku_id" json:"sku_id"`
	StockLabel       string     `json:"stock_label"`
	ProcessedBy      uint       `json:"processed_by"`
	ProcessedAt      *time.Time `json:"processed_at"`
	ID               uint       `gorm:"primaryKey" json:"id"`
	EventKey         string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	MessageID        string     `gorm:"type:text" json:"message_id"`
	MailFrom         string     `json:"mail_from"`
	MailTo           string     `json:"mail_to"`
	SentAt           *time.Time `json:"sent_at"`
	Kind             string     `gorm:"size:16;index;not null" json:"kind"`
	OrderNumber      string     `gorm:"size:32;index" json:"order_number"`
	SenderName       string     `json:"sender_name,omitempty"`
	QuotedRecipient  string     `json:"quoted_recipient,omitempty"`
	Sender           string     `json:"sender"`
	Recipient        string     `json:"recipient"`
	Amount           string     `gorm:"size:20;not null" json:"amount"`
	Currency         string     `gorm:"size:3;not null" json:"currency"`
	Quantity         string     `gorm:"size:12" json:"quantity"`
	PreviewEncrypted string     `gorm:"type:text" json:"-"`
	PINEncrypted     string     `gorm:"type:text" json:"-"`
	PINMasked        string     `gorm:"size:16" json:"pin_masked"`
	CreatedAt        time.Time  `json:"created_at"`
}

func (Record) TableName() string { return "apple_gift_card_records" }

type Filter struct {
	ID             uint
	Kind, Search   string
	Page, PageSize int
}

// ReviewPolicy applies to Apple US inventory only. A missing policy means strict review.
type ReviewPolicy struct {
	ID              uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	AllowUnverified bool      `gorm:"not null;default:false" json:"-"`
	UpdatedBy       uint      `json:"updated_by"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (ReviewPolicy) TableName() string { return "apple_gift_card_review_policy" }
