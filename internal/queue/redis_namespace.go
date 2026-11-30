package queue

import (
	"context"
	"strings"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

type namespacedRedisOptions struct {
	asynq.RedisClientOpt
	prefix redisPrefixHook
}

func (o namespacedRedisOptions) MakeRedisClient() interface{} {
	client := o.RedisClientOpt.MakeRedisClient().(*redis.Client)
	client.AddHook(o.prefix)
	return &namespacedRedisClient{Client: client, prefix: o.prefix}
}

type namespacedRedisClient struct {
	*redis.Client
	prefix redisPrefixHook
}

// Pub/Sub subscriptions bypass the regular Redis command hooks.
func (c *namespacedRedisClient) Subscribe(ctx context.Context, channels ...string) *redis.PubSub {
	prefixed := make([]string, len(channels))
	for i, channel := range channels {
		prefixed[i] = c.prefix.apply(channel)
	}
	return c.Client.Subscribe(ctx, prefixed...)
}

type redisPrefixHook string

func (p redisPrefixHook) apply(value string) string {
	if strings.HasPrefix(value, "asynq:") {
		return string(p) + value
	}
	return value
}

func (p redisPrefixHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func (p redisPrefixHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, command redis.Cmder) error {
		p.rewrite(command)
		return next(ctx, command)
	}
}

func (p redisPrefixHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, commands []redis.Cmder) error {
		for _, command := range commands {
			p.rewrite(command)
		}
		return next(ctx, commands)
	}
}

func (p redisPrefixHook) rewrite(command redis.Cmder) {
	// Asynq passes key prefixes to Lua in ARGV as well as passing keys in
	// KEYS. Task payloads are serialized as bytes and are left untouched.
	for i, argument := range command.Args() {
		if value, ok := argument.(string); ok {
			command.Args()[i] = p.apply(value)
		}
	}
}
