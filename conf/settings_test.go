package conf

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/apps"
	"github.com/rroblf01/foundry/v3/errs"
)

const testApp = "example.com/blog"

func baseSettings() Settings {
	return Settings{
		SecretKey:     "0123456789abcdef0123456789abcdef",
		Debug:         true,
		InstalledApps: []string{testApp},
		Databases: map[string]Database{
			"default": {Engine: "postgres", Name: "blog", User: "blog"},
		},
	}
}

func registerApp(t *testing.T) {
	t.Helper()
	apps.Reset()
	if err := apps.Register(apps.Config{Name: testApp}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(apps.Reset)
}

func TestNormalizePostgresDefaults(t *testing.T) {
	registerApp(t)
	s := baseSettings()
	if err := s.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}

	db := s.Databases["default"]
	if db.Engine != EnginePostgres {
		t.Errorf("Engine = %q, want %q", db.Engine, EnginePostgres)
	}
	if db.Host != "127.0.0.1" {
		t.Errorf("Host = %q, want 127.0.0.1", db.Host)
	}
	if db.Port != DefaultPostgresPort {
		t.Errorf("Port = %d, want %d", db.Port, DefaultPostgresPort)
	}
	if db.MaxOpenConns != 10 || db.MaxIdleConns != 5 {
		t.Errorf("pool = %d/%d, want 10/5", db.MaxOpenConns, db.MaxIdleConns)
	}
	if s.TimeZone != "UTC" {
		t.Errorf("TimeZone = %q, want UTC", s.TimeZone)
	}
	if s.StaticURL != "/static/" {
		t.Errorf("StaticURL = %q, want /static/", s.StaticURL)
	}
	if s.StaticRoot != "staticfiles" {
		t.Errorf("StaticRoot = %q, want staticfiles", s.StaticRoot)
	}
	if s.DefaultAutoField != "BigAutoField" {
		t.Errorf("DefaultAutoField = %q, want BigAutoField", s.DefaultAutoField)
	}
	if s.LanguageCode != "en-us" {
		t.Errorf("LanguageCode = %q, want en-us", s.LanguageCode)
	}
	if len(s.AllowedHosts) == 0 {
		t.Error("AllowedHosts should default to localhost in debug mode")
	}
}

func TestNormalizeEngineAliases(t *testing.T) {
	registerApp(t)
	s := baseSettings()
	db := s.Databases["default"]
	db.Engine = "postgresql"
	s.Databases["default"] = db
	if err := s.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if got := s.Databases["default"].Engine; got != EnginePostgres {
		t.Errorf("Engine = %q, want %q", got, EnginePostgres)
	}
}

func TestNormalizeSQLiteUsesNameAsPath(t *testing.T) {
	registerApp(t)
	s := baseSettings()
	s.Databases["default"] = Database{Engine: "sqlite3", Name: "db.sqlite3"}
	if err := s.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	db := s.Databases["default"]
	if db.Engine != EngineSQLite {
		t.Errorf("Engine = %q, want %q", db.Engine, EngineSQLite)
	}
	if db.Path != "db.sqlite3" {
		t.Errorf("Path = %q, want db.sqlite3", db.Path)
	}
}

func TestNormalizeErrors(t *testing.T) {
	registerApp(t)

	tests := []struct {
		name    string
		mutate  func(*Settings)
		wantMsg string
	}{
		{
			name:    "missing secret key",
			mutate:  func(s *Settings) { s.SecretKey = "" },
			wantMsg: "SecretKey is required",
		},
		{
			name: "short secret in production",
			mutate: func(s *Settings) {
				s.Debug = false
				s.SecretKey = "short"
			},
			wantMsg: "at least 32 characters",
		},
		{
			name:    "no databases",
			mutate:  func(s *Settings) { s.Databases = nil },
			wantMsg: "at least one database",
		},
		{
			name: "no default database",
			mutate: func(s *Settings) {
				s.Databases = map[string]Database{
					"replica": {Engine: "sqlite", Path: ":memory:"},
				}
			},
			wantMsg: `"default"`,
		},
		{
			name: "unknown engine",
			mutate: func(s *Settings) {
				s.Databases["default"] = Database{Engine: "oracle", Name: "x", User: "x"}
			},
			wantMsg: "unsupported database engine",
		},
		{
			name: "empty engine",
			mutate: func(s *Settings) {
				s.Databases["default"] = Database{Name: "x", User: "x"}
			},
			wantMsg: "engine is required",
		},
		{
			name: "postgres without name",
			mutate: func(s *Settings) {
				s.Databases["default"] = Database{Engine: "postgres", User: "blog"}
			},
			wantMsg: "require a Name",
		},
		{
			name: "postgres without user",
			mutate: func(s *Settings) {
				s.Databases["default"] = Database{Engine: "postgres", Name: "blog"}
			},
			wantMsg: "require a User",
		},
		{
			name: "postgres bad port",
			mutate: func(s *Settings) {
				s.Databases["default"] = Database{Engine: "postgres", Name: "blog", User: "blog", Port: 70000}
			},
			wantMsg: "out of range",
		},
		{
			name: "sqlite without path",
			mutate: func(s *Settings) {
				s.Databases["default"] = Database{Engine: "sqlite"}
			},
			wantMsg: "require a Path",
		},
		{
			name:    "nil middleware",
			mutate:  func(s *Settings) { s.Middleware = []Middleware{nil} },
			wantMsg: "Middleware[0] is nil",
		},
		{
			name:    "invalid time zone",
			mutate:  func(s *Settings) { s.TimeZone = "Mars/Olympus" },
			wantMsg: "invalid TimeZone",
		},
		{
			name:    "unregistered app",
			mutate:  func(s *Settings) { s.InstalledApps = []string{"example.com/missing"} },
			wantMsg: "not registered",
		},
		{
			name:    "duplicate app",
			mutate:  func(s *Settings) { s.InstalledApps = []string{testApp, testApp} },
			wantMsg: "more than once",
		},
		{
			name:    "empty app entry",
			mutate:  func(s *Settings) { s.InstalledApps = []string{" "} },
			wantMsg: "is empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := baseSettings()
			tt.mutate(&s)
			err := s.Normalize()
			if err == nil {
				t.Fatal("expected an error")
			}
			if !errors.Is(err, errs.ErrImproperlyConfigured) {
				t.Fatalf("expected ErrImproperlyConfigured, got %v", err)
			}
			if !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantMsg)
			}
		})
	}
}

