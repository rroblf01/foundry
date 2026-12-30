package testcase_test

import (
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/testcase"
)

type parityTimer struct {
	orm.Model
	ID    int64          `foundry:"BigAutoField,primary_key"`
	Took  time.Duration  `foundry:"DurationField"`
	Maybe *time.Duration `foundry:"DurationField,null,blank"`
}

func TestParityDurationFields(t *testing.T) {
	orm.Register[parityTimer]()
	schema, err := orm.SchemaFor[parityTimer]()
	must(t, err)
	forEachBackend(t, func(t *testing.T, env *testcase.Environment) {
		ctx := env.Ctx
		took := 90 * time.Minute
		timer := &parityTimer{Took: took, Maybe: &took}
		must(t, orm.Create(ctx, timer))
		found, err := orm.Objects[parityTimer]().Filter("Took", took).Get(ctx)
		must(t, err)
		if found.Took != took || found.Maybe == nil || *found.Maybe != took {
			t.Errorf("read back %v %v", found.Took, found.Maybe)
		}
		found.Took, found.Maybe = time.Second, nil
		must(t, orm.Save(ctx, found))
		must(t, found.RefreshFromDB(ctx))
		if found.Took != time.Second || found.Maybe != nil {
			t.Errorf("after save %v %v", found.Took, found.Maybe)
		}
	}, testcase.WithModels(schema))
}
