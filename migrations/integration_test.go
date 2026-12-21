package migrations

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type migUser struct {
	orm.Model
	Name   string `foundry:"CharField,max_length=100"`
	Age    *int   `foundry:"IntegerField,null"`
	Active bool   `foundry:"BooleanField,default=true"`
}

func (migUser) Meta() orm.Meta {
	return orm.Meta{TableName: "mig_users", Ordering: []string{"id"}}
}

type migPair struct {
	orm.Model
	Code     string `foundry:"CharField,max_length=50,unique"`
	Category string `foundry:"CharField,max_length=50"`
	Kind     string `foundry:"CharField,max_length=50"`
}

func (migPair) Meta() orm.Meta {
	return orm.Meta{
		TableName:      "mig_pairs",
		UniqueTogether: [][]string{{"Category", "Kind"}},
		Indexes:        []orm.Index{{Name: "mig_pairs_code_idx", Fields: []string{"Code"}}},
	}
}

type migCustomPK struct {
	orm.Model
	Slug string `foundry:"SlugField,primary_key,max_length=50"`
	Name string `foundry:"CharField,max_length=100"`
}

func (migCustomPK) Meta() orm.Meta { return orm.Meta{TableName: "mig_custom_pks"} }

type migCompositePK struct {
	orm.Model
	Tenant string `foundry:"CharField,max_length=20"`
	Code   string `foundry:"CharField,max_length=20"`
	Name   string `foundry:"CharField,max_length=100"`
}

func (migCompositePK) Meta() orm.Meta {
	return orm.Meta{TableName: "mig_composite_pks", PrimaryKey: []string{"Tenant", "Code"}}
}

type migParent struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (migParent) Meta() orm.Meta { return orm.Meta{TableName: "mig_parents"} }

type migChild struct {
	orm.Model
	Parent orm.FK[migParent] `foundry:"ForeignKey,on_delete=CASCADE"`
	Label  string            `foundry:"CharField,max_length=100"`
}

func (migChild) Meta() orm.Meta { return orm.Meta{TableName: "mig_children"} }

func init() {
	_ = orm.TryRegister[migUser]()
	_ = orm.TryRegister[migPair]()
	_ = orm.TryRegister[migCustomPK]()
	_ = orm.TryRegister[migCompositePK]()
	_ = orm.TryRegister[migParent]()
	_ = orm.TryRegister[migChild]()
}

func schemaUser(t *testing.T) orm.SchemaModel {
	t.Helper()
	for _, model := range orm.Schema() {
		if model.Name == "migUser" {
			return model
		}
	}
	t.Fatal("migUser is not registered")
	return orm.SchemaModel{}
}

func migrationSet(t *testing.T) []*Migration {
	t.Helper()
	model := schemaUser(t)
	return []*Migration{
		{
			App:  "mig_test",
			Name: "0001_initial",
			Operations: []Operation{CreateModel{
				Name:   model.Name,
				Table:  model.Table,
				Fields: fieldsFromSchema(model),
			}},
		},
		{
			App:  "mig_test",
			Name: "0002_nickname",
			Operations: []Operation{AddField{
				Model: model.Name,
				Field: FieldDef{Name: "Nickname", Column: "nickname", Type: "CharField", SQLType: "varchar(50)", Null: true},
			}},
		},
		{
			App:  "mig_test",
			Name: "0003_rename_nickname",
			Operations: []Operation{RenameField{
				Model: model.Name, From: "Nickname", To: "Alias", NewColumn: "alias",
			}},
		},
		{
			App:  "mig_test",
			Name: "0004_rename_model",
			Operations: []Operation{RenameModel{
				From: model.Name, To: "migUserRenamed", NewTable: "mig_users_renamed",
			}},
		},
	}
}

