package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

func TestSlowQueryLogsRedactedArgsAndNPlusOne(t *testing.T) {
	var buffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	var explainCalls atomic.Int64
	middleware := SlowQuery{
		Threshold:         5 * time.Millisecond,
		NPlusOneThreshold: 2,
		AllowInProduction: true,
		Logger:            logger,
		ExplainInterval:   time.Nanosecond,
		Explain: func(context.Context, db.QueryEvent) ([]string, error) {
			explainCalls.Add(1)
			return []string{"Seq Scan on users"}, nil
		},
	}
	handler := middleware.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		db.Observe(ctx, db.QueryEvent{
			Kind: "query", Table: "users", Model: "User",
			SQL:      "SELECT * FROM users WHERE id = $1 AND token = 'super-secret-value'",
			ArgCount: 2, ArgsFingerprint: 11,
			Duration: 20 * time.Millisecond, Rows: 3, PoolWait: 2 * time.Millisecond,
		})
		for i := 0; i < 2; i++ {
			db.Observe(ctx, db.QueryEvent{
				Kind: "query", Table: "users", Model: "User",
				SQL:      "SELECT * FROM users WHERE id = $1 AND token = 'super-secret-value'",
				ArgCount: 2, ArgsFingerprint: uint64(12 + i),
				Duration: time.Millisecond, Rows: 1,
			})
		}
		w.WriteHeader(http.StatusOK)
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/users", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	output := buffer.String()
	if strings.Contains(output, "super-secret-value") {
		t.Fatalf("slow query log leaked argument: %s", output)
	}
	var slowEntry, nplusEntry, explainEntry map[string]any
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		switch entry["msg"] {
		case "slow query":
			slowEntry = entry
		case "n+1 query detected":
			nplusEntry = entry
		case "slow query explain":
			explainEntry = entry
		}
	}
	if slowEntry == nil {
		t.Fatalf("missing slow query log: %s", output)
	}
	if slowEntry["rows"] != float64(3) || slowEntry["duration"] == nil || slowEntry["table"] != "users" || slowEntry["model"] != "User" {
		t.Fatalf("slow query fields = %+v", slowEntry)
	}
	if !strings.Contains(slowEntry["sql"].(string), "?") {
		t.Fatalf("sql shape not redacted: %v", slowEntry["sql"])
	}
	if nplusEntry == nil || nplusEntry["count"] != float64(3) || nplusEntry["distinct_args"] != float64(3) {
		t.Fatalf("n+1 log = %+v output=%s", nplusEntry, output)
	}
	if explainEntry == nil || !strings.Contains(explainEntry["plan"].(string), "Seq Scan") || explainCalls.Load() != 1 {
		t.Fatalf("explain log = %+v calls=%d", explainEntry, explainCalls.Load())
	}
}

func TestSlowQueryProductionDisabled(t *testing.T) {
	// Without active settings the middleware runs; with Debug=false settings
	// configured it bypasses work unless AllowInProduction is set. This test
	// exercises the cheap direct path used when no settings are configured.
	var calls atomic.Int64
	handler := SlowQuery{Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if db.ObserverFromContext(r.Context()) == nil {
			t.Error("observer not installed")
		}
		calls.Add(1)
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

func TestSlowQueryExplainRateLimited(t *testing.T) {
	var buffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buffer, nil))
	var calls atomic.Int64
	middleware := SlowQuery{
		Threshold:         time.Nanosecond,
		NPlusOneThreshold: -1,
		AllowInProduction: true,
		Logger:            logger,
		ExplainInterval:   time.Hour,
		Explain: func(context.Context, db.QueryEvent) ([]string, error) {
			calls.Add(1)
			return []string{"plan"}, nil
		},
	}
	handler := middleware.Process(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := 0; i < 3; i++ {
			db.Observe(r.Context(), db.QueryEvent{
				Kind: "query", SQL: "SELECT 1", Duration: time.Millisecond, Rows: 1,
			})
		}
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if calls.Load() > 1 {
		t.Fatalf("explain calls = %d, want <= 1", calls.Load())
	}
}
