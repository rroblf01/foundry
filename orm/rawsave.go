package orm

import (
	"context"

	"github.com/rroblf01/foundry/v3/db"
)

type rawSaveKey struct{}

// WithRawSave makes the saves made with the returned context store the values
// they are given, like Django's save_base(raw=True), which loaddata uses:
// defaults do not replace zero values, and auto_now and auto_now_add only fill
// timestamps that are empty.
func WithRawSave(ctx context.Context) context.Context {
	return context.WithValue(ctx, rawSaveKey{}, true)
}

func isRawSave(ctx context.Context) bool {
	raw, _ := ctx.Value(rawSaveKey{}).(bool)
	return raw
}

// ApplyDefaults sets the fields of a new model that declare a default, for
// code that fills the rest and then saves it raw.
func ApplyDefaults(model any) error {
	value, meta, err := valueAndMeta(model)
	if err != nil {
		return err
	}
	for _, field := range meta.Fields {
		if field.PrimaryKey || !field.HasDefault {
			continue
		}
		if target := fieldAt(value, field.Index); target.IsZero() {
			if err := db.AssignOne(target.Addr().Interface(), field.Default); err != nil {
				return err
			}
		}
	}
	return nil
}
