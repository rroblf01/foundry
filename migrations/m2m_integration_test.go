package migrations

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

func m2mIntegrationSchemas(t *testing.T) (orm.SchemaModel, orm.SchemaModel) {
	t.Helper()
	var postSchema, tagSchema orm.SchemaModel
	for _, model := range orm.Schema() {
		switch model.Name {
		case "migM2MPost":
			postSchema = model
		case "migM2MTag":
			tagSchema = model
		}
	}
	if postSchema.Table == "" || tagSchema.Table == "" {
		t.Fatal("m2m test models are not registered")
	}
	return postSchema, tagSchema
}

func runManyToManyBackend(t *testing.T, connection db.DB) {
	t.Helper()
	ctx := context.Background()
	postSchema, tagSchema := m2mIntegrationSchemas(t)
	operations := Detect([]orm.SchemaModel{postSchema, tagSchema}, NewState())
	app := fmt.Sprintf("m2m_%s_%d", connection.Dialect().Name(), time.Now().UnixNano())
	migration := &Migration{App: app, Name: "0001_initial", Operations: operations}
	drop := func() {
		for _, table := range []string{"mig_m2m_posts_tags", "mig_m2m_posts", "mig_m2m_tags"} {
			_, _ = connection.Exec(ctx, "DROP TABLE IF EXISTS "+connection.Dialect().QuoteIdent(table))
		}
	}
	drop()
	t.Cleanup(drop)
	if _, err := Apply(ctx, connection, []*Migration{migration}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	placeholder := func(n int) string { return connection.Dialect().Placeholder(n) }
	if _, err := connection.Exec(ctx, fmt.Sprintf("INSERT INTO mig_m2m_tags (id, name) VALUES (%s, %s)", placeholder(1), placeholder(2)), 1, "go"); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, fmt.Sprintf("INSERT INTO mig_m2m_posts (id, title) VALUES (%s, %s)", placeholder(1), placeholder(2)), 1, "Hello"); err != nil {
		t.Fatal(err)
	}
	quote := connection.Dialect().QuoteIdent
	joinColumns := "(" + quote("mig_m2_m_post_id") + ", " + quote("mig_m2_m_tag_id") + ")"
	if _, err := connection.Exec(ctx, `INSERT INTO mig_m2m_posts_tags `+joinColumns+` VALUES (`+placeholder(1)+`, `+placeholder(2)+`)`, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO mig_m2m_posts_tags `+joinColumns+` VALUES (`+placeholder(1)+`, `+placeholder(2)+`)`, 1, 1); err == nil {
		t.Fatal("duplicate join row was accepted")
	}
	if _, err := connection.Exec(ctx, fmt.Sprintf("DELETE FROM mig_m2m_posts WHERE id = %s", placeholder(1)), 1); err != nil {
		t.Fatal(err)
	}
	rows, err := connection.Query(ctx, `SELECT count(*) FROM mig_m2m_posts_tags`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		rows.Close()
		t.Fatal("no join count row")
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if count != 0 {
		t.Fatalf("join rows after cascade = %d", count)
	}
	if _, err := Unapply(ctx, connection, []*Migration{migration}, app); err != nil {
		t.Fatalf("unapply: %v", err)
	}
	if rows, err := connection.Query(ctx, `SELECT count(*) FROM mig_m2m_posts_tags`); err == nil {
		rows.Close()
		t.Fatal("join table still exists after unapply")
	}
}

func TestManyToManyMigrationPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL migration tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	runManyToManyBackend(t, pool)
}

func TestManyToManyMigrationMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_MYSQL_URL", "set TEST_MYSQL_URL to run MySQL migration tests")
	}
	ctx := context.Background()
	pool, err := mysql.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	runManyToManyBackend(t, pool)
}
