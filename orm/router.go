package orm

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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

// ReadReplicaRouter routes reads to healthy replicas and writes to Primary.
// Recent writes for a model, or contexts marked with WithPrimaryRead, route
// back to Primary for read-after-write consistency.
type ReadReplicaRouter struct {
	Primary        string
	Replicas       []string
	ReadAfterWrite time.Duration
	// HealthCheck reports whether a replica alias is usable. Nil treats every
	// replica as healthy.
	HealthCheck func(alias string) bool
	// HealthTTL caches HealthCheck results. Zero defaults to 5 seconds.
	HealthTTL time.Duration

	mu        sync.Mutex
	lastWrite map[string]time.Time
	health    map[string]healthCacheEntry
	next      atomic.Uint64
}

type healthCacheEntry struct {
	healthy bool
	checked time.Time
}

// NewReadReplicaRouter builds a router with primary and replica aliases.
func NewReadReplicaRouter(primary string, replicas ...string) *ReadReplicaRouter {
	if strings.TrimSpace(primary) == "" {
		primary = "default"
	}
	return &ReadReplicaRouter{
		Primary:        primary,
		Replicas:       append([]string(nil), replicas...),
		ReadAfterWrite: time.Second,
		HealthTTL:      5 * time.Second,
	}
}

func (r *ReadReplicaRouter) primaryAlias() string {
	if r == nil || strings.TrimSpace(r.Primary) == "" {
		return "default"
	}
	return r.Primary
}

// PrimaryAlias returns the write alias. It lets transactions start on the
// primary even when no model is known yet.
func (r *ReadReplicaRouter) PrimaryAlias() string { return r.primaryAlias() }

// DBForWrite records the write time and routes to the primary alias.
func (r *ReadReplicaRouter) DBForWrite(model string) string {
	if r == nil {
		return "default"
	}
	if r.ReadAfterWrite > 0 {
		r.mu.Lock()
		if r.lastWrite == nil {
			r.lastWrite = make(map[string]time.Time)
		}
		r.lastWrite[model] = time.Now()
		r.mu.Unlock()
	}
	return r.primaryAlias()
}

func (r *ReadReplicaRouter) recentlyWritten(model string) bool {
	if r == nil || r.ReadAfterWrite <= 0 {
		return false
	}
	r.mu.Lock()
	written := r.lastWrite[model]
	r.mu.Unlock()
	return !written.IsZero() && time.Since(written) < r.ReadAfterWrite
}

func (r *ReadReplicaRouter) replicaHealthy(alias string) bool {
	if r == nil || r.HealthCheck == nil {
		return true
	}
	ttl := r.HealthTTL
	if ttl <= 0 {
		ttl = 5 * time.Second
	}
	now := time.Now()
	r.mu.Lock()
	if cached, ok := r.health[alias]; ok && now.Sub(cached.checked) < ttl {
		r.mu.Unlock()
		return cached.healthy
	}
	r.mu.Unlock()
	healthy := r.HealthCheck(alias)
	r.mu.Lock()
	if r.health == nil {
		r.health = make(map[string]healthCacheEntry)
	}
	r.health[alias] = healthCacheEntry{healthy: healthy, checked: now}
	r.mu.Unlock()
	return healthy
}

// DBForRead picks a healthy replica unless a recent write requires primary.
func (r *ReadReplicaRouter) DBForRead(model string) string {
	return r.DBForReadContext(context.Background(), model)
}

// DBForReadContext implements context-aware read routing.
func (r *ReadReplicaRouter) DBForReadContext(ctx context.Context, model string) string {
	if r == nil {
		return "default"
	}
	if ctx != nil {
		if primary, _ := ctx.Value(primaryReadKey{}).(bool); primary {
			return r.primaryAlias()
		}
	}
	if r.recentlyWritten(model) {
		return r.primaryAlias()
	}
	if len(r.Replicas) == 0 {
		return r.primaryAlias()
	}
	start := int(r.next.Add(1)-1) % len(r.Replicas)
	for offset := 0; offset < len(r.Replicas); offset++ {
		alias := r.Replicas[(start+offset)%len(r.Replicas)]
		if r.replicaHealthy(alias) {
			return alias
		}
	}
	return r.primaryAlias()
}

// InvalidateHealth clears cached replica health results.
func (r *ReadReplicaRouter) InvalidateHealth() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.health = nil
	r.mu.Unlock()
}

type primaryReadKey struct{}

// WithPrimaryRead marks ctx so ReadReplicaRouter and RoutedContext choose the
// primary alias for subsequent reads.
func WithPrimaryRead(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, primaryReadKey{}, true)
}

// ReadDatabaseForContext resolves a read alias using context-aware routers.
func ReadDatabaseForContext(ctx context.Context, model string) string {
	routerMu.RLock()
	snapshot := append([]Router(nil), routers...)
	routerMu.RUnlock()
	for _, router := range snapshot {
		if contextRouter, ok := router.(interface {
			DBForReadContext(context.Context, string) string
		}); ok {
			if alias := contextRouter.DBForReadContext(ctx, model); alias != "" {
				return alias
			}
			continue
		}
		if alias := router.DBForRead(model); alias != "" {
			return alias
		}
	}
	return "default"
}

// RoutedContext applies context-aware read routing to this queryset.
func (qs *QuerySet[T]) RoutedContext(ctx context.Context) *QuerySet[T] {
	if qs == nil || qs.meta == nil {
		return qs
	}
	return qs.Using(ReadDatabaseForContext(ctx, qs.meta.Table))
}