func runMigrationScenario(t *testing.T, connection db.DB) {
	t.Helper()
	ctx := context.Background()
	app := "mig_test"
	model := schemaUser(t)
	all := migrationSet(t)

	cleanup := func() {
		_, _ = connection.Exec(ctx, `DROP TABLE IF EXISTS mig_users`)
		_, _ = connection.Exec(ctx, `DROP TABLE IF EXISTS mig_users_renamed`)
		if err := ensureRecorder(ctx, connection); err == nil {
			_, _ = connection.Exec(ctx,
				"DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), app)
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	applied, err := Apply(ctx, connection, all[:1])
	if err != nil {
		t.Fatalf("Apply initial: %v", err)
	}
	if len(applied) != 1 || applied[0] != app+".0001_initial" {
		t.Fatalf("applied = %v", applied)
	}

	// The migrated table works through the ORM.
	restore := orm.SetDatabase(connection)
	user := migUser{Name: "alice", Age: ptr(30)}
	err = orm.Create(ctx, &user)
	if err == nil {
		var count int64
		count, err = orm.Objects[migUser]().Count(ctx)
		if err == nil && count != 1 {
			t.Errorf("count = %d", count)
		}
	}
	restore()
	if err != nil {
		t.Fatalf("ORM after migration: %v", err)
	}

	// Applying again is a no-op.
	if again, err := Apply(ctx, connection, all[:1]); err != nil || len(again) != 0 {
		t.Fatalf("second apply = %v, %v", again, err)
	}

	// The autodetector agrees with the replayed state.
	state, err := StateFrom(all[:1])
	if err != nil {
		t.Fatal(err)
	}
	if ops := Detect([]orm.SchemaModel{model}, state); len(ops) != 0 {
		t.Fatalf("unexpected detected changes: %v", ops)
	}

	// Later migrations run on top of the recorded ones.
	if _, err := Apply(ctx, connection, all[:2]); err != nil {
		t.Fatalf("Apply add field: %v", err)
	}
	if !columnExists(t, connection, model.Table, "nickname") {
		t.Fatal("nickname column was not added")
	}
	if _, err := Apply(ctx, connection, all[:3]); err != nil {
		t.Fatalf("Apply rename field: %v", err)
	}
	if !columnExists(t, connection, model.Table, "alias") {
		t.Fatal("alias column was not created")
	}
	if _, err := Apply(ctx, connection, all[:4]); err != nil {
		t.Fatalf("Apply rename model: %v", err)
	}
	if !tableExists(t, connection, "mig_users_renamed") {
		t.Fatal("renamed table does not exist")
	}

	// A failing migration must not be recorded.
	failing := &Migration{App: app, Name: "0005_broken", Operations: []Operation{RunSQL{SQL: "THIS IS NOT SQL"}}}
	if _, err := Apply(ctx, connection, append(append([]*Migration{}, all...), failing)); err == nil {
		t.Fatal("broken migration succeeded")
	}
	done, err := Applied(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range all {
		if !done[app+"."+migration.Name] {
			t.Errorf("migration %s was not recorded", migration.Name)
		}
	}
	if done[app+".0005_broken"] {
		t.Error("broken migration was recorded")
	}

	// Preview does not execute.
	preview, err := Preview(connection, all[0])
	if err != nil || len(preview) == 0 {
		t.Fatalf("preview = %v, %v", preview, err)
	}
}

func TestMigrationsPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	runMigrationScenario(t, pool)
}

func TestMigrationsSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migrations.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runMigrationScenario(t, connection)
}

func columnExists(t *testing.T, connection db.DB, table, column string) bool {
	t.Helper()
	if file, ok := connection.(*sqlite.DB); ok {
		columns, err := file.Columns(table)
		if err != nil {
			return false
		}
		for _, candidate := range columns {
			if candidate.Name == column {
				return true
			}
		}
		return false
	}
	rows, err := connection.Query(context.Background(),
		"SELECT * FROM "+connection.Dialect().QuoteIdent(table)+" LIMIT 0")
	if err != nil {
		t.Fatalf("column lookup: %v", err)
	}
	defer rows.Close()
	for _, candidate := range rows.Columns() {
		if candidate == column {
			return true
		}
	}
	return false
}

func tableExists(t *testing.T, connection db.DB, table string) bool {
	t.Helper()
	if file, ok := connection.(*sqlite.DB); ok {
		_, exists := file.Table(table)
		return exists
	}
	rows, err := connection.Query(context.Background(),
		"SELECT count(*) FROM "+connection.Dialect().QuoteIdent(table))
	if err != nil {
		return false
	}
	rows.Close()
	return true
}

func ptr[T any](value T) *T { return &value }

func TestMigrationUniqueTogetherSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unique_migration.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()

	schema, err := orm.SchemaFor[migPair]()
	if err != nil {
		t.Fatal(err)
	}
	migration := &Migration{
		App:  "mig_pair_test",
		Name: "0001_initial",
		Operations: []Operation{CreateModel{
			Name:           schema.Name,
			Table:          schema.Table,
			Fields:         fieldsFromSchema(schema),
			UniqueTogether: schema.UniqueTogether,
			Indexes:        indexDefs(schema.Indexes),
		}},
	}
	_, _ = connection.Exec(ctx, `DROP TABLE IF EXISTS mig_pairs`)
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), migration.App)
	t.Cleanup(func() {
		_, _ = connection.Exec(context.Background(), `DROP TABLE IF EXISTS mig_pairs`)
	})

	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	first := migPair{Code: "a", Category: "x", Kind: "y"}
	if err := orm.Create(ctx, &first); err != nil {
		t.Fatalf("create: %v", err)
	}
	duplicatePair := migPair{Code: "b", Category: "x", Kind: "y"}
	if err := orm.Create(ctx, &duplicatePair); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate pair error = %v", err)
	}
	duplicateCode := migPair{Code: "a", Category: "other", Kind: "other"}
	if err := orm.Create(ctx, &duplicateCode); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate code error = %v", err)
	}
	if err := orm.Create(ctx, &migPair{Code: "c", Category: "x", Kind: "z"}); err != nil {
		t.Fatalf("valid row: %v", err)
	}

	var indexRoot int64
	if err := connection.ScanRoot(1, func(_ int64, values []any) error {
		if len(values) >= 4 && values[0] == "index" && values[1] == "mig_pairs_code_idx" {
			indexRoot, _ = values[3].(int64)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if indexRoot < 2 {
		t.Fatalf("index was not registered in sqlite_master (root=%d)", indexRoot)
	}
}

func TestMigrationForeignKeySQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fk_migration.db")
	connection, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := orm.SetDatabase(connection)
	defer restore()
	ctx := context.Background()

	parentSchema, err := orm.SchemaFor[migParent]()
	if err != nil {
		t.Fatal(err)
	}
	childSchema, err := orm.SchemaFor[migChild]()
	if err != nil {
		t.Fatal(err)
	}
	migration := &Migration{
		App:  "mig_fk_test",
		Name: "0001_initial",
		Operations: []Operation{
			CreateModel{Name: parentSchema.Name, Table: parentSchema.Table, Fields: fieldsFromSchema(parentSchema)},
			CreateModel{Name: childSchema.Name, Table: childSchema.Table, Fields: fieldsFromSchema(childSchema)},
		},
	}
	for _, table := range []string{"mig_children", "mig_parents"} {
		_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+table)
	}
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), migration.App)
	t.Cleanup(func() {
		_, _ = connection.Exec(context.Background(), `DROP TABLE IF EXISTS mig_children`)
		_, _ = connection.Exec(context.Background(), `DROP TABLE IF EXISTS mig_parents`)
	})

	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	var childSQL string
	if err := connection.ScanRoot(1, func(_ int64, values []any) error {
		if len(values) >= 5 && values[0] == "table" && values[1] == "mig_children" {
			childSQL, _ = values[4].(string)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"REFERENCES", "mig_parents", "ON DELETE CASCADE"} {
		if !strings.Contains(childSQL, want) {
			t.Errorf("child schema missing %q: %s", want, childSQL)
		}
	}

	parent := migParent{Name: "parent"}
	if err := orm.Create(ctx, &parent); err != nil {
		t.Fatal(err)
	}
	child := migChild{Label: "child"}
	if err := child.Parent.Set(&parent); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(ctx, &child); err != nil {
		t.Fatalf("create child: %v", err)
	}

	missing := migChild{Label: "missing"}
	missing.Parent.ID = 9999
	if err := orm.Create(ctx, &missing); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("missing parent insert error = %v", err)
	}

	if err := orm.Delete(ctx, &parent); err != nil {
		t.Fatalf("delete parent: %v", err)
	}
	count, err := orm.Objects[migChild]().Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("children after cascade = %d, %v", count, err)
	}
}

