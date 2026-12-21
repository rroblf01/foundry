package orm

import (
	"context"
	"testing"

	"github.com/rroblf01/foundry/v3/internal/testenv"
)

func TestTrigramLookupsAndOrdering(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_trgm`); err != nil {
		testenv.Skip(t, "TEST_DATABASE_URL", "pg_trgm is unavailable: %v", err)
	}
	resetUsers(t, pool)
	t.Cleanup(func() { resetUsers(t, pool) })
	for _, user := range []*itUser{
		{Name: "Alice Smith", Email: "alice@example.com"},
		{Name: "Alicia Jones", Email: "alicia@example.com"},
		{Name: "Bob Stone", Email: "bob@example.com"},
	} {
		if err := Create(ctx, user); err != nil {
			t.Fatal(err)
		}
	}

	matches, err := Objects[itUser]().Filter("name__trigram_similar", "alice").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		t.Fatal("trigram similarity returned no rows")
	}
	found := false
	for _, match := range matches {
		if match.Name == "Alice Smith" {
			found = true
		}
	}
	if !found {
		t.Fatalf("matches = %+v", matches)
	}

	ordered, err := Objects[itUser]().OrderByExpr(TrigramDistance("name", "alice"), false).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ordered) == 0 || ordered[0].Name != "Alice Smith" {
		t.Fatalf("closest = %+v", ordered)
	}

	ranked, err := Objects[itUser]().OrderByExpr(Similarity("name", "alice"), true).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if ranked.Name != "Alice Smith" {
		t.Fatalf("most similar = %+v", ranked)
	}

	wordMatches, err := Objects[itUser]().Filter("name__trigram_word_similar", "alice").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(wordMatches) == 0 {
		t.Fatal("word similarity returned no rows")
	}
}
