package contract

import (
	"context"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
)

type Inventory interface {
	Bindings(context.Context) ([]domain.Binding, error)
	Unbind(context.Context, string, uint) error
	SaveBinding(context.Context, domain.Binding) (domain.Binding, error)
	Stock(ctx context.Context, id, expectedSKU, adminID uint, approve bool, decrypt func(string) (string, error)) (string, error)
}

type Store interface {
	FindDetail(context.Context, uint) (*domain.Record, error)
	Insert(context.Context, *domain.Record) (bool, error)
	List(context.Context, domain.Filter) ([]domain.Record, int64, error)
}
