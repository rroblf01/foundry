package orm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

// Loader is a request-scoped identity map and batching loader for one model.
// Create a new Loader per request (or per unit of work) and discard it when
// the request finishes; values are cached only for the lifetime of the Loader.
//
// Load and LoadMany coalesce concurrent requests for the same primary key and
// batch distinct keys into one IN query. Missing rows are returned as nil
// without an error (LoadMany omits them from its result map).
type Loader[T any] struct {
	// BatchWindow delays a pending batch briefly to collect concurrent Load
	// calls. Zero selects one millisecond; a negative duration disables the
	// delay and dispatches immediately.
	BatchWindow time.Duration
	// MaxBatch caps the number of primary keys queried in one batch. Zero
	// selects 100.
	MaxBatch int

	meta    *ModelMeta
	metaErr error
	field   *Field
	pkType  reflect.Type

	mu          sync.Mutex
	cache       map[string]*T
	inflight    map[string]*loaderCall[T]
	pending     []loaderPending[T]
	dispatching bool
}

type loaderCall[T any] struct {
	done  chan struct{}
	value *T
	err   error
}

type loaderPending[T any] struct {
	ctx  context.Context
	key  string
	id   any
	call *loaderCall[T]
}

// NewLoader returns a loader for model T. Models with a composite primary key
// are rejected when a load is attempted.
func NewLoader[T any]() *Loader[T] {
	meta, err := metaFor[T]()
	loader := &Loader[T]{meta: meta, metaErr: err}
	if err == nil {
		if len(meta.PK) != 1 {
			loader.metaErr = errs.ImproperlyConfigured("foundry: Loader requires a single-column primary key on %s", meta.GoType.Name())
		} else {
			loader.field = meta.PK[0]
			loader.pkType = loader.field.GoType
		}
	}
	return loader
}

func (l *Loader[T]) ensure() error {
	if l == nil {
		return errors.New("foundry: nil Loader")
	}
	return l.metaErr
}

func (l *Loader[T]) normalizeID(id any) (any, string, error) {
	if err := l.ensure(); err != nil {
		return nil, "", err
	}
	if id == nil {
		return nil, "", errs.ImproperlyConfigured("foundry: Loader id is nil")
	}
	target := reflect.New(l.pkType)
	if err := db.AssignOne(target.Interface(), id); err != nil {
		return nil, "", fmt.Errorf("foundry: Loader invalid primary key %v: %w", id, err)
	}
	value := target.Elem().Interface()
	return value, loaderKey(value), nil
}

func loaderKey(value any) string {
	switch typed := value.(type) {
	case string:
		return "s:" + typed
	case []byte:
		return "b:" + string(typed)
	case time.Time:
		return "t:" + typed.UTC().Format(time.RFC3339Nano)
	}
	return "v:" + fmt.Sprint(value)
}

func (l *Loader[T]) keyFromModel(item *T) (string, error) {
	if item == nil || l.field == nil {
		return "", errors.New("foundry: invalid loader item")
	}
	value := fieldAt(reflect.ValueOf(item).Elem(), l.field.Index)
	if !value.IsValid() {
		return "", errors.New("foundry: loader primary key is missing")
	}
	return loaderKey(value.Interface()), nil
}

