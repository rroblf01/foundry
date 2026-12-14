package foundry_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2"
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
