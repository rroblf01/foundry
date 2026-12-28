package db

import (
	"strings"
	"testing"
)

func TestRedactSQLRemovesLiteralsAndPlaceholders(t *testing.T) {
	raw := `SELECT "name", count(*) FROM users WHERE id = 42 AND email = 'alice@example.com' AND token = $1 AND note = $$secret$$ AND active = true -- comment`
	redacted := RedactSQL(raw)
	for _, secret := range []string{"42", "alice@example.com", "$1", "secret", "comment"} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("redacted SQL still contains %q: %s", secret, redacted)
		}
	}
	if !strings.Contains(redacted, `"name"`) || !strings.Contains(redacted, "count(*)") ||
		!strings.Contains(redacted, "id = ?") || !strings.Contains(redacted, "email = ?") ||
		!strings.Contains(redacted, "token = ?") {
		t.Fatalf("redacted = %s", redacted)
	}
	if got := ExtractTable(raw); got != "users" {
		t.Fatalf("table = %q", got)
	}
	if got := ExtractTable("INSERT INTO posts (title) VALUES (?)"); got != "posts" {
		t.Fatalf("insert table = %q", got)
	}
	if got := ExtractTable("UPDATE events SET seen = true"); got != "events" {
		t.Fatalf("update table = %q", got)
	}
	if RedactSQL("SELECT * FROM t WHERE id = ?") != "SELECT * FROM t WHERE id = ?" {
		t.Fatalf("redaction is not idempotent")
	}
}

func TestObserverLifecycle(t *testing.T) {
	restore := SetObserver(func(QueryEvent) {})
	defer restore()
	if !GlobalObserverActive() {
		t.Fatal("global observer not active")
	}
	if !ObserverActive(nil) {
		t.Fatal("ObserverActive(nil) false with global observer")
	}
	restore()
	if GlobalObserverActive() {
		t.Fatal("global observer still active after restore")
	}
	events := 0
	ctx := WithObserver(nil, func(QueryEvent) { events++ })
	Observe(ctx, QueryEvent{Kind: "query"})
	if events != 1 {
		t.Fatalf("events = %d", events)
	}
}