func (l *Loader[T]) enqueue(ctx context.Context, id any) (*loaderCall[T], *T, error) {
	value, key, err := l.normalizeID(id)
	if err != nil {
		return nil, nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	l.mu.Lock()
	if item, ok := l.cache[key]; ok {
		l.mu.Unlock()
		return nil, item, nil
	}
	if call, ok := l.inflight[key]; ok {
		l.mu.Unlock()
		return call, nil, nil
	}
	call := &loaderCall[T]{done: make(chan struct{})}
	if l.inflight == nil {
		l.inflight = make(map[string]*loaderCall[T])
	}
	l.inflight[key] = call
	l.pending = append(l.pending, loaderPending[T]{ctx: ctx, key: key, id: value, call: call})
	if !l.dispatching {
		l.dispatching = true
		go l.dispatch()
	}
	l.mu.Unlock()
	return call, nil, nil
}

func (l *Loader[T]) wait(ctx context.Context, call *loaderCall[T]) (*T, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-call.done:
		return call.value, call.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Load returns the entity with the given primary key. It returns (nil, nil)
// when no row exists.
func (l *Loader[T]) Load(ctx context.Context, id any) (*T, error) {
	call, cached, err := l.enqueue(ctx, id)
	if err != nil {
		return nil, err
	}
	if cached != nil || call == nil {
		return cached, nil
	}
	return l.wait(ctx, call)
}

// LoadMany returns entities for the supplied primary keys keyed by the exact
// values passed in. Missing rows are omitted from the map. Duplicate ids are
// loaded once.
func (l *Loader[T]) LoadMany(ctx context.Context, ids []any) (map[any]*T, error) {
	if err := l.ensure(); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	out := make(map[any]*T, len(ids))
	type waitItem struct {
		id   any
		call *loaderCall[T]
	}
	waiters := make([]waitItem, 0, len(ids))
	for _, id := range ids {
		call, cached, err := l.enqueue(ctx, id)
		if err != nil {
			return nil, err
		}
		if cached != nil {
			out[id] = cached
			continue
		}
		if call != nil {
			waiters = append(waiters, waitItem{id: id, call: call})
		}
	}
	for _, waiter := range waiters {
		item, err := l.wait(ctx, waiter.call)
		if err != nil {
			return nil, err
		}
		if item != nil {
			out[waiter.id] = item
		}
	}
	return out, nil
}

func (l *Loader[T]) dispatch() {
	window := l.BatchWindow
	if window == 0 {
		window = time.Millisecond
	}
	for {
		if window > 0 {
			time.Sleep(window)
		}
		l.mu.Lock()
		if len(l.pending) == 0 {
			l.dispatching = false
			l.mu.Unlock()
			return
		}
		limit := l.MaxBatch
		if limit <= 0 {
			limit = 100
		}
		if len(l.pending) < limit {
			limit = len(l.pending)
		}
		batch := append([]loaderPending[T](nil), l.pending[:limit]...)
		l.pending = l.pending[limit:]
		l.mu.Unlock()
		l.execute(batch)
		l.mu.Lock()
		empty := len(l.pending) == 0
		if empty {
			l.dispatching = false
		}
		l.mu.Unlock()
		if empty {
			return
		}
	}
}

func (l *Loader[T]) execute(batch []loaderPending[T]) {
	if len(batch) == 0 {
		return
	}
	ctx := batch[0].ctx
	if ctx == nil {
		ctx = context.Background()
	}
	ids := make([]any, len(batch))
	for i, item := range batch {
		ids[i] = item.id
	}
	found := make(map[string]*T, len(batch))
	items, err := Objects[T]().Filter(l.field.GoName+"__in", ids).All(ctx)
	if err == nil {
		for i := range items {
			key, keyErr := l.keyFromModel(&items[i])
			if keyErr == nil {
				found[key] = &items[i]
			}
		}
	}
	l.mu.Lock()
	if err == nil {
		if l.cache == nil {
			l.cache = make(map[string]*T)
		}
		for _, item := range batch {
			if value, ok := found[item.key]; ok {
				l.cache[item.key] = value
				item.call.value = value
			}
		}
	} else {
		for _, item := range batch {
			item.call.err = err
		}
	}
	for _, item := range batch {
		if l.inflight[item.key] == item.call {
			delete(l.inflight, item.key)
		}
	}
	l.mu.Unlock()
	for _, item := range batch {
		close(item.call.done)
	}
}

// Prime stores an already-loaded entity in the loader cache.
func (l *Loader[T]) Prime(item *T) error {
	if err := l.ensure(); err != nil {
		return err
	}
	key, err := l.keyFromModel(item)
	if err != nil {
		return err
	}
	l.mu.Lock()
	if l.cache == nil {
		l.cache = make(map[string]*T)
	}
	l.cache[key] = item
	l.mu.Unlock()
	return nil
}

// Invalidate removes one primary key from the loader cache.
func (l *Loader[T]) Invalidate(id any) error {
	_, key, err := l.normalizeID(id)
	if err != nil {
		return err
	}
	l.mu.Lock()
	delete(l.cache, key)
	l.mu.Unlock()
	return nil
}

// Clear drops every cached entity. In-flight loads still deliver their result
// to current waiters and may repopulate the cache when they finish.
func (l *Loader[T]) Clear() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.cache = nil
	l.mu.Unlock()
}

// Len returns the number of cached entities.
func (l *Loader[T]) Len() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.cache)
}
