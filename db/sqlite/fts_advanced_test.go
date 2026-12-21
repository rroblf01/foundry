package sqlite

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestSQLiteFTS5BM25SnippetHighlight(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fts-advanced.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE VIRTUAL TABLE articles USING fts5(title, body)`,
		`INSERT INTO articles (title, body) VALUES ('Go web framework', 'Build a Django-like site in Go with routing and templates.')`,
		`INSERT INTO articles (title, body) VALUES ('Cooking', 'Bread, butter and a very long discussion about breakfast and bread recipes.')`,
		`INSERT INTO articles (title, body) VALUES ('Go tutorial', 'Go Go routing, templates and the ORM with more routing details.')`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	rows := queryFTSRows(t, db, `SELECT title, bm25(articles) AS rank FROM articles WHERE articles MATCH 'routing' ORDER BY rank`)
	if len(rows) != 2 {
		t.Fatalf("bm25 rows = %v", rows)
	}
	firstRank, ok1 := rows[0][1].(float64)
	secondRank, ok2 := rows[1][1].(float64)
	if !ok1 || !ok2 || firstRank >= secondRank {
		t.Fatalf("expected ascending negative bm25 scores, got %v", rows)
	}
	if rows[0][0] != "Go tutorial" {
		t.Fatalf("most relevant row = %v", rows[0])
	}

	rows = queryFTSRows(t, db, `SELECT highlight(articles, 1, '<b>', '</b>') FROM articles WHERE articles MATCH 'routing' AND title = 'Go tutorial'`)
	if len(rows) != 1 {
		t.Fatalf("highlight rows = %v", rows)
	}
	highlighted, _ := rows[0][0].(string)
	if !strings.Contains(highlighted, "Go <b>routing</b>") || !strings.Contains(highlighted, "more <b>routing</b>") {
		t.Fatalf("highlight = %q", highlighted)
	}

	rows = queryFTSRows(t, db, `SELECT snippet(articles, '[', ']', '...', 1, 8) FROM articles WHERE articles MATCH 'bread' AND title = 'Cooking'`)
	if len(rows) != 1 {
		t.Fatalf("snippet rows = %v", rows)
	}
	snippet, _ := rows[0][0].(string)
	if !strings.Contains(snippet, "[Bread]") && !strings.Contains(snippet, "[bread]") {
		t.Fatalf("snippet = %q", snippet)
	}
	if !strings.HasPrefix(snippet, "...") && !strings.HasSuffix(snippet, "...") {
		t.Fatalf("expected ellipsis in truncated snippet: %q", snippet)
	}
	// Weighted bm25 accepts per-column weights.
	rows = queryFTSRows(t, db, `SELECT bm25(articles, 10.0, 1.0) FROM articles WHERE articles MATCH 'go' ORDER BY 1`)
	if len(rows) != 2 || rows[0][0] == nil {
		t.Fatalf("weighted bm25 rows = %v", rows)
	}
}

func TestSQLiteFTS5CustomTokenizers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fts-tokenizers.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE VIRTUAL TABLE accents USING fts5(body, tokenize = 'unicode61 remove_diacritics 2')`,
		`INSERT INTO accents (body) VALUES ('Café résumé naïve')`,
		`CREATE VIRTUAL TABLE pung USING fts5(body, tokenize = 'porter')`,
		`INSERT INTO pung (body) VALUES ('The runners are running quickly')`,
		`CREATE VIRTUAL TABLE handled USING fts5(code, tokenize = 'unicode61 tokenchars ''-_''')`,
		`INSERT INTO handled (code) VALUES ('go-http_client v2')`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if rows := queryFTSRows(t, db, `SELECT body FROM accents WHERE accents MATCH 'cafe'`); len(rows) != 1 {
		t.Fatalf("diacritic match = %v", rows)
	}
	if rows := queryFTSRows(t, db, `SELECT body FROM accents WHERE accents MATCH 'résumé'`); len(rows) != 1 {
		t.Fatalf("accented query match = %v", rows)
	}
	if rows := queryFTSRows(t, db, `SELECT body FROM pung WHERE pung MATCH 'run'`); len(rows) != 1 {
		t.Fatalf("porter match = %v", rows)
	}
	if rows := queryFTSRows(t, db, `SELECT body FROM pung WHERE pung MATCH 'running'`); len(rows) != 1 {
		t.Fatalf("porter present participle match = %v", rows)
	}
	if rows := queryFTSRows(t, db, `SELECT code FROM handled WHERE handled MATCH 'go-http_client'`); len(rows) != 1 {
		t.Fatalf("tokenchars match = %v", rows)
	}
	if rows := queryFTSRows(t, db, `SELECT code FROM handled WHERE handled MATCH 'http'`); len(rows) != 0 {
		t.Fatalf("partial tokenchars term should not match: %v", rows)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// Tokenizer options persist across reopen via the virtual table catalog.
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if rows := queryFTSRows(t, reopened, `SELECT body FROM accents WHERE accents MATCH 'resume'`); len(rows) != 1 {
		t.Fatalf("reopened diacritic match = %v", rows)
	}
	if rows := queryFTSRows(t, reopened, `SELECT body FROM pung WHERE pung MATCH 'runner'`); len(rows) != 1 {
		t.Fatalf("reopened porter match = %v", rows)
	}
}

func TestSQLiteFTS5UnsupportedTokenizer(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fts-bad.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(context.Background(), `CREATE VIRTUAL TABLE bad USING fts5(body, tokenize = 'unknown')`); err == nil {
		t.Fatal("unknown tokenizer accepted")
	}
}
