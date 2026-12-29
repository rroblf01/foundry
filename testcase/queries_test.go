package testcase_test

import (
	"context"
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/sites"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/testcase"
)

func TestAssertNumQueries(t *testing.T) {
	testcase.New(t, testcase.WithModels(orm.Schema()...))
	testcase.AssertNumQueries(t, context.Background(), 2, func(ctx context.Context) {
		if _, err := orm.Objects[sites.Site]().All(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := orm.Objects[sites.Site]().Count(ctx); err != nil {
			t.Fatal(err)
		}
	})
}
