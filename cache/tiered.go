package cache

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/v3/redis"
)

// TieredStats is a snapshot of a TieredCache.
type TieredStats struct {
	L1         CacheStats `json:"l1"`
	Entries    int        `json:"entries"`
	Bytes      int64      `json:"bytes"`
	Evictions  uint64     `json:"evictions"`
	Hits       uint64     `json:"hits"`
	L1Hits     uint64     `json:"l1Hits"`
	L2Hits     uint64     `json:"l2Hits"`
	Misses     uint64     `json:"misses"`
	Promotions uint64     `json:"promotions"`
	L2Errors   uint64     `json:"l2Errors"`
}

// TieredCache combines a local in-memory L1 cache with an optional L2 cache
// (typically RedisCache). L2 failures are ignored by default so requests fall
// back to L1/loader; set StrictL2 to propagate them.
type TieredCache struct {
	L1 *LocMemCache
	L2 Cache

	// Promote stores values fetched from L2 into L1.
	Promote bool
	// LocalTimeout caps the L1 entry lifetime. Zero uses the requested timeout.
	LocalTimeout time.Duration
	// StrictL2 propagates L2 errors instead of degrading to L1/loader.
	StrictL2 bool

	// InvalidationClient enables Pub/Sub invalidation between application
	// instances sharing the same L2. Delete/Set and their bulk variants publish
	// keys; SubscribeInvalidation deletes them from L1.
	InvalidationClient *redis.Client
	// InvalidationChannel defaults to "foundry:cache:invalidate".
	InvalidationChannel string

	// Distributed singleflight settings used by GetOrSet.
	LockClient *redis.Client
	LockTTL    time.Duration
	LockWait   time.Duration

	hits       atomic.Uint64
	l1Hits     atomic.Uint64
	l2Hits     atomic.Uint64
	misses     atomic.Uint64
	promotions atomic.Uint64
	l2Errors   atomic.Uint64
}

// NewTieredCache returns a tiered cache. A nil L1 creates a LocMemCache.
func NewTieredCache(l1 *LocMemCache, l2 Cache) *TieredCache {
	if l1 == nil {
		l1 = NewLocMemCache("")
	}
	return &TieredCache{L1: l1, L2: l2, Promote: true}
}

func (c *TieredCache) invalidateChannel() string {
	if c == nil || strings.TrimSpace(c.InvalidationChannel) == "" {
		return "foundry:cache:invalidate"
	}
	return c.InvalidationChannel
}

func (c *TieredCache) publish(keys ...string) {
	if c == nil || c.InvalidationClient == nil || len(keys) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, key := range keys {
		if key == "" {
			continue
		}
		_, _ = c.InvalidationClient.Do(ctx, "PUBLISH", c.invalidateChannel(), key)
	}
}

// Invalidation payloads that are not a key.
const (
	invalidateAll    = "\x00foundry:clear"
	invalidatePrefix = "\x00foundry:clear-prefix:"
)

func (c *TieredCache) invalidate(payload string) {
	if c.L1 == nil {
		return
	}
	ctx := context.Background()
	if payload == invalidateAll {
		_ = c.L1.Clear(ctx)
	} else if prefix, ok := strings.CutPrefix(payload, invalidatePrefix); ok {
		_ = c.L1.clearPrefix(ctx, prefix)
	} else {
		_ = c.L1.Delete(ctx, payload)
	}
}

// resubscribe retries with backoff until it succeeds, or returns nil once ctx
// ends or the client is closed.
func (c *TieredCache) resubscribe(ctx context.Context) *redis.PubSub {
	for delay := 50 * time.Millisecond; ; delay = min(2*delay, 5*time.Second) {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		subscription, err := c.InvalidationClient.Subscribe(ctx, c.invalidateChannel())
		if err == nil {
			return subscription
		}
		if errors.Is(err, redis.ErrClosed) {
			return nil
		}
	}
}

