package observability

import (
	"encoding/json"
	"net/http"
	"reflect"
	"runtime"
	"time"

	"github.com/rroblf01/foundry/v3/internal/buildinfo"
)

// StatsOptions configures the JSON diagnostics endpoint. Providers are any
// values whose Stats() method returns a struct or map (for example
// *postgres.Pool, *mysql.Pool, *cache.LocMemCache or *middleware.MetricsRegistry).
type StatsOptions struct {
	Databases map[string]any
	Caches    map[string]any
	Metrics   map[string]any
	Extra     map[string]func() any
	// Authorize optionally restricts access to the endpoint. Returning false
	// yields 403 Forbidden.
	Authorize func(*http.Request) bool
}

// RuntimeStats is a snapshot of Go runtime memory and GC state.
type RuntimeStats struct {
	Version        string    `json:"version"`
	Now            time.Time `json:"now"`
	Goroutines     int       `json:"goroutines"`
	NumCPU         int       `json:"numCPU"`
	GOMAXPROCS     int       `json:"gomaxprocs"`
	Alloc          uint64    `json:"alloc"`
	HeapAlloc      uint64    `json:"heapAlloc"`
	HeapInuse      uint64    `json:"heapInuse"`
	HeapIdle       uint64    `json:"heapIdle"`
	HeapReleased   uint64    `json:"heapReleased"`
	HeapObjects    uint64    `json:"heapObjects"`
	Sys            uint64    `json:"sys"`
	StackInuse     uint64    `json:"stackInuse"`
	GCCount        uint32    `json:"gcCount"`
	GCPauseTotalNs uint64    `json:"gcPauseTotalNs"`
	NumGCForced    uint32    `json:"numForcedGC"`
}

// StatsSnapshot is returned by CollectStats and StatsHandler.
type StatsSnapshot struct {
	Runtime   RuntimeStats              `json:"runtime"`
	Databases map[string]map[string]any `json:"databases,omitempty"`
	Caches    map[string]map[string]any `json:"caches,omitempty"`
	Metrics   map[string]map[string]any `json:"metrics,omitempty"`
	Extra     map[string]any            `json:"extra,omitempty"`
}

// CollectStats gathers runtime, pool, cache and custom statistics.
func CollectStats(options StatsOptions) StatsSnapshot {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	snapshot := StatsSnapshot{
		Runtime: RuntimeStats{
			Version:        buildinfo.Version,
			Now:            time.Now().UTC(),
			Goroutines:     runtime.NumGoroutine(),
			NumCPU:         runtime.NumCPU(),
			GOMAXPROCS:     runtime.GOMAXPROCS(0),
			Alloc:          mem.Alloc,
			HeapAlloc:      mem.HeapAlloc,
			HeapInuse:      mem.HeapInuse,
			HeapIdle:       mem.HeapIdle,
			HeapReleased:   mem.HeapReleased,
			HeapObjects:    mem.HeapObjects,
			Sys:            mem.Sys,
			StackInuse:     mem.StackInuse,
			GCCount:        mem.NumGC,
			GCPauseTotalNs: mem.PauseTotalNs,
			NumGCForced:    mem.NumForcedGC,
		},
		Databases: collectProviders(options.Databases),
		Caches:    collectProviders(options.Caches),
		Metrics:   collectProviders(options.Metrics),
	}
	if len(options.Extra) > 0 {
		snapshot.Extra = make(map[string]any, len(options.Extra))
		for name, provider := range options.Extra {
			if provider != nil {
				snapshot.Extra[name] = provider()
			}
		}
	}
	return snapshot
}

func collectProviders(providers map[string]any) map[string]map[string]any {
	if len(providers) == 0 {
		return nil
	}
	out := make(map[string]map[string]any, len(providers))
	for name, provider := range providers {
		if stats := providerStats(provider); stats != nil {
			out[name] = stats
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func providerStats(provider any) map[string]any {
	if provider == nil {
		return nil
	}
	value := reflect.ValueOf(provider)
	if value.Kind() == reflect.Pointer && value.IsNil() {
		return nil
	}
	method := value.MethodByName("Stats")
	if !method.IsValid() || method.Type().NumIn() != 0 || method.Type().NumOut() != 1 {
		return nil
	}
	result := method.Call(nil)[0].Interface()
	if result == nil {
		return nil
	}
	if typed, ok := result.(map[string]any); ok {
		return typed
	}
	if typed, ok := result.(map[string]uint64); ok {
		out := make(map[string]any, len(typed))
		for key, value := range typed {
			out[key] = value
		}
		return out
	}
	data, err := json.Marshal(result)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil
	}
	return out
}

// StatsHandler returns an HTTP handler exposing a JSON diagnostics snapshot.
// Mount it on a protected route; it never caches and includes no secrets.
func StatsHandler(options StatsOptions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if options.Authorize != nil && !options.Authorize(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		snapshot := CollectStats(options)
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		_ = encoder.Encode(snapshot)
	})
}
