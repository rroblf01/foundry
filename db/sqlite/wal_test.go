package sqlite

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	source, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	target, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if _, err := io.Copy(target, source); err != nil {
		t.Fatal(err)
	}
}

func TestWALReplayCheckpoints(t *testing.T) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 CLI is not available")
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.db")
	command := exec.Command("sqlite3", source)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stdin.Close()
		_ = command.Process.Kill()
		_ = command.Wait()
	}()
	if _, err := fmt.Fprint(stdin, `PRAGMA journal_mode=WAL;
PRAGMA wal_autocheckpoint=0;
CREATE TABLE wal_t (id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO wal_t (id, name) VALUES (1, 'one'), (2, 'two');
`); err != nil {
		t.Fatal(err)
	}
	walPath := source + "-wal"
	deadline := time.Now().Add(5 * time.Second)
	for {
		info, statErr := os.Stat(walPath)
		if statErr == nil && info.Size() >= walHeaderSize+walFrameSize+512 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("WAL was not created: %v\n%s", statErr, output.String())
		}
		time.Sleep(20 * time.Millisecond)
	}

	copyPath := filepath.Join(dir, "copy.db")
	copyFile(t, source, copyPath)
	copyFile(t, walPath, copyPath+"-wal")

	db, err := Open(copyPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	var rows [][]any
	if err := db.ScanTable("wal_t", func(_ int64, values []any) error {
		rows = append(rows, append([]any(nil), values...))
		return nil
	}); err != nil {
		t.Fatalf("ScanTable: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if fmt.Sprint(rows[0][1]) != "one" || fmt.Sprint(rows[1][1]) != "two" {
		t.Fatalf("rows = %+v", rows)
	}
	if _, err := os.Stat(copyPath + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("WAL was not removed: %v", err)
	}
	if db.withoutRowID("wal_t") {
		t.Fatal("wal_t unexpectedly WITHOUT ROWID")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if output := querySQL(t, copyPath, `PRAGMA integrity_check; SELECT id, name FROM wal_t ORDER BY id`); output != "ok\n1|one\n2|two" {
		t.Fatalf("integrity = %q", output)
	}
}