// SubscribeInvalidation starts a Pub/Sub goroutine which deletes invalidated
// keys from L1. It reconnects after errors, emptying L1 because messages may
// have been missed. The returned function stops it and waits for the goroutine.
func (c *TieredCache) SubscribeInvalidation(ctx context.Context) (func(), error) {
	if c == nil || c.InvalidationClient == nil {
		return nil, errors.New("cache: tiered cache has no invalidation client")
	}
	subscription, err := c.InvalidationClient.Subscribe(ctx, c.invalidateChannel())
	if err != nil {
		return nil, err
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		current := subscription
		for {
			message, err := current.Receive(cancelCtx)
			if err == nil {
				c.invalidate(string(message.Payload))
				continue
			}
			_ = current.Close()
			if cancelCtx.Err() != nil {
				return
			}
			if current = c.resubscribe(cancelCtx); current == nil {
				return
			}
			if c.L2 != nil {
				c.invalidate(invalidateAll)
			}
		}
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
	return stop, nil
}

// unknownTTLPromotion caps how long L1 keeps a value whose remaining lifetime
// L2 cannot report, unless LocalTimeout says otherwise.
const unknownTTLPromotion = 5 * time.Second

// promote copies a value read from L2 into L1 without outliving the L2 entry.
func (c *TieredCache) promote(ctx context.Context, key string, value any) {
	if !c.Promote || c.L1 == nil {
		return
	}
	var ttl time.Duration
	known := false
	if reader, ok := c.L2.(ttlReader); ok {
		ttl, known = reader.remainingTTL(ctx, key)
	}
	limit := c.LocalTimeout
	var timeout time.Duration
	switch {
	case !known:
		timeout = unknownTTLPromotion
		if limit > 0 {
			timeout = limit
		}
	case ttl == 0:
		return
	case ttl < 0:
		timeout = c.localTimeout(0)
	default:
		if limit <= 0 {
			limit = c.L1.DefaultTimeout
		}
		timeout = ttl
		if limit > 0 {
			timeout = min(ttl, limit)
		}
	}
	_ = c.L1.Set(ctx, key, value, timeout)
	c.promotions.Add(1)
}

func (c *TieredCache) localTimeout(timeout time.Duration) time.Duration {
	if c.LocalTimeout > 0 {
		if timeout <= 0 || timeout > c.LocalTimeout {
			return c.LocalTimeout
		}
	}
	return timeout
}

func (c *TieredCache) recordL2Error(err error) error {
	if err == nil {
		return nil
	}
	c.l2Errors.Add(1)
	if c.StrictL2 {
		return err
	}
	return nil
}

// Get implements Cache.
func (c *TieredCache) Get(ctx context.Context, key string) (any, bool) {
	if c == nil {
		return nil, false
	}
	if c.L1 != nil {
		if value, ok := c.L1.Get(ctx, key); ok {
			c.hits.Add(1)
			c.l1Hits.Add(1)
			return value, true
		}
	}
	if c.L2 != nil {
		value, ok, err := func() (any, bool, error) {
			value, ok := c.L2.Get(ctx, key)
			return value, ok, nil
		}()
		if err != nil {
			_ = c.recordL2Error(err)
		} else if ok {
			c.hits.Add(1)
			c.l2Hits.Add(1)
			c.promote(ctx, key, value)
			return value, true
		}
	}
	c.misses.Add(1)
	return nil, false
}

// Set implements Cache.
func (c *TieredCache) Set(ctx context.Context, key string, value any, timeout time.Duration) error {
	if c == nil {
		return nil
	}
	if c.L1 != nil {
		_ = c.L1.Set(ctx, key, value, c.localTimeout(timeout))
	}
	var err error
	if c.L2 != nil {
		err = c.recordL2Error(c.L2.Set(ctx, key, value, timeout))
	}
	c.publish(key)
	return err
}

// Add implements Cache. The L2 backend is authoritative when configured.
func (c *TieredCache) Add(ctx context.Context, key string, value any, timeout time.Duration) (bool, error) {
	if c == nil {
		return false, nil
	}
	if c.L2 != nil {
		added, err := c.L2.Add(ctx, key, value, timeout)
		if err != nil {
			if strictErr := c.recordL2Error(err); strictErr != nil {
				return false, strictErr
			}
			if c.L1 == nil {
				return false, nil
			}
			return c.L1.Add(ctx, key, value, c.localTimeout(timeout))
		}
		if added {
			if c.L1 != nil {
				_ = c.L1.Set(ctx, key, value, c.localTimeout(timeout))
			}
			c.publish(key)
		}
		return added, nil
	}
	if c.L1 == nil {
		return false, nil
	}
	added, err := c.L1.Add(ctx, key, value, c.localTimeout(timeout))
	if added {
		c.publish(key)
	}
	return added, err
}

// Delete implements Cache.
func (c *TieredCache) Delete(ctx context.Context, key string) error {
	if c == nil {
		return nil
	}
	if c.L1 != nil {
		_ = c.L1.Delete(ctx, key)
	}
	var err error
	if c.L2 != nil {
		err = c.recordL2Error(c.L2.Delete(ctx, key))
	}
	c.publish(key)
	return err
}

// GetMany implements Cache.
func (c *TieredCache) GetMany(ctx context.Context, keys []string) (map[string]any, error) {
	out := make(map[string]any, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	missing := make([]string, 0, len(keys))
	if c.L1 != nil {
		values, _ := c.L1.GetMany(ctx, keys)
		for _, key := range keys {
			if value, ok := values[key]; ok {
				out[key] = value
				c.hits.Add(1)
				c.l1Hits.Add(1)
			} else {
				missing = append(missing, key)
			}
		}
	} else {
		missing = append(missing, keys...)
	}
	if len(missing) > 0 && c.L2 != nil {
		values, err := c.L2.GetMany(ctx, missing)
		if err != nil {
			if strictErr := c.recordL2Error(err); strictErr != nil {
				return out, strictErr
			}
		} else {
			for _, key := range missing {
				if value, ok := values[key]; ok {
					out[key] = value
					c.hits.Add(1)
					c.l2Hits.Add(1)
					c.promote(ctx, key, value)
				} else {
					c.misses.Add(1)
				}
			}
		}
	}
	return out, nil
}

// SetMany implements Cache.
func (c *TieredCache) SetMany(ctx context.Context, values map[string]any, timeout time.Duration) error {
	if len(values) == 0 {
		return nil
	}
	if c.L1 != nil {
		_ = c.L1.SetMany(ctx, values, c.localTimeout(timeout))
	}
	var err error
	if c.L2 != nil {
		err = c.recordL2Error(c.L2.SetMany(ctx, values, timeout))
	}
	for key := range values {
		c.publish(key)
	}
	return err
}

// DeleteMany implements Cache.
func (c *TieredCache) DeleteMany(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	if c.L1 != nil {
		_ = c.L1.DeleteMany(ctx, keys)
	}
	var err error
	if c.L2 != nil {
		err = c.recordL2Error(c.L2.DeleteMany(ctx, keys))
	}
	c.publish(keys...)
	return err
}

// Has implements Cache.
func (c *TieredCache) Has(ctx context.Context, key string) bool {
	if c == nil {
		return false
	}
	if c.L1 != nil && c.L1.Has(ctx, key) {
		return true
	}
	if c.L2 != nil {
		has := c.L2.Has(ctx, key)
		if has && c.Promote && c.L1 != nil {
			if value, ok := c.L2.Get(ctx, key); ok {
				c.promote(ctx, key, value)
			}
		}
		return has
	}
	return false
}

// Touch implements Cache.
func (c *TieredCache) Touch(ctx context.Context, key string, timeout time.Duration) bool {
	if c == nil {
		return false
	}
	if c.L2 != nil {
		if c.L2.Touch(ctx, key, timeout) {
			if c.L1 != nil {
				c.L1.Touch(ctx, key, c.localTimeout(timeout))
			}
			c.publish(key)
			return true
		}
		if c.StrictL2 {
			return false
		}
	}
	if c.L1 != nil {
		return c.L1.Touch(ctx, key, c.localTimeout(timeout))
	}
	return false
}

func (c *TieredCache) increment(ctx context.Context, key string, delta int64) (int64, error) {
	if c == nil {
		return 0, errors.New("cache: nil tiered cache")
	}
	if c.L2 != nil {
		var value int64
		var err error
		if delta >= 0 {
			value, err = c.L2.Incr(ctx, key, delta)
		} else {
			value, err = c.L2.Decr(ctx, key, -delta)
		}
		if err == nil {
			if c.L1 != nil {
				_ = c.L1.Delete(ctx, key)
			}
			c.publish(key)
			return value, nil
		}
		// A wrong value type is not an outage: counting in L1 would diverge.
		if errors.Is(err, ErrNotInteger) {
			return 0, err
		}
		if strictErr := c.recordL2Error(err); strictErr != nil {
			return 0, strictErr
		}
	}
	if c.L1 == nil {
		return 0, errors.New("cache: tiered cache has no backend")
	}
	if delta >= 0 {
		return c.L1.Incr(ctx, key, delta)
	}
	return c.L1.Decr(ctx, key, -delta)
}

// Incr implements Cache.
func (c *TieredCache) Incr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, delta)
}