func TestConfigureAndGet(t *testing.T) {
	registerApp(t)
	Reset()
	t.Cleanup(Reset)

	if Configured() {
		t.Fatal("Configured() = true before Configure")
	}
	if err := Configure(baseSettings()); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if !Configured() {
		t.Fatal("Configured() = false after Configure")
	}
	s := Get()
	if got := s.Databases["default"].Port; got != DefaultPostgresPort {
		t.Errorf("Port = %d, want %d", got, DefaultPostgresPort)
	}
}

func TestGetPanicsWhenNotConfigured(t *testing.T) {
	Reset()
	defer func() {
		if recover() == nil {
			t.Fatal("Get() did not panic")
		}
	}()
	Get()
}

func TestConfigureRejectsInvalidSettings(t *testing.T) {
	Reset()
	t.Cleanup(Reset)

	err := Configure(Settings{})
	if !errors.Is(err, errs.ErrImproperlyConfigured) {
		t.Fatalf("expected ErrImproperlyConfigured, got %v", err)
	}
	if Configured() {
		t.Fatal("invalid settings were installed")
	}
}

func TestMiddlewareFunc(t *testing.T) {
	called := false
	mw := MiddlewareFunc(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			next.ServeHTTP(w, r)
		})
	})
	handler := mw.Process(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if !called {
		t.Fatal("middleware did not call the next handler")
	}
}

func TestNormalizeAuthenticationBackends(t *testing.T) {
	registerApp(t)
	settings := baseSettings()
	settings.AuthenticationBackends = []string{"foundry.auth.ModelBackend", "app.TokenBackend"}
	if err := settings.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if len(settings.AuthenticationBackends) != 2 {
		t.Fatalf("backends = %v", settings.AuthenticationBackends)
	}

	invalid := baseSettings()
	invalid.AuthenticationBackends = []string{" "}
	if err := invalid.Normalize(); err == nil || !strings.Contains(err.Error(), "AuthenticationBackends[0]") {
		t.Fatalf("empty backend error = %v", err)
	}
}

func TestNormalizeMySQLDefaults(t *testing.T) {
	registerApp(t)
	s := baseSettings()
	s.Databases["default"] = Database{Engine: "mariadb", Name: "app", User: "foundry"}
	if err := s.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	db := s.Databases["default"]
	if db.Engine != EngineMySQL {
		t.Errorf("Engine = %q, want %q", db.Engine, EngineMySQL)
	}
	if db.Host != "127.0.0.1" || db.Port != DefaultMySQLPort {
		t.Errorf("address = %s:%d", db.Host, db.Port)
	}
	if db.MaxOpenConns != 10 || db.MaxIdleConns != 5 {
		t.Errorf("pool = %d/%d", db.MaxOpenConns, db.MaxIdleConns)
	}
	s = baseSettings()
	s.Databases["default"] = Database{Engine: EngineMySQL, Name: "app"}
	if err := s.Normalize(); err == nil {
		t.Fatal("mysql database without user accepted")
	}
}

func TestNormalizePostgresDSN(t *testing.T) {
	registerApp(t)
	s := baseSettings()
	s.Databases["default"] = Database{DSN: "postgres://app:secret@db.example.com:6543/appdb?sslmode=require&application_name=web"}
	if err := s.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	db := s.Databases["default"]
	if db.Engine != EnginePostgres || db.Host != "db.example.com" || db.Port != 6543 ||
		db.User != "app" || db.Password != "secret" || db.Name != "appdb" {
		t.Fatalf("DSN fields = %+v", db)
	}
	if db.Options["sslmode"] != "require" || db.Options["application_name"] != "web" {
		t.Fatalf("DSN options = %v", db.Options)
	}
}

func TestNormalizeMySQLDSNAndExplicitOverrides(t *testing.T) {
	registerApp(t)
	s := baseSettings()
	s.Databases["default"] = Database{
		Engine: "mariadb",
		DSN:    "mysql://app:secret@127.0.0.1:3307/appdb?tls=require&charset=utf8mb4",
		Name:   "override",
	}
	if err := s.Normalize(); err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	db := s.Databases["default"]
	if db.Engine != EngineMySQL || db.Port != 3307 || db.Name != "override" ||
		db.User != "app" || db.Options["tls"] != "require" || db.Options["charset"] != "utf8mb4" {
		t.Fatalf("DSN fields = %+v", db)
	}
}

func TestNormalizeDSNErrors(t *testing.T) {
	registerApp(t)
	for _, dsn := range []string{
		"oracle://user:pass@host/db",
		"postgres://user:pass@host:bad/db",
	} {
		s := baseSettings()
		s.Databases["default"] = Database{DSN: dsn}
		if err := s.Normalize(); err == nil {
			t.Fatalf("invalid DSN %q accepted", dsn)
		}
	}
	s := baseSettings()
	s.Databases["default"] = Database{Engine: EngineMySQL, DSN: "postgres://user:pass@host/db"}
	if err := s.Normalize(); err == nil {
		t.Fatal("mismatched engine and DSN scheme accepted")
	}
}
