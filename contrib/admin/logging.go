package admin

import (
	"context"

	"github.com/rroblf01/foundry/contrib/auth"
)

func (admin *ModelAdmin) logAddition(ctx context.Context, user *auth.User, objectID int64, objectRepr string) error {
	if admin.Options.LogAddition != nil {
		return admin.Options.LogAddition(ctx, user, objectID, objectRepr)
	}
	return recordLog(ctx, user, admin, "add", objectID, objectRepr, "")
}

func (admin *ModelAdmin) logChange(ctx context.Context, user *auth.User, objectID int64, objectRepr, message string) error {
	if admin.Options.LogChange != nil {
		return admin.Options.LogChange(ctx, user, objectID, objectRepr, message)
	}
	return recordLog(ctx, user, admin, "change", objectID, objectRepr, message)
}

func (admin *ModelAdmin) logDeletion(ctx context.Context, user *auth.User, objectID int64, objectRepr string) error {
	if admin.Options.LogDeletion != nil {
		return admin.Options.LogDeletion(ctx, user, objectID, objectRepr)
	}
	return recordLog(ctx, user, admin, "delete", objectID, objectRepr, "")
}
