package auth

import (
	"context"
	"reflect"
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
		permissionSyncRunMu.Lock()
		clear(permissionSynced)
		permissionSyncRunMu.Unlock()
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
	// Never inside a transaction: MySQL commits it on any CREATE TABLE.
	// "migrate" and Install already cover the models known by then.
	if orm.InAtomic(ctx) {
		return nil
	}
	saved := reflect.TypeOf(sender)
	if !reflect.TypeOf(connection).Comparable() {
		return nil
	}
	key := syncedModel{connection, saved}
	permissionSyncRunMu.Lock()
	defer permissionSyncRunMu.Unlock()
	if permissionSynced[key] {
		return nil
	}
	for _, ops := range orm.Operations() {
		if ops.NewModel == nil || reflect.TypeOf(ops.NewModel()) != saved {
			continue
		}
		ctx = orm.WithDatabase(ctx, connection)
		if err := installTables(ctx, connection); err != nil {
			return err
		}
		if err := syncModelPermissions(ctx, ops); err != nil {
			return err
		}
		permissionSynced[key] = true
	}
	return nil
}

// syncedModel remembers, per connection, the models whose permissions exist, so
// that only the first save of each one pays for the check.
type syncedModel struct {
	connection orm.DatabaseHandle
	model      reflect.Type
}

// permissionSynced is guarded by permissionSyncRunMu.
var permissionSynced = map[syncedModel]bool{}
