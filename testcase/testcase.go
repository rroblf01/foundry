// Package testcase provides Django-style test environments: an isolated
// database per test, automatic schema creation from registered models,
// fixture loading and transaction rollback helpers.
package testcase

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"net/url"

	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/fixtures"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

// Environment is an isolated database prepared for one test.
type Environment struct {
	// DB is the connection used by the test.
	DB db.DB
	// Ctx carries the environment context. Use it for every ORM call.
	Ctx context.Context
	// Schema is the PostgreSQL schema used by the environment, when any.
	Schema string
	// MySQLDatabase is the temporary database used by the environment.
	MySQLDatabase string

	sqlitePath string
	cleanup    func()
}

// Option customizes New.
type Option func(*settings)

type settings struct {
	postgresDSN     string
	requirePostgres bool
	mysqlDSN        string
	mysqlAdminDSN   string
	requireMySQL    bool
	sqlitePath      string
	models          []orm.SchemaModel
	migrations      []*migrations.Migration
	skipSchema      bool
}

// WithPostgres runs the test against dsn in a fresh PostgreSQL schema. The
// schema is dropped when the test finishes.
func WithPostgres(dsn string) Option {
	return func(o *settings) {
		o.postgresDSN = dsn
		o.requirePostgres = true
	}
}

// WithPostgresFromEnv uses TEST_DATABASE_URL when it is set and otherwise
// falls back to SQLite. Set TEST_REQUIRE_POSTGRES=1 to fail instead.
func WithPostgresFromEnv() Option {
	return func(o *settings) {
		if dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL")); dsn != "" {
			o.postgresDSN = dsn
			o.requirePostgres = true
			return
		}
		o.requirePostgres = os.Getenv("TEST_REQUIRE_POSTGRES") == "1"
	}
}

// WithMySQL runs the test in a temporary MySQL/MariaDB database. The DSN user
// must be able to create and drop databases unless WithMySQLAdmin supplies a
// separate administrative DSN.
func WithMySQL(dsn string) Option {
	return func(o *settings) {
		o.mysqlDSN = dsn
		o.requireMySQL = true
	}
}

// WithMySQLAdmin sets the administrative DSN used to create and drop the
// temporary test database. It defaults to the WithMySQL DSN.
func WithMySQLAdmin(dsn string) Option {
	return func(o *settings) { o.mysqlAdminDSN = dsn }
}

// WithMySQLFromEnv uses TEST_MYSQL_URL when set, with TEST_MYSQL_ADMIN_URL as
// the optional administrative DSN. Set TEST_REQUIRE_MYSQL=1 to fail instead of
// falling back to SQLite.
func WithMySQLFromEnv() Option {
	return func(o *settings) {
		if dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_URL")); dsn != "" {
			o.mysqlDSN = dsn
			o.mysqlAdminDSN = strings.TrimSpace(os.Getenv("TEST_MYSQL_ADMIN_URL"))
			o.requireMySQL = true
			return
		}
		o.requireMySQL = os.Getenv("TEST_REQUIRE_MYSQL") == "1"
	}
}

// WithSQLite stores the database in path instead of a temporary directory.
func WithSQLite(path string) Option {
	return func(o *settings) { o.sqlitePath = path }
}

// WithModels limits schema creation to the given models. The default is every
// model registered in the process.
func WithModels(models ...orm.SchemaModel) Option {
	return func(o *settings) { o.models = append([]orm.SchemaModel(nil), models...) }
}

// WithMigrations applies explicit migrations instead of auto-detecting the
// schema from registered models.
func WithMigrations(all ...*migrations.Migration) Option {
	return func(o *settings) { o.migrations = append([]*migrations.Migration(nil), all...) }
}

// WithoutSchema skips schema creation entirely.
func WithoutSchema() Option {
	return func(o *settings) { o.skipSchema = true }
}

