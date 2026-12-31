package migrations

import (
	"strings"
	"testing"
)

func TestPreviewIndexStatementDropsDescendingOnSQLite(t *testing.T) {
	index := IndexDef{Name: "i", Fields: []string{"a"}, Descending: []string{"a"}}
	if got := previewIndexStatement(true, "t", index); len(got.Descending) != 0 || strings.Join(got.Columns, ",") != "a" {
		t.Fatalf("SQLite preview = %+v", got)
	}
	if got := previewIndexStatement(false, "t", index); len(got.Descending) != 1 {
		t.Fatalf("preview = %+v", got)
	}
}
