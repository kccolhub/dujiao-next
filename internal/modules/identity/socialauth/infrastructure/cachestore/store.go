package cachestore

import (
	"context"
	"time"

	"github.com/dujiao-next/internal/cache"
	socialcontract "github.com/dujiao-next/internal/modules/identity/socialauth/contract"
)

type SocialOAuthStore struct{}

func (SocialOAuthStore) Put(ctx context.Context, key string, intent socialcontract.Intent, ttl time.Duration) error {
	return cache.SetJSONRequired(ctx, "user_auth:social_oauth:"+key, intent, ttl)
}

func (SocialOAuthStore) Take(ctx context.Context, key string) (*socialcontract.Intent, error) {
	var intent socialcontract.Intent
	found, err := cache.GetDelJSONRequired(ctx, "user_auth:social_oauth:"+key, &intent)
	if err != nil || !found {
		return nil, err
	}
	return &intent, nil
}