// New opens an isolated database, creates the registered schema and installs
// it as the process default. Everything is undone when the test finishes.
func New(t testing.TB, options ...Option) *Environment {
	t.Helper()
	config := settings{}
	for _, option := range options {
		if option != nil {
			option(&config)
		}
	}

	ctx := context.Background()
	environment := &Environment{Ctx: ctx}
	if config.postgresDSN != "" && config.mysqlDSN != "" {
		t.Fatal("testcase: WithPostgres and WithMySQL are mutually exclusive")
	}
	switch {
	case config.mysqlDSN != "":
		openMySQL(t, environment, config)
	case config.postgresDSN != "":
		openPostgres(t, environment, config)
	default:
		if config.requirePostgres {
			t.Fatal("testcase: PostgreSQL is required but no DSN was provided")
		}
		if config.requireMySQL {
			t.Fatal("testcase: MySQL is required but no DSN was provided")
		}
		openSQLite(t, environment, config)
	}

	environment.Ctx = orm.WithDatabase(environment.Ctx, environment.DB)
	previous := orm.SetDatabase(environment.DB)
	baseCleanup := environment.cleanup
	environment.cleanup = func() {
		previous()
		if baseCleanup != nil {
			baseCleanup()
		}
	}
	t.Cleanup(func() {
		if environment.cleanup != nil {
			environment.cleanup()
		}
	})

	if !config.skipSchema {
		environment.sync(t, config)
	}
	return environment
}

// Setup is an alias for New.
func Setup(t testing.TB, options ...Option) *Environment { return New(t, options...) }

func openSQLite(t testing.TB, environment *Environment, config settings) {
	t.Helper()
	path := config.sqlitePath
	if path == "" {
		path = filepath.Join(t.TempDir(), "foundry_test.db")
	}
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatalf("testcase: open sqlite: %v", err)
	}
	environment.DB = connection
	environment.sqlitePath = path
	environment.cleanup = func() { _ = connection.Close() }
}

func openMySQL(t testing.TB, environment *Environment, config settings) {
	t.Helper()
	adminDSN := config.mysqlAdminDSN
	if strings.TrimSpace(adminDSN) == "" {
		adminDSN = config.mysqlDSN
	}
	admin, err := mysql.OpenDSN(environment.Ctx, adminDSN)
	if err != nil {
		t.Fatalf("testcase: open MySQL admin connection: %v", err)
	}
	database := "foundry_test_" + randomSuffix()
	if _, err := admin.Exec(environment.Ctx, "CREATE DATABASE "+quoteMySQLIdent(database)+" CHARACTER SET utf8mb4"); err != nil {
		_ = admin.Close()
		t.Fatalf("testcase: create MySQL database (user needs CREATE/DROP privileges): %v", err)
	}
	parsed, err := url.Parse(adminDSN)
	if err != nil {
		_, _ = admin.Exec(environment.Ctx, "DROP DATABASE "+quoteMySQLIdent(database))
		_ = admin.Close()
		t.Fatalf("testcase: parse MySQL DSN: %v", err)
	}
	parsed.Path = "/" + database
	connection, err := mysql.OpenDSN(environment.Ctx, parsed.String())
	if err != nil {
		_, _ = admin.Exec(environment.Ctx, "DROP DATABASE "+quoteMySQLIdent(database))
		_ = admin.Close()
		t.Fatalf("testcase: open MySQL test database: %v", err)
	}
	environment.DB = connection
	environment.MySQLDatabase = database
	environment.cleanup = func() {
		_ = connection.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+quoteMySQLIdent(database))
		_ = admin.Close()
	}
}

