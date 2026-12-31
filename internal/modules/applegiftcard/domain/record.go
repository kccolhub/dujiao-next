package domain

import "time"

// Record is an observation of one email, never a sellable inventory item.
type Record struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	EventKey     string     `gorm:"size:64;uniqueIndex;not null" json:"-"`
	MessageID    string     `gorm:"type:text" json:"message_id"`
	MailFrom     string     `json:"mail_from"`
	MailTo       string     `json:"mail_to"`
	SentAt       *time.Time `json:"sent_at"`
	Kind         string     `gorm:"size:16;index;not null" json:"kind"`
	OrderNumber  string     `gorm:"size:32;index" json:"order_number"`
	Sender       string     `json:"sender"`
	Recipient    string     `json:"recipient"`
	Amount       string     `gorm:"size:20;not null" json:"amount"`
	Currency     string     `gorm:"size:3;not null" json:"currency"`
	Quantity     string     `gorm:"size:12" json:"quantity"`
	PINEncrypted string     `gorm:"type:text" json:"-"`
	PINMasked    string     `gorm:"size:16" json:"pin_masked"`
	CreatedAt    time.Time  `json:"created_at"`
}

func (Record) TableName() string { return "apple_gift_card_records" }

type Filter struct {
	Kind, Search   string
	Page, PageSize int
}
