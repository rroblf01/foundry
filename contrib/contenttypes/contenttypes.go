// Package contenttypes implements Django's content-types framework: stable
// app/model identifiers used by generic relations.
package contenttypes

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/migrations"
	"github.com/rroblf01/foundry/v3/orm"
)

// ContentType identifies an installed model.
type ContentType struct {
	orm.Model
	AppLabel  string `foundry:"CharField,max_length=100,column=app_label"`
	ModelName string `foundry:"CharField,max_length=100,column=model"`
}

// Meta sets the Django-compatible table name.
func (ContentType) Meta() orm.Meta {
	return orm.Meta{TableName: "django_content_type", Ordering: []string{"id"}}
}

// Importing the package makes "migrate" create the content type table.
func init() {
	_ = orm.TryRegister[ContentType]()
	if schema, err := orm.SchemaFor[ContentType](); err == nil {
		migrations.RegisterModelPrerequisite(schema)
	}
}

// Install creates the content-type table and synchronises registered models.
func Install(ctx context.Context, connection db.DB) error {
	if connection == nil {
		return errs.ImproperlyConfigured("contenttypes: Install needs a connection")
	}
	schema, err := orm.SchemaFor[ContentType]()
	if err != nil {
		return err
	}
	operations := migrations.Detect([]orm.SchemaModel{schema}, migrations.NewState())
	if len(operations) > 0 {
		migration := &migrations.Migration{App: "contenttypes", Name: "0001_initial", Operations: operations}
		if _, err := migrations.Apply(ctx, connection, []*migrations.Migration{migration}); err != nil {
			return err
		}
	}
	return Sync(ctx, connection)
}

// Sync creates content types for every registered model. It is idempotent.
func Sync(ctx context.Context, connection db.DB) error {
	if connection == nil {
		return errs.ImproperlyConfigured("contenttypes: Sync needs a connection")
	}
	ctx = orm.WithDatabase(ctx, connection)
	for _, ops := range orm.Operations() {
		if ops.AppLabel == "" || ops.Name == "" {
			continue
		}
		if _, err := Get(ctx, ops.AppLabel, strings.ToLower(ops.Name)); err != nil {
			if !errors.Is(err, errs.ErrDoesNotExist) {
				return err
			}
			if err := orm.Create(ctx, &ContentType{AppLabel: ops.AppLabel, ModelName: strings.ToLower(ops.Name)}); err != nil {
				return fmt.Errorf("contenttypes: create %s.%s: %w", ops.AppLabel, ops.Name, err)
			}
		}
	}
	return nil
}

// Get looks up a content type by app label and model name (case-insensitive).
func Get(ctx context.Context, appLabel, modelName string) (*ContentType, error) {
	return orm.Objects[ContentType]().
		Filter("AppLabel", appLabel).
		Filter("ModelName", strings.ToLower(modelName)).
		First(ctx)
}

// ForModel returns the content type for a registered Go model.
func ForModel[T any](ctx context.Context) (*ContentType, error) {
	schema, err := orm.SchemaFor[T]()
	if err != nil {
		return nil, err
	}
	return Get(ctx, schema.AppLabel, schema.Name)
}
