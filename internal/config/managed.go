package config

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// PrepareManagedFile creates a private configuration once. Environment
// overrides allow an existing installation to import its current keys.
func PrepareManagedFile(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) || os.Getenv("DJ_REQUIRE_CONFIG") == "true" {
		return err
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	key := func(name string) string {
		if value := os.Getenv(name); value != "" {
			return value
		}
		return hex.EncodeToString(randomKey())
	}
	config := map[string]any{
		"app":       map[string]string{"secret_key": key("APP_SECRET_KEY")},
		"jwt":       map[string]string{"secret": key("JWT_SECRET")},
		"user_jwt":  map[string]string{"secret": key("USER_JWT_SECRET")},
		"bootstrap": map[string]bool{"web_setup": true},
	}
	if dsn := os.Getenv("DATABASE_DSN"); dsn != "" {
		driver := os.Getenv("DATABASE_DRIVER")
		if driver == "" {
			return fmt.Errorf("DATABASE_DRIVER is required when importing DATABASE_DSN")
		}
		config["database"] = map[string]string{"driver": driver, "dsn": dsn}
	}
	temp, err := os.CreateTemp(directory, ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	encoder := json.NewEncoder(temp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(config); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	// Publish without replacing a configuration written by another process.
	if err := os.Link(temp.Name(), path); err != nil && !os.IsExist(err) {
		return err
	}
	return nil
}

func randomKey() []byte {
	key := make([]byte, 32)
	rand.Read(key)
	return key
}

// SetupCode is scoped to installation and does not disclose runtime keys.
func SetupCode(secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("dujiao-next:initial-admin:v1"))
	return hex.EncodeToString(mac.Sum(nil))
}
