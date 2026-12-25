package presence

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const window = 5 * time.Minute

// Tracker keeps a bounded per-process fallback for installations without Redis
// and for temporary outages. Durable page counts never depend on this cache.
type Tracker struct {
	client *redis.Client
	key    string
	mu     sync.Mutex
	seen   map[string]int64
	swept  int64
}

func New(client *redis.Client, key string) *Tracker {
	return &Tracker{client: client, key: key, seen: map[string]int64{}}
}

func (t *Tracker) sweep(cutoff int64) {
	for id, ts := range t.seen {
		if ts <= cutoff {
			delete(t.seen, id)
		}
	}
	t.swept = cutoff
}

func (t *Tracker) Touch(ctx context.Context, id string, now time.Time) {
	cutoff := now.Add(-window).Unix()
	t.mu.Lock()
	if cutoff-t.swept >= 60 {
		t.sweep(cutoff)
	}
	if ts, ok := t.seen[id]; (ok || len(t.seen) < 100000) && now.Unix() > ts {
		t.seen[id] = now.Unix()
	}
	t.mu.Unlock()
	if t.client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	pipe := t.client.Pipeline()
	pipe.ZRemRangeByScore(ctx, t.key, "-inf", strconv.FormatInt(cutoff, 10))
	pipe.ZAddGT(ctx, t.key, redis.Z{Member: id, Score: float64(now.Unix())})
	pipe.Expire(ctx, t.key, window)
	_, _ = pipe.Exec(ctx)
}

func (t *Tracker) Count(ctx context.Context, now time.Time) int64 {
	cutoff := now.Add(-window).Unix()
	t.mu.Lock()
	t.sweep(cutoff)
	local := int64(len(t.seen))
	t.mu.Unlock()
	if t.client != nil {
		ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
		defer cancel()
		n, err := t.client.ZCount(ctx, t.key, "("+strconv.FormatInt(cutoff, 10), "+inf").Result()
		if err == nil {
			return max(n, local)
		}
	}
	return local
}
