package auth

import (
	"context"
	"sync"

	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/signals"
)

var (
	permissionSyncStateMu    sync.Mutex
	permissionSyncRunMu      sync.Mutex
	permissionSyncDisconnect func()
)

// ConnectPermissionSync connects model post-save signals to permission
// synchronization. It is idempotent; Install calls it automatically.
func ConnectPermissionSync() {
	permissionSyncStateMu.Lock()
	defer permissionSyncStateMu.Unlock()
	if permissionSyncDisconnect != nil {
		return
	}
	permissionSyncDisconnect = signals.PostSave.Connect(syncPermissionsOnSave)
}

// DisconnectPermissionSync removes the post-save permission receiver. It is
// mainly useful for tests and embedding.
func DisconnectPermissionSync() {
	permissionSyncStateMu.Lock()
	defer permissionSyncStateMu.Unlock()
	if permissionSyncDisconnect != nil {
		permissionSyncDisconnect()
		permissionSyncDisconnect = nil
	}
}

func syncPermissionsOnSave(sender any, kwargs map[string]any) error {
	switch sender.(type) {
	case *ContentType, *Permission, *Group, *User:
		return nil
	}
	connection, _ := kwargs["connection"].(orm.DatabaseHandle)
	if connection == nil {
		return nil
	}
	ctx, _ := kwargs["context"].(context.Context)
	if ctx == nil {
		ctx = context.Background()
	}
	permissionSyncRunMu.Lock()
	defer permissionSyncRunMu.Unlock()
	return syncPermissions(orm.WithDatabase(ctx, connection), connection)
}
