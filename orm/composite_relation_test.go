package orm

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/errs"
)

type relOrder struct {
	Model
	Region string `foundry:"CharField,max_length=10"`
	Number int    `foundry:"IntegerField"`
	Total  int    `foundry:"IntegerField"`
}

func (relOrder) Meta() Meta {
	return Meta{TableName: "rel_orders", Ordering: []string{"id"}, UniqueTogether: [][]string{{"Region", "Number"}}}
}

type relParcel struct {
	Model
	Label  string `foundry:"CharField,max_length=10"`
	Region string `foundry:"CharField,max_length=10,null=true"`
	Number *int   `foundry:"IntegerField,null=true"`
}

func (relParcel) Meta() Meta {
	return Meta{TableName: "rel_parcels", Ordering: []string{"id"}, Constraints: []Constraint{{
		Name: "rel_parcel_order", Fields: []string{"Region", "Number"}, To: "relOrder",
		ToFields: []string{"Region", "Number"}, Accessor: "order",
	}}}
}

type relScan struct {
	Model
	Parcel FK[relParcel] `foundry:"ForeignKey,on_delete=CASCADE,related_name=scans"`
}

func (relScan) Meta() Meta { return Meta{TableName: "rel_scans", Ordering: []string{"id"}} }

func init() {
	_ = TryRegister[relOrder]()
	_ = TryRegister[relParcel]()
	_ = TryRegister[relScan]()
}

func TestCompositeRelation(t *testing.T) {
	// The reverse relation tests supply the connections.
	relationBackends(t, func(t *testing.T) {
		ctx := context.Background()
		connection, err := database(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		serial := map[string]string{
			"sqlite": "INTEGER PRIMARY KEY", "postgres": "BIGSERIAL PRIMARY KEY",
			"mysql": "BIGINT AUTO_INCREMENT PRIMARY KEY",
		}[connection.Dialect().Name()]
		for _, statement := range []string{
			`DROP TABLE IF EXISTS rel_scans`,
			`DROP TABLE IF EXISTS rel_parcels`,
			`DROP TABLE IF EXISTS rel_orders`,
			`CREATE TABLE rel_orders (id ` + serial + `, region VARCHAR(10) NOT NULL, number BIGINT NOT NULL, total BIGINT NOT NULL)`,
			`CREATE TABLE rel_parcels (id ` + serial + `, label VARCHAR(10) NOT NULL, region VARCHAR(10), number BIGINT)`,
			`CREATE TABLE rel_scans (id ` + serial + `, parcel_id BIGINT NOT NULL)`,
		} {
			if _, err := connection.Exec(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		create := func(model any) {
			t.Helper()
			if err := CreateAny(ctx, model); err != nil {
				t.Fatal(err)
			}
		}
		eu1 := &relOrder{Region: "eu", Number: 1, Total: 10}
		eu2 := &relOrder{Region: "eu", Number: 2, Total: 50}
		us1 := &relOrder{Region: "us", Number: 1, Total: 90}
		for _, order := range []*relOrder{eu1, eu2, us1} {
			create(order)
		}
		one, two := 1, 2
		parcels := []*relParcel{
			{Label: "a", Region: "eu", Number: &one},
			{Label: "b", Region: "eu", Number: &two},
			{Label: "c", Region: "us", Number: &one},
			{Label: "d"},
			// Half a key matches nothing.
			{Label: "e", Region: "us", Number: &two},
		}
		for _, parcel := range parcels {
			create(parcel)
			scan := &relScan{}
			if err := scan.Parcel.Set(parcel); err != nil {
				t.Fatal(err)
			}
			create(scan)
		}
		labels := func(qs *QuerySet[relParcel]) string {
			t.Helper()
			items, err := qs.All(ctx)
			if err != nil {
				t.Fatal(err)
			}
			out := make([]string, len(items))
			for i, item := range items {
				out[i] = item.Label
			}
			return strings.Join(out, "")
		}
		all := func() *QuerySet[relParcel] { return Objects[relParcel]() }
		for name, check := range map[string]struct {
			qs   *QuerySet[relParcel]
			want string
		}{
			"filter":      {all().Filter("order__total__gt", 20), "bc"},
			"two filters": {all().Filter("order__total__gt", 20).Filter("order__region", "us"), "c"},
			"object":      {all().Filter("order", eu2), "b"},
			"isnull":      {all().Filter("order__isnull", true), "de"},
			"not null":    {all().Filter("order__isnull", false), "abc"},
			"nil":         {all().Filter("order", nil), "de"},
			"exclude":     {all().Exclude("order__total__gt", 20), "ade"},
			"q or":        {all().FilterQ(Q("order__total", 10).Or(Q("label", "d"))), "ad"},
			"order by":    {all().Filter("order__isnull", false).OrderBy("-order__total"), "cba"},
		} {
			if got := labels(check.qs); got != check.want {
				t.Errorf("%s = %q, want %q", name, got, check.want)
			}
		}
		if count, err := all().Filter("order__total__gte", 10).Count(ctx); err != nil || count != 3 {
			t.Errorf("count = %d, %v", count, err)
		}
		// Through a foreign key, in filters and orderings.
		scans, err := Objects[relScan]().Filter("Parcel__order__total__gt", 20).Filter("Parcel__label", "c").All(ctx)
		if err != nil || len(scans) != 1 {
			t.Errorf("chain = %v, %v", scans, err)
		}
		values, err := Objects[relScan]().Filter("Parcel__label__in", []string{"a", "b"}).
			OrderBy("-Parcel__order__total").Values(ctx, "Parcel__order__total")
		if err != nil || records(values, "Parcel__order__total") != "50|10" {
			t.Errorf("values = %q, %v", records(values, "Parcel__order__total"), err)
		}
		excluded, err := Objects[relScan]().Exclude("Parcel__order__total__gt", 20).All(ctx)
		if err != nil || len(excluded) != 3 {
			t.Errorf("chain exclude = %d, %v", len(excluded), err)
		}
		grouped, err := all().GroupBy("order__region").OrderBy("order__region__nulls_last").
			Annotate(ctx, Sum("order__total").As("total"))
		if err != nil || records(grouped, "order__region", "total") != "eu 60|us 90|- -" {
			t.Errorf("grouped = %q, %v", records(grouped, "order__region", "total"), err)
		}

		order, err := LoadRelated[relOrder](ctx, parcels[1], "order")
		if err != nil || order.Total != 50 {
			t.Errorf("load = %+v, %v", order, err)
		}
		for _, parcel := range []*relParcel{parcels[3], parcels[4]} {
			if _, err := LoadRelated[relOrder](ctx, parcel, "order"); !errors.Is(err, errs.ErrDoesNotExist) {
				t.Errorf("load %s = %v", parcel.Label, err)
			}
		}
		if _, err := LoadRelated[relScan](ctx, parcels[0], "order"); err == nil {
			t.Error("loading the wrong type must fail")
		}
		if _, err := all().Filter("order", &relScan{}).All(ctx); err == nil {
			t.Error("comparing with another model must fail")
		}
		if ids := []string{labels(all().Filter("order__total__in", []int{10, 90}))}; !slices.Equal(ids, []string{"ac"}) {
			t.Errorf("in = %v", ids)
		}
	})
}

// A lookup left to a subquery must not record joins it never added.
func TestFilterChainAfterReverseLookup(t *testing.T) {
	relationBackends(t, func(t *testing.T) {
		books, err := Objects[revBook]().Filter("Author__books__title", "two").Filter("Author__name", "ada").All(context.Background())
		if err != nil || len(books) != 2 {
			t.Errorf("books = %d, %v", len(books), err)
		}
	})
}
