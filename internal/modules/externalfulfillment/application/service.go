package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/externalfulfillment/contract"
	"github.com/dujiao-next/internal/modules/externalfulfillment/domain"
)

type Service struct{ store contract.Store }

func New(store contract.Store) *Service { return &Service{store: store} }

type Settings struct {
	Name      string     `json:"name"`
	Accounts  string     `json:"accounts"`
	SKUs      string     `json:"skus"`
	Enabled   bool       `json:"enabled"`
	ExpiresAt *time.Time `json:"expires_at"`
}

type Issued struct {
	Credential *domain.Credential `json:"credential"`
	Token      string             `json:"token"`
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func validID(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func skuID(value string) (uint, bool) {
	number, err := strconv.ParseUint(value, 10, 32)
	return uint(number), err == nil && number > 0 && strconv.FormatUint(number, 10) == value
}

func normalizeScope(value string, sku bool) (string, error) {
	values := strings.FieldsFunc(value, func(c rune) bool {
		return c == ',' || c == '\n' || c == '\r' || c == ' ' || c == '\t'
	})
	if len(values) == 0 || len(values) > 1000 {
		return "", domain.ErrInvalid
	}
	seen := make(map[string]bool)
	result := make([]string, 0, len(values))
	for _, value := range values {
		if !validID(value) {
			return "", domain.ErrInvalid
		}
		if sku {
			if _, ok := skuID(value); !ok {
				return "", domain.ErrInvalid
			}
		}
		if !seen[value] {
			result = append(result, value)
			seen[value] = true
		}
	}
	return strings.Join(result, ","), nil
}

func apply(c *domain.Credential, settings Settings) error {
	name := strings.TrimSpace(settings.Name)
	if name == "" || len([]rune(name)) > 128 {
		return domain.ErrInvalid
	}
	accounts, err := normalizeScope(settings.Accounts, false)
	if err != nil {
		return err
	}
	skus, err := normalizeScope(settings.SKUs, true)
	if err != nil {
		return err
	}
	c.Name, c.Accounts, c.SKUs = name, accounts, skus
	c.Enabled, c.ExpiresAt = settings.Enabled, settings.ExpiresAt
	return nil
}

func issue() (string, string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", "", err
	}
	token := "nodus_" + hex.EncodeToString(secret[:])
	return token, digest(token), nil
}

func (s *Service) List(ctx context.Context) ([]domain.Credential, error) { return s.store.List(ctx) }

func (s *Service) Create(ctx context.Context, settings Settings) (*Issued, error) {
	c := &domain.Credential{}
	if err := apply(c, settings); err != nil {
		return nil, err
	}
	token, hash, err := issue()
	if err != nil {
		return nil, err
	}
	c.TokenHash = hash
	if err := s.store.Create(ctx, c); err != nil {
		return nil, err
	}
	return &Issued{Credential: c, Token: token}, nil
}

func (s *Service) Update(ctx context.Context, id uint, settings Settings) (*domain.Credential, error) {
	return s.store.Update(ctx, id, func(c *domain.Credential) error { return apply(c, settings) })
}

func (s *Service) Rotate(ctx context.Context, id uint) (*Issued, error) {
	token, hash, err := issue()
	if err != nil {
		return nil, err
	}
	c, err := s.store.Update(ctx, id, func(c *domain.Credential) error { c.TokenHash = hash; return nil })
	if err != nil {
		return nil, err
	}
	return &Issued{Credential: c, Token: token}, nil
}

func (s *Service) Allocate(ctx context.Context, token, key string, request domain.Request) (string, error) {
	if len(token) != 70 || !strings.HasPrefix(token, "nodus_") {
		return "", domain.ErrUnauthorized
	}
	if request.Channel != "xianyu" || !validID(request.AccountID) || !validID(request.OrderID) ||
		!validID(request.ItemID) || request.UnitIndex < 1 || request.UnitIndex > 100000 {
		return "", domain.ErrInvalid
	}
	if _, ok := skuID(request.SKU); !ok {
		return "", domain.ErrInvalid
	}
	payload, err := json.Marshal([]any{request.Channel, request.AccountID, request.OrderID, request.UnitIndex})
	if err != nil || key != digest(string(payload)) {
		return "", domain.ErrInvalid
	}
	return s.store.Allocate(ctx, digest(token), key, request, time.Now())
}

func (s *Service) Stock(ctx context.Context, token, account, sku string) (int64, error) {
	if len(token) != 70 || !strings.HasPrefix(token, "nodus_") {
		return 0, domain.ErrUnauthorized
	}
	if !validID(account) {
		return 0, domain.ErrInvalid
	}
	if _, ok := skuID(sku); !ok {
		return 0, domain.ErrInvalid
	}
	return s.store.Stock(ctx, digest(token), account, sku, time.Now())
}
