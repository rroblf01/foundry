package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestDrainLifecycleAndMiddleware(t *testing.T) {
	var nilDrain *Drain
	if nilDrain.Draining() || nilDrain.Done() != nil {
		t.Fatal("nil drain reported active state")
	}
	nilDrain.Start()
	nilDrain.OnStart(func() { t.Fatal("nil drain hook ran") })

	drain := NewDrain()
	if drain.Draining() {
		t.Fatal("new drain already draining")
	}
	var hooks atomic.Int64
	drain.OnStart(func() { hooks.Add(1) })
	drain.OnStart(func() { hooks.Add(1) })
	var seen bool
	handler := drain.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		done := DrainDone(r.Context())
		if done == nil {
			t.Error("drain channel missing from request")
			return
		}
		select {
		case <-done:
			seen = true
		default:
		}
		w.WriteHeader(http.StatusOK)
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if seen || recorder.Code != http.StatusOK {
		t.Fatalf("before drain seen=%v status=%d", seen, recorder.Code)
	}
	drain.Start()
	drain.Start()
	if !drain.Draining() || hooks.Load() != 2 {
		t.Fatalf("draining=%v hooks=%d", drain.Draining(), hooks.Load())
	}
	select {
	case <-drain.Done():
	default:
		t.Fatal("Done not closed after Start")
	}
	// Hook added after start runs immediately.
	drain.OnStart(func() { hooks.Add(1) })
	if hooks.Load() != 3 {
		t.Fatalf("late hook count = %d", hooks.Load())
	}
	ctx := drain.WithContext(context.Background())
	select {
	case <-DrainDone(ctx):
	default:
		t.Fatal("WithContext did not attach drain channel")
	}
}

func TestDrainDoneWithoutContext(t *testing.T) {
	if DrainDone(context.Background()) != nil {
		t.Fatal("expected nil drain channel")
	}
	if DrainDone(nil) != nil {
		t.Fatal("expected nil drain channel for nil context")
	}
}
