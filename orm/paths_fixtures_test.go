package orm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/db/mysql"
	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
)

type revAuthor struct {
	Model
	Name string `foundry:"CharField,max_length=40"`
}

func (revAuthor) Meta() Meta { return Meta{TableName: "rev_authors", Ordering: []string{"id"}} }

type revBook struct {
	Model
	Title  string        `foundry:"CharField,max_length=40"`
	Author FK[revAuthor] `foundry:"ForeignKey,null=true,on_delete=CASCADE,related_name=books"`
	Tags   M2M[revTag]   `foundry:"ManyToMany,related_name=books"`
}

func (revBook) Meta() Meta { return Meta{TableName: "rev_books", Ordering: []string{"id"}} }

type revTag struct {
	Model
	Label string `foundry:"CharField,max_length=40"`
}

func (revTag) Meta() Meta { return Meta{TableName: "rev_tags", Ordering: []string{"id"}} }

type revReview struct {
	Model
	Stars int         `foundry:"IntegerField"`
	Book  FK[revBook] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (revReview) Meta() Meta { return Meta{TableName: "rev_reviews"} }

func init() {
	_ = TryRegister[revAuthor]()
	_ = TryRegister[revTag]()
	_ = TryRegister[revBook]()
	_ = TryRegister[revReview]()
}

// seedReverse creates the schema (serial is the dialect's auto increment
// column type) and the rows shared by the relation tests.
func seedReverse(t *testing.T, connection db.DB, serial string) {
	t.Helper()
	t.Cleanup(SetDatabase(connection))
	ctx := context.Background()
	for _, statement := range []string{
		`DROP TABLE IF EXISTS rev_reviews`,
		`DROP TABLE IF EXISTS rev_books_tags`,
		`DROP TABLE IF EXISTS rev_books`,
		`DROP TABLE IF EXISTS rev_tags`,
		`DROP TABLE IF EXISTS rev_authors`,
		`CREATE TABLE rev_authors (id ` + serial + `, name VARCHAR(40) NOT NULL)`,
		`CREATE TABLE rev_books (id ` + serial + `, title VARCHAR(40) NOT NULL, author_id BIGINT)`,
		`CREATE TABLE rev_tags (id ` + serial + `, label VARCHAR(40) NOT NULL)`,
		`CREATE TABLE ` + mustMeta[revBook](t).M2M[0].Through + ` (` + mustMeta[revBook](t).M2M[0].OwnerColumn + ` BIGINT NOT NULL, ` + mustMeta[revBook](t).M2M[0].TargetColumn + ` BIGINT NOT NULL)`,
		`CREATE TABLE rev_reviews (id ` + serial + `, stars INTEGER NOT NULL, book_id BIGINT NOT NULL)`,
	} {
		if strings.HasPrefix(statement, "DROP TABLE IF EXISTS rev_books_tags") {
			statement = `DROP TABLE IF EXISTS ` + mustMeta[revBook](t).M2M[0].Through
		}
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	create := func(model any) {
		t.Helper()
		if err := CreateAny(ctx, model); err != nil {
			t.Fatal(err)
		}
	}
	ada, bob, cid := &revAuthor{Name: "ada"}, &revAuthor{Name: "bob"}, &revAuthor{Name: "cid"}
	create(ada)
	create(bob)
	create(cid)
	golang, sql := &revTag{Label: "go"}, &revTag{Label: "sql"}
	create(golang)
	create(sql)
	books := []*revBook{{Title: "one"}, {Title: "two"}, {Title: "three"}, {Title: "orphan"}}
	_ = books[0].Author.Set(ada)
	_ = books[1].Author.Set(ada)
	_ = books[2].Author.Set(bob)
	for _, book := range books {
		create(book)
	}
	loaded, err := Objects[revBook]().OrderBy("id").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded[0].Tags.Add(ctx, golang, sql); err != nil {
		t.Fatal(err)
	}
	if err := loaded[2].Tags.Add(ctx, sql); err != nil {
		t.Fatal(err)
	}
	for stars, book := range map[int]*revBook{5: books[0], 2: books[1], 3: books[2]} {
		review := &revReview{Stars: stars}
		_ = review.Book.Set(book)
		create(review)
	}
}

func mustMeta[T any](t *testing.T) *ModelMeta {
	t.Helper()
	meta, err := metaFor[T]()
	if err != nil {
		t.Fatal(err)
	}
	return meta
}

// relationBackends runs check against SQLite and, when configured, PostgreSQL
// and MySQL.
func relationBackends(t *testing.T, check func(t *testing.T)) {
	t.Helper()
	ctx := context.Background()
	t.Run("sqlite", func(t *testing.T) {
		connection, err := sqlite.Open(filepath.Join(t.TempDir(), "reverse.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		seedReverse(t, connection, "INTEGER PRIMARY KEY")
		check(t)
	})
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("TEST_DATABASE_URL")
		if url == "" {
			t.Skip("TEST_DATABASE_URL not set")
		}
		connection, err := postgres.OpenDSN(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		seedReverse(t, connection, "BIGSERIAL PRIMARY KEY")
		check(t)
	})
	t.Run("mysql", func(t *testing.T) {
		url := os.Getenv("TEST_MYSQL_URL")
		if url == "" {
			t.Skip("TEST_MYSQL_URL not set")
		}
		connection, err := mysql.OpenDSN(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = connection.Close() })
		seedReverse(t, connection, "BIGINT AUTO_INCREMENT PRIMARY KEY")
		check(t)
	})
}
