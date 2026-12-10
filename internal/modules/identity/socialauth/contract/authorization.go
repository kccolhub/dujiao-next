package socialauthcontract

import (
	"context"
	"errors"
	"time"
)

var (
	ErrDisabled = errors.New("social login unavailable")
	ErrInvalid  = errors.New("invalid social authorization")
	ErrProvider = errors.New("social provider exchange failed")
)

// Authorizer only returns a provider identity after checking the website
// application and consuming the browser's single-use authorization state.
type Authorizer interface {
	Providers() map[string]string
	Start(ctx context.Context, provider, origin, verifier string, userID uint) (string, error)
	Verify(ctx context.Context, provider, origin, code, state, verifier string, userID uint) (string, error)
	IdentityEnabled(provider, subject string) bool
}

type Intent struct {
	Provider string
	ClientID string
	Redirect string
	UserID   uint
}

type Store interface {
	Put(ctx context.Context, key string, intent Intent, ttl time.Duration) error
	Take(ctx context.Context, key string) (*Intent, error)
}
