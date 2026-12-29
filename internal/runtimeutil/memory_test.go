package runtimeutil

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestApplyCgroupMemoryLimitV2AndV1(t *testing.T) {
	root := t.TempDir()
	limitFile := filepath.Join(root, "memory.max")
	if err := os.WriteFile(limitFile, []byte("104857600\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var applied int64
	result := ApplyCgroupMemoryLimitFrom(root, func(string) string { return "" }, func(limit int64) int64 {
		if limit < 0 {
			return math.MaxInt64
		}
		applied = limit
		return limit
	})
	if !result.Applied || result.CgroupLimit != 100<<20 || applied != int64(90<<20) {
		t.Fatalf("v2 result = %+v applied=%d", result, applied)
	}

	// cgroup v1 layout.
	v1 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(v1, "memory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v1, "memory", "memory.limit_in_bytes"), []byte("200000000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	applied = 0
	result = ApplyCgroupMemoryLimitFrom(v1, func(string) string { return "" }, func(limit int64) int64 {
		if limit < 0 {
			return math.MaxInt64
		}
		applied = limit
		return limit
	})
	if !result.Applied || result.CgroupLimit != 200000000 || applied != 180000000 {
		t.Fatalf("v1 result = %+v applied=%d", result, applied)
	}
}

func TestApplyCgroupMemoryLimitSkipsUnlimitedAndExplicitSettings(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "memory.max"), []byte("max\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		env    map[string]string
		amount string
		set    bool
		reason string
	}{
		{name: "unlimited", reason: "no finite"},
		{name: "gomemlimit", env: map[string]string{"GOMEMLIMIT": "128MiB"}, reason: "GOMEMLIMIT"},
		{name: "gogc", env: map[string]string{"GOGC": "75"}, reason: "GOGC"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			result := ApplyCgroupMemoryLimitFrom(root, func(key string) string { return tc.env[key] }, func(limit int64) int64 {
				if limit >= 0 {
					called = true
				}
				return math.MaxInt64
			})
			if result.Applied || called || result.Reason == "" || !contains(result.Reason, tc.reason) {
				t.Fatalf("result = %+v called=%v", result, called)
			}
		})
	}

	other := t.TempDir()
	_ = os.WriteFile(filepath.Join(other, "memory.max"), []byte("104857600\n"), 0o600)
	called := false
	result := ApplyCgroupMemoryLimitFrom(other, func(string) string { return "" }, func(limit int64) int64 {
		if limit >= 0 {
			called = true
		}
		return 123 // existing explicit limit
	})
	if result.Applied || called || !contains(result.Reason, "already") {
		t.Fatalf("existing limit result = %+v called=%v", result, called)
	}

	// Infinite cgroup sentinel and tiny values are ignored.
	infinite := t.TempDir()
	_ = os.WriteFile(filepath.Join(infinite, "memory.max"), []byte("9223372036854771712\n"), 0o600)
	result = ApplyCgroupMemoryLimitFrom(infinite, func(string) string { return "" }, func(int64) int64 { return math.MaxInt64 })
	if result.Applied {
		t.Fatalf("infinite sentinel applied: %+v", result)
	}
}

func contains(value, part string) bool {
	for i := 0; i+len(part) <= len(value); i++ {
		if value[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
