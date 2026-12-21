package orm

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/testenv"
)

func TestRelatedM2M(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "reverse_m2m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	restore := SetDatabase(connection)
	defer restore()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE test_tags (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE test_posts (id INTEGER PRIMARY KEY, title TEXT NOT NULL, author_id INTEGER, editor_id INTEGER, featured_id INTEGER, created TEXT NOT NULL)`,
		`CREATE TABLE test_posts_tags (test_post_id INTEGER NOT NULL, test_tag_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	goTag := testTag{Name: "go"}
	rustTag := testTag{Name: "rust"}
	for i := range []*testTag{&goTag, &rustTag} {
		_ = i
	}
	if err := Create(ctx, &goTag); err != nil {
		t.Fatal(err)
	}
	if err := Create(ctx, &rustTag); err != nil {
		t.Fatal(err)
	}
	for _, post := range []struct {
		id    int64
		title string
	}{
		{1, "first"},
		{2, "second"},
		{3, "third"},
	} {
		if _, err := connection.Exec(ctx,
			`INSERT INTO test_posts (id, title, created) VALUES (?, ?, ?)`,
			post.id, post.title, "2024-01-01 00:00:00"); err != nil {
			t.Fatal(err)
		}
	}
	for _, link := range [][2]int64{{1, goTag.ID}, {2, goTag.ID}, {3, rustTag.ID}} {
		if _, err := connection.Exec(ctx,
			`INSERT INTO test_posts_tags (test_post_id, test_tag_id) VALUES (?, ?)`,
			link[0], link[1]); err != nil {
			t.Fatal(err)
		}
	}
	posts, err := RelatedM2MAll[testPost](ctx, &goTag, "posts")
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || posts[0].Title != "first" || posts[1].Title != "second" {
		t.Fatalf("posts = %+v", posts)
	}
	all, err := RelatedM2MAll[testPost](ctx, &rustTag, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].Title != "third" {
		t.Fatalf("rust posts = %+v", all)
	}
	if _, err := RelatedM2M[testPost](ctx, &goTag, "missing"); err == nil {
		t.Fatal("unknown related name accepted")
	}
}

func TestRelatedM2MPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := SetDatabase(pool)
	defer restore()
	for _, statement := range []string{
		`DROP TABLE IF EXISTS test_posts_tags`,
		`DROP TABLE IF EXISTS test_posts`,
		`DROP TABLE IF EXISTS test_tags`,
		`CREATE TABLE test_tags (id BIGSERIAL PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE test_posts (id BIGSERIAL PRIMARY KEY, title TEXT NOT NULL, author_id BIGINT, editor_id BIGINT, featured_id BIGINT, created TIMESTAMPTZ NOT NULL)`,
		`CREATE TABLE test_posts_tags (test_post_id BIGINT NOT NULL, test_tag_id BIGINT NOT NULL)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS test_posts_tags`)
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS test_posts`)
	defer pool.Exec(context.Background(), `DROP TABLE IF EXISTS test_tags`)
	goTag := testTag{Name: "go"}
	if err := Create(ctx, &goTag); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"first", "second"} {
		if _, err := pool.Exec(ctx, `INSERT INTO test_posts (title, created) VALUES ($1, now())`, title); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO test_posts_tags (test_post_id, test_tag_id) SELECT id, $1 FROM test_posts`, goTag.ID); err != nil {
		t.Fatal(err)
	}
	posts, err := RelatedM2MAll[testPost](ctx, &goTag, "posts")
	if err != nil {
		t.Fatal(err)
	}
	if len(posts) != 2 || posts[0].Title != "first" || posts[1].Title != "second" {
		t.Fatalf("posts = %+v", posts)
	}
}
