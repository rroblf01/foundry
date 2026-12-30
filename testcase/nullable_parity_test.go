package testcase_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/api"
	"github.com/rroblf01/foundry/v3/forms"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/testcase"
)

type parityOptional struct {
	orm.Model
	S     *string                `foundry:"CharField,max_length=5,null,blank"`
	N     *int                   `foundry:"IntegerField,null,blank"`
	T     *time.Time             `foundry:"DateTimeField,null,blank"`
	D     time.Time              `foundry:"DateField,null,blank"`
	P     orm.FK[parityOptional] `foundry:"ForeignKey,null,blank,on_delete=SET_NULL"`
	Plain string                 `foundry:"CharField,max_length=10,null,blank"`
}

// Optional fields: filtering by pointer, partial API updates and emptying them
// through a form.
func TestParityNullableFields(t *testing.T) {
	orm.Register[parityOptional]()
	model, err := orm.SchemaFor[parityOptional]()
	must(t, err)
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		defer orm.SetDatabase(env.DB)()
		objects := orm.Objects[parityOptional]()
		s, n, when := "a", 3, time.Date(2024, 3, 5, 14, 30, 5, 0, time.UTC)
		parent := &parityOptional{}
		must(t, orm.Create(ctx, parent))
		object := &parityOptional{S: &s, N: &n, T: &when, D: when, Plain: "x"}
		must(t, object.P.Set(parent))
		must(t, orm.Create(ctx, object))

		count := func(label string, want int64, qs *orm.QuerySet[parityOptional]) {
			t.Helper()
			if got, err := qs.Count(ctx); err != nil || got != want {
				t.Errorf("%s: %d, %v; want %d", label, got, err, want)
			}
		}
		count("pointer value", 1, objects.Filter("N", &n))
		count("nil pointer", 1, objects.Filter("N", (*int)(nil)))
		count("zero date is null", 1, objects.Filter("D__isnull", true))

		serializer, err := api.NewSerializer[parityOptional]()
		must(t, err)
		updated, err := serializer.Save(ctx, map[string]any{"N": 4}, object, true)
		must(t, err)
		if *updated.N != 4 || *updated.S != "a" || !updated.T.Equal(when) || updated.D.Day() != 5 {
			t.Errorf("partial update = %+v", updated)
		}

		form, err := forms.NewModelForm[parityOptional]()
		must(t, err)
		form.Bind(url.Values{"S": {""}, "N": {""}, "T": {""}, "D": {""}, "P": {""}, "Plain": {""}})
		must(t, form.Save(ctx, updated))
		count("emptied fields are null", 1, objects.Filter("id", object.ID).Filter("S__isnull", true).
			Filter("N__isnull", true).Filter("T__isnull", true).Filter("D__isnull", true).Filter("P__isnull", true))
	}, testcase.WithModels(model))
}