func quoteMySQLIdent(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func openPostgres(t testing.TB, environment *Environment, config settings) {
	t.Helper()
	cfg, err := postgres.ParseDSN(config.postgresDSN)
	if err != nil {
		t.Fatalf("testcase: parse PostgreSQL DSN: %v", err)
	}
	admin, err := postgres.Open(environment.Ctx, cfg)
	if err != nil {
		t.Fatalf("testcase: open PostgreSQL: %v", err)
	}
	schema := "foundry_test_" + randomSuffix()
	if _, err := admin.Exec(environment.Ctx, "CREATE SCHEMA "+quoteIdent(schema)); err != nil {
		_ = admin.Close()
		t.Fatalf("testcase: create schema: %v", err)
	}
	if cfg.Options == nil {
		cfg.Options = make(map[string]string)
	}
	cfg.Options["search_path"] = schema
	connection, err := postgres.Open(environment.Ctx, cfg)
	if err != nil {
		_, _ = admin.Exec(environment.Ctx, "DROP SCHEMA "+quoteIdent(schema)+" CASCADE")
		_ = admin.Close()
		t.Fatalf("testcase: open PostgreSQL schema: %v", err)
	}
	environment.DB = connection
	environment.Schema = schema
	environment.cleanup = func() {
		_ = connection.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+quoteIdent(schema)+" CASCADE")
		_ = admin.Close()
	}
}

func (e *Environment) sync(t testing.TB, config settings) {
	t.Helper()
	if len(config.migrations) > 0 {
		if _, err := migrations.Apply(e.Ctx, e.DB, config.migrations); err != nil {
			t.Fatalf("testcase: apply migrations: %v", err)
		}
		return
	}
	models := config.models
	if models == nil {
		models = orm.Schema()
	}
	models = filterInternal(models)
	if len(models) == 0 {
		if err := migrations.RunPrerequisites(e.Ctx, e.DB); err != nil {
			t.Fatalf("testcase: prerequisites: %v", err)
		}
		return
	}
	operations := migrations.Detect(models, migrations.NewState())
	if len(operations) == 0 {
		return
	}
	migration := &migrations.Migration{
		App: "testcase", Name: "0001_initial", Operations: operations,
	}
	if _, err := migrations.Apply(e.Ctx, e.DB, []*migrations.Migration{migration}); err != nil {
		t.Fatalf("testcase: create schema: %v", err)
	}
}

// LoadFixtures reads and loads JSON fixtures. Natural keys and many-to-many
// relations behave like the `loaddata` command.
func (e *Environment) LoadFixtures(t testing.TB, paths ...string) {
	t.Helper()
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("testcase: read fixture %s: %v", path, err)
		}
		e.LoadFixtureData(t, data)
	}
}

// LoadFixtureData loads a single JSON fixture document.
func (e *Environment) LoadFixtureData(t testing.TB, data []byte) {
	t.Helper()
	if err := fixtures.Load(e.Ctx, data); err != nil {
		t.Fatalf("testcase: load fixture: %v", err)
	}
}

// Transaction runs fn inside a database transaction and rolls it back when fn
// returns. ORM calls must use the context passed to fn. This mirrors Django's
// TestCase isolation without requiring a reset between assertions.
func (e *Environment) Transaction(t testing.TB, fn func(ctx context.Context)) {
	t.Helper()
	tx, err := e.DB.Begin(e.Ctx)
	if err != nil {
		t.Fatalf("testcase: begin transaction: %v", err)
	}
	ctx := orm.WithTx(e.Ctx, tx)
	defer func() {
		if recovered := recover(); recovered != nil {
			_ = tx.Rollback(context.Background())
			panic(recovered)
		}
		if err := tx.Rollback(context.Background()); err != nil {
			t.Errorf("testcase: rollback: %v", err)
		}
	}()
	fn(ctx)
}

func filterInternal(models []orm.SchemaModel) []orm.SchemaModel {
	managed := make(map[string]bool)
	for _, table := range migrations.PrerequisiteTables() {
		managed[table] = true
	}
	filtered := make([]orm.SchemaModel, 0, len(models))
	for _, model := range models {
		switch model.Table {
		case "foundry_migrations":
			// The executor creates and owns its recorder table.
			continue
		}
		if managed[model.Table] {
			// Migration prerequisites create and own these tables.
			continue
		}
		filtered = append(filtered, model)
	}
	return filtered
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func randomSuffix() string {
	var raw [6]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("%d", os.Getpid())
	}
	return hex.EncodeToString(raw[:])
}