// Decr implements Cache.
func (c *TieredCache) Decr(ctx context.Context, key string, delta int64) (int64, error) {
	return c.increment(ctx, key, -delta)
}

// IncrementWindow implements WindowCounter, forwarding to an L2 WindowCounter
// when available and removing any stale L1 value.
func (c *TieredCache) IncrementWindow(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	if c != nil && c.L2 != nil {
		if counter, ok := c.L2.(WindowCounter); ok {
			value, err := counter.IncrementWindow(ctx, key, delta, ttl)
			if err == nil {
				if c.L1 != nil {
					_ = c.L1.Delete(ctx, key)
				}
				c.publish(key)
				return value, nil
			}
			if errors.Is(err, ErrNotInteger) {
				return 0, err
			}
			if strictErr := c.recordL2Error(err); strictErr != nil {
				return 0, strictErr
			}
		} else {
			value, err := IncrementWindow(ctx, c.L2, key, delta, ttl)
			if err == nil {
				if c.L1 != nil {
					_ = c.L1.Delete(ctx, key)
				}
				c.publish(key)
				return value, nil
			}
			if errors.Is(err, ErrNotInteger) {
				return 0, err
			}
			if strictErr := c.recordL2Error(err); strictErr != nil {
				return 0, strictErr
			}
		}
	}
	if c == nil || c.L1 == nil {
		return 0, errors.New("cache: tiered cache has no backend")
	}
	return IncrementWindow(ctx, c.L1, key, delta, ttl)
}

