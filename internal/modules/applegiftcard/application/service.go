package application

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/dujiao-next/internal/crypto"
	"github.com/dujiao-next/internal/modules/applegiftcard/contract"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
)

type Service struct {
	inventory contract.Inventory
	store     contract.Store
	key       []byte
}

func New(store contract.Store, secret string) *Service {
	s := &Service{store: store}
	if strings.TrimSpace(secret) != "" {
		s.key = crypto.DeriveKey("apple-gift-card-us:" + secret)
	}
	return s
}

type Preview struct {
	Subject   string `json:"subject"`
	Text      string `json:"text"`
	HTML      string `json:"html,omitempty"`
	Truncated bool   `json:"truncated"`
}

type Detail struct {
	PIN     string   `json:"pin,omitempty"`
	Preview *Preview `json:"preview,omitempty"`
}

type Event struct {
	Preview  *Preview `json:"preview,omitempty"`
	Verified bool     `json:"apple_dkim_verified,omitempty"`
	Status   string   `json:"status"`
	Mail     struct {
		From      string     `json:"from"`
		To        string     `json:"to"`
		MessageID string     `json:"message_id"`
		SentAt    *time.Time `json:"sent_at"`
	} `json:"mail"`
	Card struct {
		Kind        string `json:"kind"`
		Sender      string `json:"sender"`
		Recipient   string `json:"recipient"`
		OrderNumber string `json:"order_number"`
		Amount      string `json:"amount"`
		Currency    string `json:"currency"`
		Quantity    string `json:"quantity"`
		PIN         string `json:"pin"`
	} `json:"card"`
}

var (
	ErrInvalid    = errors.New("invalid gift card event")
	pinPattern    = regexp.MustCompile("^X[A-Z0-9]{15}$")
	amountPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,7})\.[0-9]{2}$`)
	orderPattern  = regexp.MustCompile("^W[0-9]{8,12}$")
	qtyPattern    = regexp.MustCompile("^[1-9][0-9]{0,9}$")
)

func (s *Service) Record(ctx context.Context, event Event) (bool, error) {
	m, c := event.Mail, event.Card
	if len(s.key) == 0 {
		return false, errors.New("missing application key")
	}
	if event.Status != "found" || c.Currency != "USD" || !amountPattern.MatchString(c.Amount) || c.Amount == "0.00" {
		return false, ErrInvalid
	}
	for _, value := range []string{m.From, m.To, m.MessageID, c.Sender, c.Recipient} {
		if len(value) > 998 || strings.ContainsAny(value, "\r\n\x00") {
			return false, ErrInvalid
		}
	}
	// Keep the outer sender for forwarded mail. Only an authenticated
	// Apple original can qualify for automatic inventory below.
	if addr, err := mail.ParseAddress(m.From); err != nil || addr.Address != m.From {
		return false, ErrInvalid
	}
	r := domain.Record{Kind: c.Kind, MailFrom: m.From, MailTo: m.To, MessageID: m.MessageID, SentAt: m.SentAt, Sender: c.Sender, Recipient: c.Recipient, Amount: c.Amount, Currency: c.Currency, OrderNumber: c.OrderNumber, Quantity: c.Quantity}
	switch c.Kind {
	case "sent":
		if c.PIN != "" || c.Recipient == "" || !orderPattern.MatchString(c.OrderNumber) || !qtyPattern.MatchString(c.Quantity) {
			return false, ErrInvalid
		}
	case "received":
		if c.OrderNumber != "" || c.Quantity != "" || !pinPattern.MatchString(c.PIN) || m.To != c.Recipient {
			return false, ErrInvalid
		}
		for _, value := range []string{m.From, m.To, m.MessageID, c.Sender, c.Recipient} {
			if strings.Contains(strings.ToUpper(value), c.PIN) {
				return false, ErrInvalid
			}
		}
		encrypted, err := crypto.Encrypt(s.key, c.PIN)
		if err != nil {
			return false, err
		}
		r.Verified = event.Verified && m.To != "" && m.From == "just_for_you@giftcards.apple.com"
		r.PINEncrypted = encrypted
		r.PINMasked = "************" + c.PIN[12:]
	default:
		return false, ErrInvalid
	}
	if preview := event.Preview; preview != nil {
		if len(preview.Subject) > 2048 || len(preview.Text) > 64*1024 || len(preview.HTML) > 192*1024 {
			return false, ErrInvalid
		}
		setDisplayFields(&r, preview)
		payload, err := json.Marshal(preview)
		if err != nil {
			return false, err
		}
		r.PreviewEncrypted, err = crypto.Encrypt(s.key, string(payload))
		if err != nil {
			return false, err
		}
		// Preview formatting is not part of the message identity.
		event.Preview = nil
	}
	// Keep the original Message-ID case. For missing IDs, compare the complete
	// normalized event, including the original date, without storing raw JSON.
	mac := hmac.New(sha256.New, s.key)
	if m.MessageID != "" {
		mac.Write([]byte("id:" + m.MessageID))
	} else {
		mac.Write([]byte("event:"))
		event.Verified = false
		if err := json.NewEncoder(mac).Encode(event); err != nil {
			return false, err
		}
	}
	r.EventKey = hex.EncodeToString(mac.Sum(nil))
	created, err := s.store.Insert(ctx, &r)
	// Keep mail even if inventory is unavailable. Unfinished records remain retryable.
	if err == nil && created && s.inventory != nil && r.Kind == "received" {
		if _, stockErr := s.stock(ctx, r.ID, 0, 0, false); stockErr != nil {
			slog.Warn("Apple card stored but inventory pending", "record_id", r.ID)
		}
	}
	return created, err
}

func (s *Service) List(ctx context.Context, f domain.Filter) ([]domain.Record, int64, error) {
	return s.store.List(ctx, f)
}

func (s *Service) Detail(ctx context.Context, id uint) (*Detail, error) {
	r, err := s.store.FindDetail(ctx, id)
	if err != nil || r == nil {
		return nil, err
	}
	d := &Detail{}
	if r.Kind == "received" {
		d.PIN, err = crypto.Decrypt(s.key, r.PINEncrypted)
		if err != nil || !pinPattern.MatchString(d.PIN) {
			return nil, ErrInvalid
		}
	}
	if r.PreviewEncrypted != "" {
		raw, err := crypto.Decrypt(s.key, r.PreviewEncrypted)
		if err != nil {
			return nil, err
		}
		var preview Preview
		if err = json.Unmarshal([]byte(raw), &preview); err != nil {
			return nil, err
		}
		d.Preview = &preview
	}
	return d, nil
}
