package sqlite

import (
	"context"
	"math/rand"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The sqlite3 command is only an oracle: integrity_check verifies the page
// structure of the indexes we write, including large keys that overflow.
func TestIndexIntegrityWithLargeKeys(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 is not installed")
	}
	ctx := context.Background()
	for seed := int64(0); seed < 40; seed++ {
		random := rand.New(rand.NewSource(seed))
		path := filepath.Join(t.TempDir(), "index"+strconv.FormatInt(seed, 10)+".db")
		connection, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		must := func(statement string, args ...any) {
			t.Helper()
			if _, err := connection.Exec(ctx, statement, args...); err != nil {
				t.Fatalf("seed %d: %s: %v", seed, statement, err)
			}
		}
		must(`CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)`)
		must(`CREATE INDEX tv ON t (v)`)
		tx, err := connection.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		value := func(i int) string {
			size := 1 + random.Intn(100)
			switch random.Intn(4) {
			case 0:
				size = 500 + random.Intn(600)
			case 1:
				size = 1000 + random.Intn(9000)
			}
			return strings.Repeat(string(rune('a'+random.Intn(26))), size) + strconv.Itoa(i)
		}
		rows := 1 + random.Intn(250)
		for i := 0; i < rows; i++ {
			if _, err := tx.Exec(ctx, `INSERT INTO t (v) VALUES (?)`, value(i)); err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if seed%2 == 0 {
			must(`DELETE FROM t WHERE id < ?`, rows/3)
		}
		// Single statements go through the incremental write path.
		for i := 0; i < 40; i++ {
			switch random.Intn(3) {
			case 0:
				must(`INSERT INTO t (v) VALUES (?)`, value(rows+i))
			case 1:
				must(`UPDATE t SET v = ? WHERE id = ?`, value(2*rows+i), 1+random.Intn(rows))
			default:
				must(`DELETE FROM t WHERE id = ?`, 1+random.Intn(rows))
			}
		}
		if err := connection.Close(); err != nil {
			t.Fatal(err)
		}
		output, err := exec.Command("sqlite3", path, "PRAGMA integrity_check").CombinedOutput()
		if result := strings.TrimSpace(string(output)); err != nil || result != "ok" {
			t.Fatalf("seed %d (%d rows): %v\n%.600s", seed, rows, err, result)
		}
	}
}
