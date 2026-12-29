// Package runtimeutil contains small process-runtime helpers shared by the
// serve command. It has no third-party dependencies.
package runtimeutil

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"runtime/debug"
)

// CgroupMemoryFraction is the share of the container memory limit used as the
// Go soft memory limit. The remaining headroom covers binary mappings, stacks
// and kernel-accounted memory outside the Go runtime's own accounting.
const CgroupMemoryFraction = 0.90

// MemoryLimitResult describes the outcome of ApplyCgroupMemoryLimit.
type MemoryLimitResult struct {
	// CgroupLimit is the raw limit read from the cgroup (zero when unlimited
	// or unavailable).
	CgroupLimit int64
	// Limit is the soft memory limit applied to the Go runtime (zero when not
	// applied).
	Limit int64
	// Applied reports whether debug.SetMemoryLimit was called.
	Applied bool
	// Reason explains why the limit was skipped when Applied is false.
	Reason string
}

// ApplyCgroupMemoryLimit configures the Go soft memory limit from the current
// container's cgroup v2 or v1 memory limit. It is a no-op when GOMEMLIMIT or
// GOGC is set in the environment, when a soft limit is already configured, or
// when the cgroup has no finite limit.
func ApplyCgroupMemoryLimit() MemoryLimitResult {
	return applyCgroupMemoryLimit("/sys/fs/cgroup", os.Getenv, debug.SetMemoryLimit)
}

// ApplyCgroupMemoryLimitFrom is the testable form of ApplyCgroupMemoryLimit.
func ApplyCgroupMemoryLimitFrom(root string, getenv func(string) string, setLimit func(int64) int64) MemoryLimitResult {
	return applyCgroupMemoryLimit(root, getenv, setLimit)
}

func applyCgroupMemoryLimit(root string, getenv func(string) string, setLimit func(int64) int64) MemoryLimitResult {
	if getenv == nil {
		getenv = os.Getenv
	}
	if strings.TrimSpace(getenv("GOMEMLIMIT")) != "" {
		return MemoryLimitResult{Reason: "GOMEMLIMIT is set"}
	}
	if strings.TrimSpace(getenv("GOGC")) != "" {
		return MemoryLimitResult{Reason: "GOGC is set"}
	}
	if setLimit == nil {
		return MemoryLimitResult{Reason: "memory limit setter is unavailable"}
	}
	current := setLimit(-1)
	if current >= 0 && current != math.MaxInt64 {
		return MemoryLimitResult{Reason: "a Go soft memory limit is already configured"}
	}
	raw, ok := readCgroupLimit(root)
	if !ok {
		return MemoryLimitResult{Reason: "no finite cgroup memory limit found"}
	}
	limit := int64(float64(raw) * CgroupMemoryFraction)
	if limit <= 0 {
		return MemoryLimitResult{Reason: "cgroup memory limit is too small"}
	}
	setLimit(limit)
	return MemoryLimitResult{CgroupLimit: raw, Limit: limit, Applied: true}
}

func readCgroupLimit(root string) (int64, bool) {
	paths := []string{
		filepath.Join(root, "memory.max"),
		filepath.Join(root, "memory", "memory.limit_in_bytes"),
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		value := strings.TrimSpace(string(data))
		if value == "" || strings.EqualFold(value, "max") {
			continue
		}
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed <= 0 {
			continue
		}
		// cgroup v1 reports a huge sentinel (often 2^63-PAGE_SIZE) when
		// unlimited; anything above 1 EiB is treated as unlimited.
		if parsed >= 1<<60 || parsed < 1<<20 {
			continue
		}
		return parsed, true
	}
	return 0, false
}
