package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/orm"
)

// ContentType identifies an installed model, the counterpart of Django's
// django_content_type table.
type ContentType struct {
	orm.Model
	AppLabel  string `foundry:"CharField,max_length=100,column=app_label"`
	ModelName string `foundry:"CharField,max_length=100,column=model"`
}

// Meta sets the Django-compatible table name.
func (ContentType) Meta() orm.Meta {
	return orm.Meta{TableName: "auth_content_type", Ordering: []string{"id"}}
}

func init() { _ = orm.TryRegister[ContentType]() }

// SyncPermissions creates content types and add/change/delete/view permissions
// for every registered model. It is idempotent and normally runs after
// migrations or auth.Install.
func SyncPermissions(ctx context.Context, connection db.DB) error {
	if connection == nil {
		return errs.ImproperlyConfigured("auth: SyncPermissions needs a connection")
	}
	return syncPermissions(ctx, connection)
}

func syncPermissions(ctx context.Context, connection orm.DatabaseHandle) error {
	if connection == nil {
		return errs.ImproperlyConfigured("auth: SyncPermissions needs a connection")
	}
	ctx = orm.WithDatabase(ctx, connection)
	if err := installTables(ctx, connection); err != nil {
		return err
	}
	for _, ops := range orm.Operations() {
		if err := syncModelPermissions(ctx, ops); err != nil {
			return err
		}
	}
	return nil
}

// syncModelPermissions creates the content type and permissions of one model.
func syncModelPermissions(ctx context.Context, ops *orm.Ops) error {
	appLabel := ops.AppLabel
	modelName := strings.ToLower(ops.Name)
	if appLabel == "" || modelName == "" {
		return nil
	}
	if _, err := orm.Objects[ContentType]().Filter("AppLabel", appLabel).Filter("ModelName", modelName).First(ctx); err != nil {
		if !isNotFound(err) {
			return err
		}
		if err := orm.Create(ctx, &ContentType{AppLabel: appLabel, ModelName: modelName}); err != nil {
			return fmt.Errorf("auth: create content type %s.%s: %w", appLabel, modelName, err)
		}
	}
	for _, action := range []string{"add", "change", "delete", "view"} {
		codename := action + "_" + modelName
		name := "Can " + action + " " + modelName
		existing, err := orm.Objects[Permission]().Filter("AppLabel", appLabel).Filter("Codename", codename).First(ctx)
		if err != nil {
			if !isNotFound(err) {
				return err
			}
			if err := orm.Create(ctx, &Permission{AppLabel: appLabel, Codename: codename, Name: name}); err != nil {
				return fmt.Errorf("auth: create permission %s: %w", codename, err)
			}
			continue
		}
		if existing.Name != name {
			existing.Name = name
			if err := orm.Save(ctx, existing); err != nil {
				return err
			}
		}
	}
	return nil
}

func isNotFound(err error) bool {
	return errors.Is(err, errs.ErrDoesNotExist)
}
