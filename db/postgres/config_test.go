package postgres

import (
	"testing"
	"time"
)

func TestParseDSNURL(t *testing.T) {
	cfg, err := ParseDSN("postgres://alice:s3cret@db.example.com:6543/shop?sslmode=verify-full&connect_timeout=7&application_name=store")
	if err != nil {
		t.Fatalf("ParseDSN: %v", err)
	}
	if cfg.User != "alice" || cfg.Password != "s3cret" {
		t.Errorf("credentials = %q/%q", cfg.User, cfg.Password)
	}
	if cfg.Host != "db.example.com" || cfg.Port != 6543 {
		t.Errorf("host = %s:%d", cfg.Host, cfg.Port)
	}
	if cfg.Database != "shop" {
		t.Errorf("database = %q", cfg.Database)
	}
	if cfg.SSLMode != "verify-full" {
		t.Errorf("sslmode = %q", cfg.SSLMode)
	}
	if cfg.ConnectTimeout != 7*time.Second {
		t.Errorf("connect timeout = %v", cfg.ConnectTimeout)
	}
	if cfg.ApplicationName != "store" {
		t.Errorf("application name = %q", cfg.ApplicationName)
	}
}

func TestParseDSNDefaults(t *testing.T) {
	cfg, err := ParseDSN("postgres://bob@localhost/app")
	if err != nil {
		t.Fatalf("ParseDSN: %v", err)
	}
	if cfg.Port != 5432 || cfg.SSLMode != "prefer" {
		t.Errorf("defaults = port %d sslmode %q", cfg.Port, cfg.SSLMode)
	}
	if cfg.ConnectTimeout != 5*time.Second {
		t.Errorf("connect timeout = %v", cfg.ConnectTimeout)
	}
}

func TestParseDSNKeyword(t *testing.T) {
	cfg, err := ParseDSN(`host=127.0.0.1 port=5433 user=carol password='p a s s' dbname=analytics sslmode=disable`)
	if err != nil {
		t.Fatalf("ParseDSN: %v", err)
	}
	if cfg.User != "carol" || cfg.Password != "p a s s" {
		t.Errorf("credentials = %q/%q", cfg.User, cfg.Password)
	}
	if cfg.Port != 5433 || cfg.Database != "analytics" || cfg.SSLMode != "disable" {
		t.Errorf("config = %+v", cfg)
	}
}

func TestParseDSNOptions(t *testing.T) {
	cfg, err := ParseDSN("postgres://bob@localhost/app?search_path=tenant&pool_max_conns=4")
	if err != nil {
		t.Fatalf("ParseDSN: %v", err)
	}
	if cfg.Options["search_path"] != "tenant" {
		t.Errorf("options = %v", cfg.Options)
	}
	if cfg.MaxOpenConns != 4 {
		t.Errorf("max open conns = %d", cfg.MaxOpenConns)
	}
}

func TestParseDSNErrors(t *testing.T) {
	cases := []string{
		"",
		"postgres://localhost/app", // no user
		"postgres://bob@localhost", // no database
		"postgres://bob@localhost/app?sslmode=bogus",   // bad sslmode
		"postgres://bob@localhost:notaport/app",        // bad port
		"host=localhost user=bob dbname=app sslmode=x", // bad sslmode
	}
	for _, dsn := range cases {
		if _, err := ParseDSN(dsn); err == nil {
			t.Errorf("ParseDSN(%q) succeeded, want error", dsn)
		}
	}
}

func TestConfigNormalizeInvalidPort(t *testing.T) {
	cfg := Config{User: "u", Database: "d", Port: 70000}
	if err := cfg.Normalize(); err == nil {
		t.Fatal("Normalize accepted an out-of-range port")
	}
}
