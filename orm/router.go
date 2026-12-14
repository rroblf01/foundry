package orm

import (
	"context"
	"reflect"
	"sync"
)

// Router chooses database aliases for models. Empty strings fall through to
// the next router; when no router matches, "default" is used.
type Router interface {
	DBForRead(model string) string
	DBForWrite(model string) string
}

var (
	routerMu sync.RWMutex
	routers  []Router
)

// RegisterRouter appends a router. Routers run in registration order.
func RegisterRouter(router Router) {
	if router == nil {
		return
	}
	routerMu.Lock()
	routers = append(routers, router)
	routerMu.Unlock()
}

// ResetRouters removes every router. It is intended for tests.
func ResetRouters() {
	routerMu.Lock()
	routers = nil
	routerMu.Unlock()
}

// ReadDatabaseFor resolves the read alias for a model table.
func ReadDatabaseFor(model string) string {
	routerMu.RLock()
	snapshot := append([]Router(nil), routers...)
	routerMu.RUnlock()
	for _, router := range snapshot {
		if alias := router.DBForRead(model); alias != "" {
			return alias
		}
	}
	return "default"
}

// WriteDatabaseFor resolves the write alias for a model table.
func WriteDatabaseFor(model string) string {
	routerMu.RLock()
	snapshot := append([]Router(nil), routers...)
	routerMu.RUnlock()
	for _, router := range snapshot {
		if alias := router.DBForWrite(model); alias != "" {
			return alias
		}
	}
	return "default"
}

// Routed applies the registered read router to this queryset.
func (qs *QuerySet[T]) Routed() *QuerySet[T] {
	if qs == nil || qs.meta == nil {
		return qs
	}
	return qs.Using(ReadDatabaseFor(qs.meta.Table))
}

// CreateRouted inserts a model using the registered write router.
func CreateRouted[T any](ctx context.Context, model *T) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.insertValue(ctx, reflect.ValueOf(model).Elem(), WriteDatabaseFor(meta.Table))
}

// SaveRouted inserts or updates a model using the registered write router.
func SaveRouted[T any](ctx context.Context, model *T) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.saveValue(ctx, reflect.ValueOf(model).Elem(), WriteDatabaseFor(meta.Table))
}

// DeleteRouted deletes a model using the registered write router.
func DeleteRouted[T any](ctx context.Context, model *T) error {
	meta, err := metaFor[T]()
	if err != nil {
		return err
	}
	return meta.deleteValue(ctx, reflect.ValueOf(model).Elem(), WriteDatabaseFor(meta.Table))
}
