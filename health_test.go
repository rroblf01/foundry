package foundry_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3"
)

func TestHealthHandler(t *testing.T) {
	healthy := foundry.HealthHandler(func(context.Context) error { return nil })
	recorder := httptest.NewRecorder()
	healthy.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"status":"ok"`) {
		t.Fatalf("healthy = %d %s", recorder.Code, recorder.Body.String())
	}
	unhealthy := foundry.HealthHandler(func(context.Context) error { return errors.New("database down") })
	recorder = httptest.NewRecorder()
	unhealthy.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), "database down") {
		t.Fatalf("unhealthy = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestReadinessHandler(t *testing.T) {
	handler := foundry.ReadinessHandler(map[string]func(context.Context) error{
		"database": func(context.Context) error { return nil },
		"cache":    func(context.Context) error { return nil },
	})
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"status":"ready"`) {
		t.Fatalf("ready = %d %s", recorder.Code, recorder.Body.String())
	}
	handler = foundry.ReadinessHandler(map[string]func(context.Context) error{
		"database": func(context.Context) error { return errors.New("down") },
		"nil":      nil,
	})
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), `"status":"not_ready"`) ||
		!strings.Contains(recorder.Body.String(), "database") || !strings.Contains(recorder.Body.String(), "nil") {
		t.Fatalf("not ready = %d %s", recorder.Code, recorder.Body.String())
	}
	if foundry.LivenessHandler() == nil {
		t.Fatal("LivenessHandler is nil")
	}
}

func TestReadinessHandlerWithDrain(t *testing.T) {
	drain := foundry.NewDrain()
	handler := foundry.ReadinessHandlerWithDrain(map[string]func(context.Context) error{
		"database": func(context.Context) error { return nil },
	}, drain)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("before drain status = %d", recorder.Code)
	}
	drain.Start()
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if recorder.Code != http.StatusServiceUnavailable || !strings.Contains(recorder.Body.String(), `"draining"`) {
		t.Fatalf("draining status = %d body=%s", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/ready", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("draining POST status = %d", recorder.Code)
	}
}
