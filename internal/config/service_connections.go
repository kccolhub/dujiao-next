package config

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var serviceKeyPrefix = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// applyServiceConnections reads the shared microservice chart's environment.
// Standalone config.yml deployments continue to use their own connections.
func applyServiceConnections(cfg *Config, env func(string) string) error {
	switch env("DB_ENGINE") {
	case "postgres", "postgresql", "pgsql":
	default:
		return errors.New("DB_ENGINE must specify PostgreSQL")
	}
	host := strings.TrimSpace(env("DB_MIGRATION_HOST"))
	if host == "" {
		host = strings.TrimSpace(env("DB_HOST"))
		// The shared chart provides CloudNativePG's transaction pooler.
		// DDL and pgx prepared queries use the matching primary service.
		label, rest, _ := strings.Cut(host, ".")
		if strings.HasSuffix(label, "-pooler") {
			host = strings.TrimSuffix(label, "-pooler") + "-rw"
			if rest != "" {
				host += "." + rest
			}
		}
	}
	port, err := strconv.Atoi(env("DB_PORT"))
	if err != nil || port < 1 || port > 65535 {
		return errors.New("DB_PORT must be a valid port")
	}
	user, password, database := env("DB_USER"), env("DB_PASSWORD"), env("DB_NAME")
	if host == "" || user == "" || password == "" || database == "" {
		return errors.New("PostgreSQL service requires a host, database, user and password")
	}
	tlsMode := env("DB_SSL_MODE")
	if tlsMode == "" {
		tlsMode = "require"
	}
	dsn := url.URL{
		Scheme:   "postgres",
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		User:     url.UserPassword(user, password),
		Path:     "/" + database,
		RawPath:  "/" + url.PathEscape(database),
		RawQuery: url.Values{"sslmode": {tlsMode}, "connect_timeout": {"5"}}.Encode(),
	}
	cfg.Database.Driver, cfg.Database.DSN = "postgres", dsn.String()
	cfg.Bootstrap.DatabaseKeys, cfg.Bootstrap.WebSetup = true, true

	prefix := strings.TrimRight(strings.TrimSpace(env("REDIS_KEY_PREFIX")), ":")
	if cfg.Redis.Host == "" || cfg.Redis.Port <= 0 || cfg.Redis.Username == "" || cfg.Redis.Password == "" ||
		!serviceKeyPrefix.MatchString(prefix) || prefix == "asynq" {
		return errors.New("Redis service requires host, port, ACL credentials and an isolated REDIS_KEY_PREFIX")
	}
	cfg.Redis.Prefix = prefix
	cfg.Redis.ServicePrefix = prefix + ":"
	cfg.Queue.Host, cfg.Queue.Port = cfg.Redis.Host, cfg.Redis.Port
	cfg.Queue.Username, cfg.Queue.Password = cfg.Redis.Username, cfg.Redis.Password
	cfg.Queue.DB = cfg.Redis.DB
	cfg.Queue.KeyPrefix = cfg.Redis.ServicePrefix
	return nil
}
