package contract

import (
	"context"
	"github.com/dujiao-next/internal/modules/applegiftcard/domain"
)

type Store interface {
	Insert(context.Context, *domain.Record) (bool, error)
	List(context.Context, domain.Filter) ([]domain.Record, int64, error)
}
