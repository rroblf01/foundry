package postgres

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestConfigNormalizeAndDialect(t *testing.T) {
	cfg := Config{User: "u", Database: "d", MaxOpenConns: 2, MaxIdleConns: 9, StatementCacheSize: -3}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != 5432 || cfg.SSLMode != "prefer" || cfg.ApplicationName != "foundry" {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.MaxIdleConns != 2 || cfg.StatementCacheSize != -1 || cfg.ConnectTimeout != 5*time.Second {
		t.Fatalf("pool normalization = %+v", cfg)
	}
	for _, invalid := range []Config{
		{User: "", Database: "d"},
		{User: "u", Database: ""},
		{User: "u", Database: "d", SSLMode: "bogus"},
		{User: "u", Database: "d", Port: 65536},
	} {
		if err := invalid.Normalize(); err == nil {
			t.Errorf("Normalize(%+v) succeeded", invalid)
		}
	}
	d := dialect{}
	if d.Name() != "postgres" || d.Placeholder(3) != "$3" || !d.SupportsReturning() ||
		d.LikeOperator(true) != "ILIKE" || d.LikeOperator(false) != "LIKE" || d.QuoteIdent(`a"b`) != `"a""b"` {
		t.Fatal("dialect methods mismatch")
	}
	if cfg.address() != "127.0.0.1:5432" {
		t.Fatalf("address = %q", cfg.address())
	}
}

func TestParseDSNQueryParameters(t *testing.T) {
	dsn := "postgresql://bob@localhost/app?host=db.internal&port=6543&user=alice&password=secret&dbname=other&sslmode=require&application_name=svc&connect_timeout=9&pool_max_conns=6&statement_cache_size=0&pool_max_idle=3&search_path=tenant"
	cfg, err := ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "db.internal" || cfg.Port != 6543 || cfg.User != "alice" || cfg.Password != "secret" || cfg.Database != "other" {
		t.Fatalf("config = %+v", cfg)
	}
	if cfg.SSLMode != "require" || cfg.ApplicationName != "svc" || cfg.ConnectTimeout != 9*time.Second {
		t.Fatalf("config = %+v", cfg)
	}
	if cfg.MaxOpenConns != 6 || cfg.MaxIdleConns != 3 || cfg.StatementCacheSize != -1 {
		t.Fatalf("pool config = %+v", cfg)
	}
	if cfg.Options["search_path"] != "tenant" {
		t.Fatalf("options = %v", cfg.Options)
	}

	keyword, err := ParseDSN(`host=localhost port=5432 user=u password='a\'b c' database=d sslmode=disable custom=value`)
	if err != nil {
		t.Fatal(err)
	}
	if keyword.Password != "a'b c" || keyword.Database != "d" || keyword.Options["custom"] != "value" {
		t.Fatalf("keyword config = %+v", keyword)
	}
	for _, bad := range []string{
		"postgres://bob@localhost/app?port=bad",
		"postgres://bob@localhost/app?connect_timeout=bad",
		"postgres://bob@localhost/app?pool_max_conns=bad",
		"postgres://bob@localhost/app?pool_max_conns=0",
		"postgres://bob@localhost/app?statement_cache_size=-1",
		"postgres://bob@localhost/app?statement_cache_size=bad",
		"postgres://bob@localhost/app?pool_max_idle=-1",
		"postgres://bob@localhost/app?pool_max_idle=bad",
		"host=localhost",
		"host=localhost user=u dbname='unterminated",
	} {
		if _, err := ParseDSN(bad); err == nil {
			t.Errorf("ParseDSN(%q) succeeded", bad)
		} else if !strings.Contains(err.Error(), "postgres:") {
			t.Errorf("ParseDSN(%q) error = %v", bad, err)
		}
	}
}

func TestNotifyValidationAndCancelErrors(t *testing.T) {
	pool := &Pool{cfg: Config{Host: "127.0.0.1", Port: 1, ConnectTimeout: time.Millisecond}}
	if err := pool.Notify(context.Background(), " ", "x"); err == nil {
		t.Fatal("empty NOTIFY channel accepted")
	}
	if _, err := pool.Listen(context.Background(), "", func(string) {}); err == nil {
		t.Fatal("empty LISTEN channel accepted")
	}
	if _, err := pool.Listen(context.Background(), "channel", nil); err == nil {
		t.Fatal("nil LISTEN handler accepted")
	}
	if err := pool.Cancel(context.Background(), 1, 2); err == nil {
		t.Fatal("cancel against closed port succeeded")
	}
	if quoteNotifyChannel(`a"b`) != `"a""b"` {
		t.Fatal("quoteNotifyChannel mismatch")
	}
	for _, body := range [][]byte{nil, []byte{0, 0}, []byte{0, 0, 0, 0, 'c', 'h', 0, 'p'}} {
		if payload, ok := parseNotification(body); ok || payload != "" {
			t.Errorf("parseNotification(%x) = %q, %v", body, payload, ok)
		}
	}
	valid := []byte{0, 0, 0, 0, 'c', 'h', 0, 'p', 'a', 'y', 0}
	if payload, ok := parseNotification(valid); !ok || payload != "pay" {
		t.Fatalf("parseNotification(valid) = %q, %v", payload, ok)
	}
}
