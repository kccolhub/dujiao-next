package application

import (
	"context"
	"github.com/dujiao-next/internal/crypto"
	"github.com/dujiao-next/internal/modules/applegiftcard/contract"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
)

func (s *Service) WithInventory(i contract.Inventory) *Service { s.inventory = i; return s }
func (s *Service) Bindings(ctx context.Context) ([]domain.Binding, error) {
	if s.inventory == nil {
		return nil, ErrInvalid
	}
	return s.inventory.Bindings(ctx)
}
func (s *Service) SaveBinding(ctx context.Context, b domain.Binding) (domain.Binding, error) {
	if s.inventory == nil || !amountPattern.MatchString(b.Amount) || b.Amount == "0.00" || b.UpdatedBy == 0 || b.ProductID == 0 || b.SKUID == 0 {
		return domain.Binding{}, ErrInvalid
	}
	return s.inventory.SaveBinding(ctx, b)
}
func (s *Service) Unbind(ctx context.Context, amount string, sku uint) error {
	if s.inventory == nil || !amountPattern.MatchString(amount) || sku == 0 {
		return ErrInvalid
	}
	return s.inventory.Unbind(ctx, amount, sku)
}

func (s *Service) Restock(ctx context.Context, id, sku, admin uint, approve bool) (string, error) {
	if s.inventory == nil || id == 0 || sku == 0 || admin == 0 {
		return "", ErrInvalid
	}
	return s.stock(ctx, id, sku, admin, approve)
}
func (s *Service) stock(ctx context.Context, id, sku, admin uint, approve bool) (string, error) {
	return s.inventory.Stock(ctx, id, sku, admin, approve, func(enc string) (string, error) {
		pin, err := crypto.Decrypt(s.key, enc)
		if err != nil || !pinPattern.MatchString(pin) {
			return "", ErrInvalid
		}
		return pin, nil
	})
}

func (s *Service) StrictReview(ctx context.Context) (bool, error) {
	if s.inventory == nil {
		return true, ErrInvalid
	}
	return s.inventory.StrictReview(ctx)
}
func (s *Service) SetStrictReview(ctx context.Context, strict bool, admin uint) error {
	if s.inventory == nil || admin == 0 {
		return ErrInvalid
	}
	return s.inventory.SetStrictReview(ctx, strict, admin)
}