func runCustomPrimaryKeyScenario(t *testing.T, connection db.DB) {
	t.Helper()
	ctx := context.Background()
	app := "mig_pk_test"
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)

	custom, err := orm.SchemaFor[migCustomPK]()
	if err != nil {
		t.Fatal(err)
	}
	composite, err := orm.SchemaFor[migCompositePK]()
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []orm.SchemaModel{custom, composite} {
		hasDefaultID := false
		for _, field := range model.Fields {
			if field.Column == "id" {
				hasDefaultID = true
			}
		}
		if hasDefaultID {
			t.Errorf("%s still exposes the automatic id column", model.Name)
		}
	}

	for _, table := range []string{composite.Table, custom.Table} {
		if _, err := connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table)); err != nil {
			t.Fatalf("drop: %v", err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{composite.Table, custom.Table} {
			_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table))
		}
	})
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+connection.Dialect().Placeholder(1), app)

	migration := &Migration{
		App:  app,
		Name: "0001_initial",
		Operations: []Operation{
			CreateModel{
				Name:       custom.Name,
				Table:      custom.Table,
				Fields:     fieldsFromSchema(custom),
				PrimaryKey: custom.PrimaryKey,
			},
			CreateModel{
				Name:       composite.Name,
				Table:      composite.Table,
				Fields:     fieldsFromSchema(composite),
				PrimaryKey: composite.PrimaryKey,
			},
		},
	}
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	extra := &Migration{
		App:  app,
		Name: "0002_extra",
		Operations: []Operation{AddField{
			Model: composite.Name,
			Field: FieldDef{Name: "Extra", Column: "extra", Type: "CharField", SQLType: "varchar(10)", Null: true},
		}},
	}
	if _, err := Apply(ctx, connection, []*Migration{migration, extra}); err != nil {
		t.Fatalf("add field: %v", err)
	}

	if file, ok := connection.(*sqlite.DB); ok {
		var customSQL, compositeSQL string
		if err := file.ScanRoot(1, func(_ int64, values []any) error {
			if len(values) >= 5 {
				switch values[1] {
				case "mig_custom_pks":
					customSQL, _ = values[4].(string)
				case "mig_composite_pks":
					compositeSQL, _ = values[4].(string)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(customSQL, `foundry:PRIMARY KEY=["slug"]`) ||
			!strings.Contains(compositeSQL, `foundry:PRIMARY KEY=["tenant","code"]`) {
			t.Fatalf("missing primary keys: %q / %q", customSQL, compositeSQL)
		}
		if strings.Contains(customSQL, "TEXT PRIMARY KEY") || strings.Contains(compositeSQL, "TEXT PRIMARY KEY") {
			t.Errorf("SQLite text primary keys must use explicit unique indexes: %q / %q", customSQL, compositeSQL)
		}
	}

	customItem := migCustomPK{Slug: "alpha", Name: "first"}
	if err := orm.Create(ctx, &customItem); err != nil {
		t.Fatalf("create custom: %v", err)
	}
	customItem.Name = "second"
	if err := orm.Save(ctx, &customItem); err != nil {
		t.Fatalf("save custom: %v", err)
	}
	loaded, err := orm.Objects[migCustomPK]().Get(ctx, "Slug", "alpha")
	if err != nil || loaded.Name != "second" {
		t.Fatalf("custom get = %+v, %v", loaded, err)
	}

	compositeItem := migCompositePK{Tenant: "acme", Code: "a1", Name: "first"}
	if err := orm.Create(ctx, &compositeItem); err != nil {
		t.Fatalf("create composite: %v", err)
	}
	compositeItem.Name = "second"
	if err := orm.Save(ctx, &compositeItem); err != nil {
		t.Fatalf("save composite: %v", err)
	}
	duplicate := migCompositePK{Tenant: "acme", Code: "a1", Name: "duplicate"}
	if err := orm.Create(ctx, &duplicate); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate composite error = %v", err)
	}
	if err := orm.Delete(ctx, &compositeItem); err != nil {
		t.Fatalf("delete composite: %v", err)
	}
	count, err := orm.Objects[migCompositePK]().Count(ctx)
	if err != nil || count != 0 {
		t.Fatalf("composite count = %d, %v", count, err)
	}
}

func TestMigrationCustomPrimaryKeysSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "pk_migration.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runCustomPrimaryKeyScenario(t, connection)
}

func TestMigrationCustomPrimaryKeysPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	runCustomPrimaryKeyScenario(t, pool)
}

