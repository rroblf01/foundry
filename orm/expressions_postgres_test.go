package orm

import (
	"context"
	"testing"
)

func TestExpressionsPostgres(t *testing.T) {
	pool := integrationPool(t)
	resetUsers(t, pool)
	ctx := context.Background()
	alice, err := CreateUser(ctx, "expr-alice", "expr-alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	alice.Age = ptr(30)
	if err := Save(ctx, alice); err != nil {
		t.Fatal(err)
	}
	bob, err := CreateUser(ctx, "expr-bob", "expr-bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	bob.Age = ptr(20)
	if err := Save(ctx, bob); err != nil {
		t.Fatal(err)
	}

	subquery := Subquery[itUser]{
		Query: Objects[itUser]().Filter("Name", OuterRef{Column: "name"}),
		Field: "Age",
	}
	rows, err := Objects[itUser]().AnnotateExpressions(ctx,
		As(Case(When(Q("Active", true), "active")).Otherwise("inactive"), "band"),
		As(Cast(F("Age"), "TEXT"), "age_text"),
		As(Coalesce(F("Age"), 0), "age"),
		As(Func("UPPER", F("Name")), "upper"),
		As(subquery, "same_age"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	for _, row := range rows {
		if row["band"] != "active" {
			t.Fatalf("band = %+v", row)
		}
		if row["age_text"] == "" || row["upper"] == "" {
			t.Fatalf("row = %+v", row)
		}
	}
}