// Clear implements Cache.
func (c *TieredCache) Clear(ctx context.Context) error {
	if c == nil {
		return nil
	}
	if c.L1 != nil {
		_ = c.L1.Clear(ctx)
	}
	var err error
	if c.L2 != nil {
		err = c.recordL2Error(c.L2.Clear(ctx))
	}
	c.publish(invalidateAll)
	return err
}

func (c *TieredCache) clearPrefix(ctx context.Context, prefix string) error {
	if c.L1 != nil {
		_ = c.L1.clearPrefix(ctx, prefix)
	}
	var err error
	if c.L2 != nil {
		err = clearPrefix(ctx, c.L2, prefix)
		if !errors.Is(err, ErrClearUnsupported) {
			err = c.recordL2Error(err)
		}
	}
	c.publish(invalidatePrefix + prefix)
	return err
}

// Stats returns tiered cache counters.
func (c *TieredCache) Stats() TieredStats {
	if c == nil {
		return TieredStats{}
	}
	stats := TieredStats{
		Hits:       c.hits.Load(),
		L1Hits:     c.l1Hits.Load(),
		L2Hits:     c.l2Hits.Load(),
		Misses:     c.misses.Load(),
		Promotions: c.promotions.Load(),
		L2Errors:   c.l2Errors.Load(),
	}
	if c.L1 != nil {
		stats.L1 = c.L1.Stats()
		stats.Entries = stats.L1.Entries
		stats.Bytes = stats.L1.Bytes
		stats.Evictions = stats.L1.Evictions
	}
	return stats
}

// GetOrSetDistributed returns the cached value or computes it once across
// instances using a Redis lock when LockClient is configured. Local in-flight
// calls are still coalesced first.
func (c *TieredCache) GetOrSetDistributed(ctx context.Context, key string, timeout time.Duration, compute func() (any, error)) (any, error) {
	return GetOrSetDistributed(ctx, c, key, timeout, compute)
}

func (c *TieredCache) distributedGetOrSet(ctx context.Context, key string, timeout time.Duration, compute func() (any, error)) (any, error) {
	if c == nil || c.LockClient == nil {
		return getOrSetLocal(ctx, c, key, timeout, compute)
	}
	lockTTL := c.LockTTL
	if lockTTL <= 0 {
		lockTTL = 30 * time.Second
	}
	lockWait := c.LockWait
	if lockWait <= 0 {
		lockWait = 2 * time.Second
	}
	load := func() (any, error) {
		deadline := time.Now().Add(lockWait)
		for {
			if value, ok := c.Get(ctx, key); ok {
				return value, nil
			}
			lock, acquired, err := c.LockClient.TryLock(ctx, "foundry:cache:lock:"+key, lockTTL)
			if err == nil && acquired {
				defer func() { _, _ = lock.Unlock(context.Background()) }()
				if value, ok := c.Get(ctx, key); ok {
					return value, nil
				}
				value, computeErr := compute()
				if computeErr != nil {
					return nil, computeErr
				}
				if setErr := c.Set(ctx, key, value, timeout); setErr != nil && c.StrictL2 {
					return nil, setErr
				}
				return value, nil
			}
			if err != nil {
				// Redis unavailable: compute locally and degrade to L1/L2.
				value, computeErr := compute()
				if computeErr != nil {
					return nil, computeErr
				}
				if setErr := c.Set(ctx, key, value, timeout); setErr != nil && c.StrictL2 {
					return nil, setErr
				}
				return value, nil
			}
			if !time.Now().Before(deadline) {
				value, computeErr := compute()
				if computeErr != nil {
					return nil, computeErr
				}
				if setErr := c.Set(ctx, key, value, timeout); setErr != nil && c.StrictL2 {
					return nil, setErr
				}
				return value, nil
			}
			timer := time.NewTimer(20 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return getOrSetLocalWithLoad(ctx, c, key, load)
}
