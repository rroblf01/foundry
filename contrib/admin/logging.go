package admin

import (
	"context"

	"github.com/rroblf01/foundry/v3/contrib/auth"
)

func (admin *ModelAdmin) logAddition(ctx context.Context, user *auth.User, objectID int64, objectRepr string, snapshots ...map[string]any) error {
	if admin.Options.LogAddition != nil {
		return admin.Options.LogAddition(ctx, user, objectID, objectRepr)
	}
	return recordLogSnapshot(ctx, user, admin, "add", objectID, objectRepr, "", firstSnapshot(snapshots))
}

func (admin *ModelAdmin) logChange(ctx context.Context, user *auth.User, objectID int64, objectRepr, message string, snapshots ...map[string]any) error {
	if admin.Options.LogChange != nil {
		return admin.Options.LogChange(ctx, user, objectID, objectRepr, message)
	}
	return recordLogSnapshot(ctx, user, admin, "change", objectID, objectRepr, message, firstSnapshot(snapshots))
}

func (admin *ModelAdmin) logDeletion(ctx context.Context, user *auth.User, objectID int64, objectRepr string, snapshots ...map[string]any) error {
	if admin.Options.LogDeletion != nil {
		return admin.Options.LogDeletion(ctx, user, objectID, objectRepr)
	}
	return recordLogSnapshot(ctx, user, admin, "delete", objectID, objectRepr, "", firstSnapshot(snapshots))
}

func firstSnapshot(snapshots []map[string]any) map[string]any {
	if len(snapshots) == 0 {
		return nil
	}
	return snapshots[0]
}
