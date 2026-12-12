package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalyzeBuildsStatistics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "analyze.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE stats_items (id INTEGER PRIMARY KEY, name TEXT, bucket INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateIndex(ctx, "stats_items", "stats_bucket", []string{"bucket"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO stats_items (id, name, bucket) VALUES
		(1, 'a', 1), (2, 'b', 1), (3, 'c', 2), (4, 'd', 2)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Analyze(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Analyze(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := querySQL(t, path,
		`PRAGMA integrity_check; SELECT tbl, ifnull(idx, ''), stat FROM sqlite_stat1 ORDER BY tbl, idx`)
	if !strings.HasPrefix(output, "ok\n") {
		t.Fatalf("integrity = %q", output)
	}
	if !strings.Contains(output, "stats_items||4") {
		t.Errorf("table stat missing: %q", output)
	}
	if !strings.Contains(output, "stats_items|stats_bucket|4 2") {
		t.Errorf("index stat missing: %q", output)
	}
	// ANALYZE must not duplicate rows when run twice.
	if strings.Count(output, "stats_items|stats_bucket|") != 1 {
		t.Errorf("duplicate index stats: %q", output)
	}
}

func TestVacuumCompactsAndPreserves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vacuum.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE vacuum_items (id INTEGER PRIMARY KEY, name TEXT, bucket INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateIndex(ctx, "vacuum_items", "vacuum_bucket", []string{"bucket"}, false); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 400; i++ {
		if _, err := db.Exec(ctx, `INSERT INTO vacuum_items (id, name, bucket) VALUES (?, ?, ?)`,
			i, strings.Repeat("x", 40), i%10); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `DELETE FROM vacuum_items WHERE id > 50`); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Vacuum(ctx); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := db.ScanTable("vacuum_items", func(int64, []any) error {
		rows++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rows != 50 {
		t.Fatalf("rows after vacuum = %d", rows)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() >= before.Size() {
		t.Fatalf("vacuum did not compact: before=%d after=%d", before.Size(), after.Size())
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := querySQL(t, path,
		`PRAGMA integrity_check; SELECT count(*) FROM vacuum_items; SELECT count(*) FROM vacuum_items INDEXED BY vacuum_bucket WHERE bucket = 5; PRAGMA freelist_count`)
	parts := strings.Split(strings.TrimSpace(output), "\n")
	if len(parts) < 4 || parts[0] != "ok" || parts[1] != "50" || parts[2] != "5" || parts[3] != "0" {
		t.Fatalf("oracle = %q", output)
	}
}

func TestVacuumPreservesExternalObjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vacuum_external.db")
	runSQL(t, path,
		`CREATE TABLE ext (id INTEGER PRIMARY KEY, value TEXT)`,
		`CREATE INDEX ext_value ON ext (value)`,
		`CREATE VIEW ext_view AS SELECT id, value FROM ext`,
		`CREATE TRIGGER ext_upper AFTER INSERT ON ext BEGIN UPDATE ext SET value = upper(new.value) WHERE id = new.id; END`,
		`INSERT INTO ext (id, value) VALUES (1, 'one'), (2, 'two')`,
	)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := db.Vacuum(ctx); err != nil {
		t.Fatalf("vacuum: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	output := querySQL(t, path,
		`PRAGMA integrity_check;
		 INSERT INTO ext (id, value) VALUES (3, 'three');
		 SELECT value FROM ext WHERE id = 3;
		 SELECT count(*) FROM ext_view;
		 SELECT count(*) FROM sqlite_master WHERE type = 'trigger' AND name = 'ext_upper';
		 SELECT count(*) FROM sqlite_master WHERE type = 'view' AND name = 'ext_view'`)
	parts := strings.Split(strings.TrimSpace(output), "\n")
	if len(parts) < 5 || parts[0] != "ok" || parts[1] != "THREE" || parts[2] != "3" || parts[3] != "1" || parts[4] != "1" {
		t.Fatalf("oracle = %q", output)
	}
}

func TestVacuumWithoutRowID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vacuum_without_rowid.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE kv (k TEXT PRIMARY KEY, v TEXT) WITHOUT ROWID`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO kv (k, v) VALUES ('a', 'one'), ('b', 'two')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Vacuum(ctx); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := db.ScanTable("kv", func(int64, []any) error { rows++; return nil }); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Fatalf("rows = %d", rows)
	}
	if tx, err := db.Begin(ctx); err != nil {
		t.Fatal(err)
	} else if err := db.Vacuum(ctx); err == nil {
		t.Fatal("vacuum inside a transaction succeeded")
	} else {
		_ = tx.Rollback(ctx)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, path, `PRAGMA integrity_check; SELECT k, v FROM kv ORDER BY k`); output != "ok\na|one\nb|two" {
		t.Fatalf("oracle = %q", output)
	}
}
