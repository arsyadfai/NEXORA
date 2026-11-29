package config

import (
	"strings"
	"testing"
)

func clearDBEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"NEXORA_DB_HOST", "NEXORA_DB_PORT", "NEXORA_DB_USER", "NEXORA_DB_PASSWORD", "NEXORA_DB_NAME", "NEXORA_DB_MAX_OPEN_CONNS", "NEXORA_DB_MAX_IDLE_CONNS"} {
		t.Setenv(key, "")
	}
}

func TestLoadDatabaseDefaultsAndPasswordRequirement(t *testing.T) {
	clearDBEnv(t)
	cfg := defaults()
	if cfg.DBHost != "127.0.0.1" || cfg.DBPort != 3306 || cfg.DBUser != "nexora_app" || cfg.DBName != "nexora_dev" || cfg.DBMaxOpenConns != 10 || cfg.DBMaxIdleConns != 5 {
		t.Fatalf("unexpected database defaults: %+v", cfg)
	}
	if _, err := Load(); err == nil {
		t.Fatal("expected missing database password to fail")
	}
}

func TestLoadRejectsInvalidDatabaseLimits(t *testing.T) {
	for _, tc := range []struct{ name, key, value string }{
		{"port", "NEXORA_DB_PORT", "0"},
		{"open", "NEXORA_DB_MAX_OPEN_CONNS", "0"},
		{"idle", "NEXORA_DB_MAX_IDLE_CONNS", "-1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearDBEnv(t)
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil {
				t.Fatal("expected invalid configuration to fail")
			}
		})
	}
	clearDBEnv(t)
	t.Setenv("NEXORA_DB_MAX_OPEN_CONNS", "21")
	t.Setenv("NEXORA_DB_PASSWORD", "placeholder")
	if _, err := Load(); err == nil {
		t.Fatal("expected excessive open connection limit to fail")
	}
	clearDBEnv(t)
	t.Setenv("NEXORA_DB_MAX_OPEN_CONNS", "2")
	t.Setenv("NEXORA_DB_MAX_IDLE_CONNS", "3")
	t.Setenv("NEXORA_DB_PASSWORD", "placeholder")
	if _, err := Load(); err == nil {
		t.Fatal("expected idle greater than open to fail")
	}
}

func TestLoadRejectsWhitespaceDatabaseValuesWithoutEchoingPassword(t *testing.T) {
	for _, key := range []string{"NEXORA_DB_HOST", "NEXORA_DB_USER", "NEXORA_DB_NAME", "NEXORA_DB_PASSWORD"} {
		t.Run(key, func(t *testing.T) {
			clearDBEnv(t)
			t.Setenv("NEXORA_DB_PASSWORD", "secret-placeholder")
			t.Setenv(key, " \t\n ")
			_, err := Load()
			if err == nil {
				t.Fatal("expected whitespace value to fail")
			}
			if strings.Contains(err.Error(), "secret-placeholder") {
				t.Fatal("error exposed password")
			}
		})
	}
}

func TestLoadPreservesValidPassword(t *testing.T) {
	clearDBEnv(t)
	const password = "  valid placeholder  "
	t.Setenv("NEXORA_DB_PASSWORD", password)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBPassword != password {
		t.Fatal("valid password was modified")
	}
}
