package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestManagedFileImportAndReuse(t *testing.T) {
	t.Setenv("APP_SECRET_KEY", "existing-app-key")
	t.Setenv("JWT_SECRET", "")
	t.Setenv("USER_JWT_SECRET", "")
	t.Setenv("DATABASE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", "host=postgres dbname=app")
	path := filepath.Join(t.TempDir(), "settings", "config.yml")

	var writers sync.WaitGroup
	for range 8 {
		writers.Go(func() {
			if err := PrepareManagedFile(path); err != nil {
				t.Error(err)
			}
		})
	}
	writers.Wait()
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]map[string]any
	if err := json.Unmarshal(first, &settings); err != nil {
		t.Fatal(err)
	}
	admin, user := settings["jwt"]["secret"], settings["user_jwt"]["secret"]
	if settings["app"]["secret_key"] != "existing-app-key" ||
		settings["database"]["driver"] != "postgres" ||
		settings["bootstrap"]["web_setup"] != true || admin == user ||
		len(admin.(string)) != 64 || len(user.(string)) != 64 {
		t.Fatal("managed settings were not initialized correctly")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected private file, stat error %v", err)
	}
	t.Setenv("APP_SECRET_KEY", "different-key")
	if err := PrepareManagedFile(path); err != nil {
		t.Fatal(err)
	}
	next, err := os.ReadFile(path)
	if err != nil || string(first) != string(next) {
		t.Fatal("existing configuration was modified")
	}
	t.Setenv("DJ_REQUIRE_CONFIG", "true")
	if err := PrepareManagedFile(path + ".missing"); !os.IsNotExist(err) {
		t.Fatalf("expected a missing-file error, got %v", err)
	}
}
