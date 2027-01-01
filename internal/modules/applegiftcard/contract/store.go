package contract

import (
	"context"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
)

type Inventory interface {
	StrictReview(context.Context) (bool, error)
	SetStrictReview(ctx context.Context, strict bool, admin uint) error
	Bindings(context.Context) ([]domain.Binding, error)
	Unbind(context.Context, string, uint) error
	SaveBinding(context.Context, domain.Binding) (domain.Binding, error)
	Stock(ctx context.Context, id, expectedSKU, adminID uint, approve bool, decrypt func(string) (string, error)) (string, error)
}

type Store interface {
	BackfillDisplayFields(context.Context, func(*domain.Record) error) error
	FindDetail(context.Context, uint) (*domain.Record, error)
	Insert(context.Context, *domain.Record) (bool, error)
	List(context.Context, domain.Filter) ([]domain.Record, int64, error)
}