func sqliteIndexExists(t *testing.T, connection db.DB, name string) bool {
	t.Helper()
	file, ok := connection.(*sqlite.DB)
	if !ok {
		return false
	}
	found := false
	if err := file.ScanRoot(1, func(_ int64, values []any) error {
		if len(values) >= 2 && values[0] == "index" && values[1] == name {
			found = true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

func execPlaceholder(connection db.DB, index int) string {
	return connection.Dialect().Placeholder(index)
}

func runAlterUniqueTogetherScenario(t *testing.T, connection db.DB, app string) {
	t.Helper()
	ctx := context.Background()
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)

	schema, err := orm.SchemaFor[migPair]()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(schema.Table)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(schema.Table))
	})
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+execPlaceholder(connection, 1), app)

	initial := &Migration{
		App:  app,
		Name: "0001_initial",
		Operations: []Operation{CreateModel{
			Name:   schema.Name,
			Table:  schema.Table,
			Fields: fieldsFromSchema(schema),
		}},
	}
	if _, err := Apply(ctx, connection, []*Migration{initial}); err != nil {
		t.Fatalf("initial: %v", err)
	}
	insert := func(code string) error {
		_, err := connection.Exec(ctx,
			"INSERT INTO "+connection.Dialect().QuoteIdent(schema.Table)+
				" (code, category, kind) VALUES ("+execPlaceholder(connection, 1)+", "+
				execPlaceholder(connection, 2)+", "+execPlaceholder(connection, 3)+")",
			code, "x", "y")
		return err
	}
	if err := insert("a"); err != nil {
		t.Fatal(err)
	}

	withUnique := &Migration{
		App:  app,
		Name: "0002_unique",
		Operations: []Operation{AlterUniqueTogether{
			Model:          schema.Name,
			UniqueTogether: [][]string{{"Category", "Kind"}},
		}},
	}
	if _, err := Apply(ctx, connection, []*Migration{initial, withUnique}); err != nil {
		t.Fatalf("add unique: %v", err)
	}
	if file, ok := connection.(*sqlite.DB); ok {
		if !sqliteIndexExists(t, file, "mig_pairs_category_kind_uniq") {
			t.Error("SQLite unique index was not created")
		}
	}
	if err := insert("b"); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("duplicate with unique_together error = %v", err)
	}

	withoutUnique := &Migration{
		App:        app,
		Name:       "0003_unique_removed",
		Operations: []Operation{AlterUniqueTogether{Model: schema.Name}},
	}
	if _, err := Apply(ctx, connection, []*Migration{initial, withUnique, withoutUnique}); err != nil {
		t.Fatalf("remove unique: %v", err)
	}
	if file, ok := connection.(*sqlite.DB); ok {
		if sqliteIndexExists(t, file, "mig_pairs_category_kind_uniq") {
			t.Error("SQLite unique index was not dropped")
		}
	}
	if err := insert("d"); err != nil {
		t.Fatalf("duplicates must be allowed after removal: %v", err)
	}
}

func TestAlterUniqueTogetherSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "alter_ut.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runAlterUniqueTogetherScenario(t, connection, "alter_ut_sqlite")
}

func TestAlterUniqueTogetherPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	runAlterUniqueTogetherScenario(t, pool, "alter_ut_pg")
}

func runAlterFieldReferenceScenario(t *testing.T, connection db.DB, app string) {
	t.Helper()
	ctx := context.Background()
	restore := orm.SetDatabase(connection)
	t.Cleanup(restore)

	parentSchema, err := orm.SchemaFor[migParent]()
	if err != nil {
		t.Fatal(err)
	}
	childSchema, err := orm.SchemaFor[migChild]()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{childSchema.Table, parentSchema.Table} {
		if _, err := connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table)); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{childSchema.Table, parentSchema.Table} {
			_, _ = connection.Exec(context.Background(), "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table))
		}
	})
	if err := ensureRecorder(ctx, connection); err != nil {
		t.Fatal(err)
	}
	_, _ = connection.Exec(ctx, "DELETE FROM foundry_migrations WHERE app = "+execPlaceholder(connection, 1), app)

	childFields := fieldsFromSchema(childSchema)
	var parentField FieldDef
	for _, field := range childFields {
		if field.Name == "Parent" {
			parentField = field
		}
	}
	if parentField.Name == "" {
		t.Fatal("migChild.Parent field not found")
	}

	initial := &Migration{
		App:  app,
		Name: "0001_initial",
		Operations: []Operation{
			CreateModel{Name: parentSchema.Name, Table: parentSchema.Table, Fields: fieldsFromSchema(parentSchema)},
			CreateModel{Name: childSchema.Name, Table: childSchema.Table, Fields: childFields},
		},
	}
	if _, err := Apply(ctx, connection, []*Migration{initial}); err != nil {
		t.Fatalf("initial: %v", err)
	}

	insertParent := func(id int64) error {
		_, err := connection.Exec(ctx,
			"INSERT INTO "+connection.Dialect().QuoteIdent(parentSchema.Table)+
				" (id, name) VALUES ("+execPlaceholder(connection, 1)+", "+execPlaceholder(connection, 2)+")",
			id, "parent")
		return err
	}
	insertChild := func(id, parentID int64) error {
		_, err := connection.Exec(ctx,
			"INSERT INTO "+connection.Dialect().QuoteIdent(childSchema.Table)+
				" (id, parent_id, label) VALUES ("+execPlaceholder(connection, 1)+", "+
				execPlaceholder(connection, 2)+", "+execPlaceholder(connection, 3)+")",
			id, parentID, "child")
		return err
	}
	countChildren := func() int64 {
		if file, ok := connection.(*sqlite.DB); ok {
			var count int64
			if err := file.ScanTable(childSchema.Table, func(int64, []any) error {
				count++
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			return count
		}
		rows, err := connection.Query(ctx, "SELECT count(*) FROM "+connection.Dialect().QuoteIdent(childSchema.Table))
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		rows.Next()
		var count int64
		if err := rows.Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	if err := insertParent(1); err != nil {
		t.Fatal(err)
	}
	if err := insertChild(10, 1); err != nil {
		t.Fatal(err)
	}

	withoutReference := parentField
	withoutReference.TargetTable = ""
	withoutReference.TargetColumn = ""
	withoutReference.OnDelete = ""
	removeRef := &Migration{
		App:  app,
		Name: "0002_remove_reference",
		Operations: []Operation{AlterField{
			Model: childSchema.Name,
			Field: withoutReference,
		}},
	}
	if _, err := Apply(ctx, connection, []*Migration{initial, removeRef}); err != nil {
		t.Fatalf("remove reference: %v", err)
	}
	if file, ok := connection.(*sqlite.DB); ok {
		columns, err := file.Columns(childSchema.Table)
		if err != nil {
			t.Fatal(err)
		}
		position := -1
		for i, column := range columns {
			if column.Name == parentField.Column {
				position = i
			}
		}
		if position < 0 || columns[position].References != nil {
			t.Fatalf("SQLite reference was not removed: %+v", columns)
		}
	}
	if _, err := connection.Exec(ctx,
		"DELETE FROM "+connection.Dialect().QuoteIdent(parentSchema.Table)+
			" WHERE id = "+execPlaceholder(connection, 1), 1); err != nil {
		t.Fatalf("delete parent after reference removal: %v", err)
	}
	if count := countChildren(); count != 1 {
		t.Fatalf("children after reference removal = %d, want 1", count)
	}
	if _, err := connection.Exec(ctx,
		"DELETE FROM "+connection.Dialect().QuoteIdent(childSchema.Table)+
			" WHERE id = "+execPlaceholder(connection, 1), 10); err != nil {
		t.Fatal(err)
	}

	restrict := parentField
	restrict.OnDelete = "RESTRICT"
	addRef := &Migration{
		App:  app,
		Name: "0003_restrict_reference",
		Operations: []Operation{AlterField{
			Model: childSchema.Name,
			Field: restrict,
		}},
	}
	if _, err := Apply(ctx, connection, []*Migration{initial, removeRef, addRef}); err != nil {
		t.Fatalf("add reference: %v", err)
	}
	if err := insertParent(2); err != nil {
		t.Fatal(err)
	}
	if err := insertChild(11, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx,
		"DELETE FROM "+connection.Dialect().QuoteIdent(parentSchema.Table)+
			" WHERE id = "+execPlaceholder(connection, 1), 2); !errors.Is(err, errs.ErrIntegrity) {
		t.Fatalf("restrict delete error = %v", err)
	}
}

func TestAlterFieldReferenceSQLite(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "alter_fk.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { connection.Close() })
	runAlterFieldReferenceScenario(t, connection, "alter_fk_sqlite")
}

func TestAlterFieldReferencePostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	runAlterFieldReferenceScenario(t, pool, "alter_fk_pg")
}
