package config

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaults(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.App.Port != 8080 {
		t.Errorf("port = %d, want 8080", cfg.App.Port)
	}
	if cfg.Database.Driver != "sqlite" {
		t.Errorf("driver = %q, want sqlite", cfg.Database.Driver)
	}
	if cfg.Database.DSN != defaultSQLiteDSN {
		t.Errorf("dsn = %q, want %q", cfg.Database.DSN, defaultSQLiteDSN)
	}
	if cfg.Worker.MaxConcurrent != 1 {
		t.Errorf("max_concurrent = %d, want 1", cfg.Worker.MaxConcurrent)
	}
	if cfg.Worker.DefaultCheckInterval != 6*time.Hour {
		t.Errorf("default_check_interval = %v, want 6h", cfg.Worker.DefaultCheckInterval)
	}
	if cfg.Auth.SessionTTL != 168*time.Hour {
		t.Errorf("session_ttl = %v, want 168h", cfg.Auth.SessionTTL)
	}
	if cfg.Auth.OpenRegistration {
		t.Error("open_registration should default to false")
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv("TUBARR_APP_PORT", "9999")
	t.Setenv("TUBARR_DATABASE_DRIVER", "postgres")
	t.Setenv("TUBARR_DATABASE_DSN", "postgres://user@host/db")
	t.Setenv("TUBARR_WORKER_MAX_CONCURRENT", "4")
	t.Setenv("TUBARR_WORKER_DEFAULT_CHECK_INTERVAL", "90m")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.App.Port != 9999 {
		t.Errorf("port = %d, want 9999", cfg.App.Port)
	}
	if cfg.Database.Driver != "postgres" {
		t.Errorf("driver = %q, want postgres", cfg.Database.Driver)
	}
	if cfg.Database.DSN != "postgres://user@host/db" {
		t.Errorf("dsn = %q", cfg.Database.DSN)
	}
	if cfg.Worker.MaxConcurrent != 4 {
		t.Errorf("max_concurrent = %d, want 4", cfg.Worker.MaxConcurrent)
	}
	if cfg.Worker.DefaultCheckInterval != 90*time.Minute {
		t.Errorf("default_check_interval = %v, want 90m", cfg.Worker.DefaultCheckInterval)
	}
}

func TestInvalidDriver(t *testing.T) {
	t.Setenv("TUBARR_DATABASE_DRIVER", "mysql")
	if _, err := Load(""); err == nil {
		t.Fatal("expected error for unknown driver")
	}
}

func TestPostgresRequiresDSN(t *testing.T) {
	t.Setenv("TUBARR_DATABASE_DRIVER", "postgres")
	t.Setenv("TUBARR_DATABASE_DSN", "")
	if _, err := Load(""); err == nil {
		t.Fatal("expected error for postgres without dsn")
	}
}

func TestInvalidPort(t *testing.T) {
	t.Setenv("TUBARR_APP_PORT", "0")
	if _, err := Load(""); err == nil {
		t.Fatal("expected error for port 0")
	}
}

func TestSessionSecretGenerated(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Auth.SessionSecretGenerated {
		t.Error("expected generated session secret")
	}
	if len(cfg.Auth.SessionSecret) != 64 {
		t.Errorf("secret length = %d, want 64 hex chars", len(cfg.Auth.SessionSecret))
	}
	if _, err := hex.DecodeString(cfg.Auth.SessionSecret); err != nil {
		t.Errorf("secret is not hex: %v", err)
	}
}

func TestExplicitSecretNotGenerated(t *testing.T) {
	t.Setenv("TUBARR_AUTH_SESSION_SECRET", "deadbeef")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Auth.SessionSecretGenerated {
		t.Error("secret was configured; must not be marked generated")
	}
	if cfg.Auth.SessionSecret != "deadbeef" {
		t.Errorf("secret = %q", cfg.Auth.SessionSecret)
	}
}

func TestConfigFileOverridesDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := "app:\n  port: 9123\nworker:\n  max_concurrent: 3\n" +
		"auth:\n  session_ttl: 24h\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.App.Port != 9123 {
		t.Errorf("port = %d, want 9123", cfg.App.Port)
	}
	if cfg.Worker.MaxConcurrent != 3 {
		t.Errorf("max_concurrent = %d, want 3", cfg.Worker.MaxConcurrent)
	}
	if cfg.Auth.SessionTTL != 24*time.Hour {
		t.Errorf("session_ttl = %v, want 24h", cfg.Auth.SessionTTL)
	}
	// Untouched keys keep their defaults.
	if cfg.Worker.DefaultCheckInterval != 6*time.Hour {
		t.Errorf("default_check_interval = %v, want 6h",
			cfg.Worker.DefaultCheckInterval)
	}
}

func TestEnvOverridesConfigFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := "app:\n  port: 9123\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUBARR_APP_PORT", "9456")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.App.Port != 9456 {
		t.Errorf("port = %d, want 9456 (env must beat file)", cfg.App.Port)
	}
}
