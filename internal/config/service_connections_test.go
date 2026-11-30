package config

import (
	"net/url"
	"testing"
)

func TestServiceConnections(t *testing.T) {
	env := map[string]string{
		"DB_ENGINE": "postgres", "DB_HOST": "postgres-test-pooler.svc",
		"DB_PORT": "5432", "DB_USER": "dujiao", "DB_NAME": "dujiao",
		"DB_PASSWORD": "a@:/%#secret", "DB_SSL_MODE": "require",
		"REDIS_KEY_PREFIX": "micro_service_dujiao_next:",
	}
	cfg := Config{Redis: RedisConfig{Host: "redis-master", Port: 6379, Username: "dujiao", Password: "redis-password"}}
	if err := applyServiceConnections(&cfg, func(key string) string { return env[key] }); err != nil {
		t.Fatal(err)
	}
	dsn, err := url.Parse(cfg.Database.DSN)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := dsn.User.Password()
	if dsn.Hostname() != "postgres-test-rw.svc" || password != env["DB_PASSWORD"] || dsn.Query().Get("sslmode") != "require" ||
		cfg.Database.Driver != "postgres" || !cfg.Bootstrap.DatabaseKeys || !cfg.Bootstrap.WebSetup {
		t.Fatal("invalid PostgreSQL or bootstrap configuration")
	}
	if cfg.Redis.Prefix != "micro_service_dujiao_next" ||
		cfg.Redis.ScopeKey("2fa:token") != "micro_service_dujiao_next:2fa:token" ||
		cfg.Queue.KeyPrefix != cfg.Redis.ServicePrefix || cfg.Queue.Username != cfg.Redis.Username ||
		cfg.Queue.Password != cfg.Redis.Password || cfg.Queue.DB != cfg.Redis.DB {
		t.Fatal("queue and cache do not share the configured ACL")
	}
	env["REDIS_KEY_PREFIX"] = ""
	if err := applyServiceConnections(&cfg, func(key string) string { return env[key] }); err == nil {
		t.Fatal("missing Redis namespace was accepted")
	}
}
