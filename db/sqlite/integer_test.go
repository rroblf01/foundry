package sqlite

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Every integer size must survive a round trip, and sqlite3 must read the file.
func TestIntegerSizesRoundTrip(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "integers.db")
	connection, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if _, err := connection.Exec(ctx, `CREATE TABLE n (id INTEGER PRIMARY KEY, v INTEGER, w INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `CREATE INDEX n_v ON n (v)`); err != nil {
		t.Fatal(err)
	}
	var values []int64
	for _, bits := range []int{0, 7, 15, 23, 31, 39, 47} {
		edge := int64(1) << bits
		values = append(values, edge-1, edge, -edge, -edge-1)
	}
	values = append(values, math.MaxInt64, math.MinInt64)
	var want []string
	for i, value := range values {
		if _, err := connection.Exec(ctx, `INSERT INTO n (v, w) VALUES (?, ?)`, value, 7); err != nil {
			t.Fatalf("insert %d: %v", value, err)
		}
		want = append(want, fmt.Sprintf("%d|%d|7", i+1, value))
	}
	rows, err := connection.Query(ctx, `SELECT id, v, w FROM n ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var id, v, w int64
		if err := rows.Scan(&id, &v, &w); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d|%d|%d", id, v, w))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("read back:\n%v", got)
	}
	if _, err := exec.LookPath("sqlite3"); err != nil {
		return
	}
	output, err := exec.Command("sqlite3", path, "PRAGMA integrity_check; SELECT id, v, w FROM n ORDER BY id").CombinedOutput()
	if err != nil || strings.TrimSpace(string(output)) != "ok\n"+strings.Join(want, "\n") {
		t.Fatalf("sqlite3: %v\n%s", err, output)
	}
}
