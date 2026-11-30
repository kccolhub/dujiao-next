package runtimekeys

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

type RuntimeKeys struct {
	Application, AdminJWT, UserJWT string
}

// EnsureRuntimeKeys initializes the key set once in this PostgreSQL database.
// A transaction-level lock also serializes table creation on a fresh database.
func EnsureRuntimeKeys(ctx context.Context, db *sql.DB, seed RuntimeKeys) (RuntimeKeys, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return RuntimeKeys{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(724030718611)"); err != nil {
		return RuntimeKeys{}, err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS dujiao_runtime_keys (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		app_key TEXT NOT NULL,
		admin_jwt_key TEXT NOT NULL,
		user_jwt_key TEXT NOT NULL
	)`); err != nil {
		return RuntimeKeys{}, err
	}

	var keys RuntimeKeys
	err = tx.QueryRowContext(ctx, "SELECT app_key, admin_jwt_key, user_jwt_key FROM dujiao_runtime_keys WHERE id = 1").
		Scan(&keys.Application, &keys.AdminJWT, &keys.UserJWT)
	if errors.Is(err, sql.ErrNoRows) {
		keys = seed
		if keys == (RuntimeKeys{}) {
			keys = RuntimeKeys{generateRuntimeKey(), generateRuntimeKey(), generateRuntimeKey()}
		}
		_, err = tx.ExecContext(ctx,
			"INSERT INTO dujiao_runtime_keys (id, app_key, admin_jwt_key, user_jwt_key) VALUES (1, $1, $2, $3)",
			keys.Application, keys.AdminJWT, keys.UserJWT)
	}
	if err != nil {
		return RuntimeKeys{}, err
	}
	if err := tx.Commit(); err != nil {
		return RuntimeKeys{}, err
	}
	return keys, nil
}

func generateRuntimeKey() string {
	var secret [32]byte
	rand.Read(secret[:])
	return hex.EncodeToString(secret[:])
}
