package contract

import (
	"context"
	"time"

	"github.com/dujiao-next/internal/modules/externalfulfillment/domain"
)

type Store interface {
	List(context.Context) ([]domain.Credential, error)
	Create(context.Context, *domain.Credential) error
	Update(context.Context, uint, func(*domain.Credential) error) (*domain.Credential, error)
	Allocate(context.Context, string, string, domain.Request, time.Time) (string, error)
	Stock(context.Context, string, string, time.Time) (int64, error)
	Catalog(context.Context, string, time.Time) ([]domain.CatalogSKU, error)
}
