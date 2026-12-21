package orm

import (
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
)

func TestSettingsDrivePostgresOptions(t *testing.T) {
	cfg := postgresConfig("default", conf.Database{
		Engine:   conf.EnginePostgres,
		Host:     "db.internal",
		Port:     5433,
		User:     "app",
		Password: "secret",
		Name:     "appdb",
		Options: map[string]string{
			"sslmode":          "disable",
			"application_name": "web",
			"connect_timeout":  "5",
			"search_path":      "public,app",
		},
		MaxOpenConns: 20,
		MaxIdleConns: 8,
	})
	if cfg.SSLMode != "disable" || cfg.ApplicationName != "web" ||
		cfg.MaxOpenConns != 20 || cfg.MaxIdleConns != 8 {
		t.Fatalf("postgres config = %+v", cfg)
	}
	if cfg.Options["search_path"] != "public,app" {
		t.Fatalf("startup options = %v", cfg.Options)
	}
	for _, key := range []string{"sslmode", "application_name", "connect_timeout"} {
		if _, exists := cfg.Options[key]; exists {
			t.Fatalf("%s leaked into PostgreSQL startup options: %v", key, cfg.Options)
		}
	}
}

func TestSettingsDriveMySQLOptions(t *testing.T) {
	cfg := mysqlConfig(conf.Database{
		Engine:   conf.EngineMySQL,
		Host:     "mysql.internal",
		Port:     3307,
		User:     "app",
		Password: "secret",
		Name:     "appdb",
		Options: map[string]string{
			"charset":    "utf8mb4",
			"tls":        "verify-full",
			"servername": "mysql.internal",
		},
	})
	if cfg.Host != "mysql.internal" || cfg.Port != 3307 || cfg.Charset != "utf8mb4" ||
		cfg.TLSMode != "verify-full" || cfg.ServerName != "mysql.internal" {
		t.Fatalf("mysql config = %+v", cfg)
	}
}
