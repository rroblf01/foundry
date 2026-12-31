package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/db"
)

// SlowQuery logs slow database operations, optionally captures EXPLAIN plans
// and warns about N+1 query patterns. It is intended for development and
// staging; when settings are configured it is skipped in production unless
// AllowInProduction is set.
type SlowQuery struct {
	// Threshold is the minimum duration logged as a slow query. Zero uses
	// 500ms; a negative value disables slow-query logging.
	Threshold time.Duration
	// NPlusOneThreshold is the number of repeated query shapes that triggers a
	// warning. Zero uses 10; a negative value disables N+1 detection.
	NPlusOneThreshold int
	// Logger receives structured logs. Nil uses slog.Default().
	Logger *slog.Logger
	// AllowInProduction enables the middleware when Debug is false.
	AllowInProduction bool
	// Explain optionally receives each slow event to capture an EXPLAIN plan.
	// Calls are rate-limited by ExplainInterval.
	Explain func(context.Context, db.QueryEvent) ([]string, error)
	// ExplainInterval bounds EXPLAIN calls. Zero uses one minute.
	ExplainInterval time.Duration
	// MaxTrackedShapes bounds memory used per request. Zero uses 256.
	MaxTrackedShapes int
}

var lastSlowQueryExplain atomic.Int64

func (m SlowQuery) Process(next http.Handler) http.Handler {
	if !m.AllowInProduction {
		if settings, ok := conf.Lookup(); ok && !settings.Debug {
			return next
		}
	}
	logger := m.Logger
	if logger == nil {
		logger = slog.Default()
	}
	slowThreshold := m.Threshold
	if slowThreshold == 0 {
		slowThreshold = 500 * time.Millisecond
	}
	nplus := m.NPlusOneThreshold
	if nplus == 0 {
		nplus = 10
	}
	maxShapes := m.MaxTrackedShapes
	if maxShapes <= 0 {
		maxShapes = 256
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tracker := &requestQueryTracker{
			slow:         m,
			logger:       logger,
			threshold:    slowThreshold,
			nplus:        nplus,
			maxShapes:    maxShapes,
			shapes:       make(map[string]*queryShapeStat),
			requestStart: time.Now(),
		}
		observe := tracker.observe
		if previous := db.ObserverFromContext(r.Context()); previous != nil {
			observe = func(event db.QueryEvent) {
				tracker.observe(event)
				previous(event)
			}
		}
		requestCtx := db.WithObserver(r.Context(), observe)
		tracker.ctx = requestCtx
		next.ServeHTTP(w, r.WithContext(requestCtx))
	})
}

type queryShapeStat struct {
	count    int
	duration time.Duration
	warned   bool
	distinct int
	seenKeys map[uint64]struct{}
}

type requestQueryTracker struct {
	slow         SlowQuery
	logger       *slog.Logger
	threshold    time.Duration
	nplus        int
	maxShapes    int
	requestStart time.Time
	ctx          context.Context
	explaining   atomic.Bool

	mu     sync.Mutex
	shapes map[string]*queryShapeStat
}

func (t *requestQueryTracker) observe(event db.QueryEvent) {
	switch event.Kind {
	case "query", "exec", "select":
	default:
		return
	}
	if t.explaining.Load() {
		return
	}
	sqlShape := db.RedactSQL(event.SQL)
	if t.threshold > 0 && event.Duration >= t.threshold {
		t.logSlow(event, sqlShape)
	}
	if t.nplus > 0 && (event.Kind == "query" || event.Kind == "select") && event.Error == "" {
		t.trackShape(event, sqlShape)
	}
}

func (t *requestQueryTracker) logSlow(event db.QueryEvent, sqlShape string) {
	fields := []any{
		"duration", event.Duration,
		"threshold", t.threshold,
		"kind", event.Kind,
		"model", event.Model,
		"table", event.Table,
		"rows", event.Rows,
		"rows_affected", event.RowsAffected,
		"pool_wait", event.PoolWait,
		"database", event.Database,
		"sql", sqlShape,
	}
	if event.Error != "" {
		fields = append(fields, "error", event.Error)
	}
	t.logger.Warn("slow query", fields...)
	if t.slow.Explain == nil || t.explaining.Load() {
		return
	}
	interval := t.slow.ExplainInterval
	if interval <= 0 {
		interval = time.Minute
	}
	now := time.Now().UnixNano()
	previous := lastSlowQueryExplain.Load()
	if previous != 0 && now-previous < interval.Nanoseconds() {
		return
	}
	if !lastSlowQueryExplain.CompareAndSwap(previous, now) {
		return
	}
	t.explaining.Store(true)
	defer t.explaining.Store(false)
	ctx := t.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	explainCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	plan, err := t.slow.Explain(explainCtx, event)
	if err != nil {
		t.logger.Warn("slow query explain failed", "sql", sqlShape, "error", err)
		return
	}
	if len(plan) > 0 {
		t.logger.Warn("slow query explain", "sql", sqlShape, "plan", strings.Join(plan, "\n"))
	}
}

func (t *requestQueryTracker) trackShape(event db.QueryEvent, sqlShape string) {
	key := sqlShape
	if key == "" {
		key = event.Table + "|" + event.Kind
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	stat := t.shapes[key]
	if stat == nil {
		if len(t.shapes) >= t.maxShapes {
			return
		}
		stat = &queryShapeStat{seenKeys: make(map[uint64]struct{})}
		t.shapes[key] = stat
	}
	stat.count++
	stat.duration += event.Duration
	if event.ArgsFingerprint != 0 && len(stat.seenKeys) < 16 {
		if _, seen := stat.seenKeys[event.ArgsFingerprint]; !seen {
			stat.seenKeys[event.ArgsFingerprint] = struct{}{}
			stat.distinct++
		}
	}
	if stat.count > t.nplus && !stat.warned {
		stat.warned = true
		t.logger.Warn("n+1 query detected",
			"count", stat.count,
			"threshold", t.nplus,
			"distinct_args", stat.distinct,
			"total_duration", stat.duration,
			"kind", event.Kind,
			"model", event.Model,
			"table", event.Table,
			"sql", key,
		)
	}
}
