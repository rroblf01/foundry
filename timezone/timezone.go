// Package timezone implements the subset of Django's timezone utilities used
// by Foundry: UTC-aware now, activation of a current location, conversion for
// display and context-bound locations.
package timezone

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

type locationKey struct{}

var active atomic.Value // *time.Location

// UTC returns the UTC location.
func UTC() *time.Location { return time.UTC }

// Default returns the configured TIME_ZONE, falling back to UTC.
func Default() *time.Location {
	if settings, ok := conf.Lookup(); ok && settings.TimeZone != "" {
		if location, err := time.LoadLocation(settings.TimeZone); err == nil {
			return location
		}
	}
	return time.UTC
}

// Current returns the active location: the one bound to the context via
// WithLocation, then the one installed by Activate, then TIME_ZONE.
func Current(ctx ...context.Context) *time.Location {
	if len(ctx) > 0 && ctx[0] != nil {
		if location, ok := ctx[0].Value(locationKey{}).(*time.Location); ok && location != nil {
			return location
		}
	}
	if location, ok := active.Load().(*time.Location); ok && location != nil {
		return location
	}
	return Default()
}

// Activate installs loc as the process-wide current location and returns a
// function that restores the previous one. For concurrent code prefer
// WithLocation.
func Activate(loc *time.Location) func() {
	if loc == nil {
		loc = Default()
	}
	previous, _ := active.Load().(*time.Location)
	active.Store(loc)
	return func() {
		if previous == nil {
			active.Store((*time.Location)(nil))
			return
		}
		active.Store(previous)
	}
}

// Deactivate restores the configured default.
func Deactivate() { active.Store((*time.Location)(nil)) }

// WithLocation binds loc to ctx.
func WithLocation(ctx context.Context, loc *time.Location) context.Context {
	if loc == nil {
		loc = Default()
	}
	return context.WithValue(ctx, locationKey{}, loc)
}

// Localtime converts value to the current location.
func Localtime(value time.Time) time.Time {
	if value.IsZero() || IsDateOnly(value) || IsTimeOnly(value) {
		return value
	}
	return value.In(Current())
}

// LocaltimeIn converts value to loc.
func LocaltimeIn(value time.Time, loc *time.Location) time.Time {
	if value.IsZero() || IsDateOnly(value) || IsTimeOnly(value) {
		return value
	}
	if loc == nil {
		loc = Current()
	}
	return value.In(loc)
}

// TemplateLocaltime converts value for display when USE_TZ is enabled. With
// USE_TZ disabled values are returned unchanged, mirroring Django's
// template_localtime helper.
func TemplateLocaltime(value time.Time) time.Time {
	if settings, ok := conf.Lookup(); ok && !settings.UseTZ {
		return value
	}
	return Localtime(value)
}

// TemplateLocaltimeIn is TemplateLocaltime with an explicit location.
func TemplateLocaltimeIn(value time.Time, loc *time.Location) time.Time {
	if settings, ok := conf.Lookup(); ok && !settings.UseTZ {
		return value
	}
	return LocaltimeIn(value, loc)
}

// Now returns the current UTC time when USE_TZ is enabled and the current
// local time otherwise.
func Now() time.Time {
	if settings, ok := conf.Lookup(); ok && settings.UseTZ {
		return time.Now().UTC()
	}
	return time.Now().In(Current())
}

// IsUTC reports whether loc is UTC.
func IsUTC(loc *time.Location) bool {
	if loc == nil {
		return false
	}
	_, offset := time.Now().In(loc).Zone()
	return loc == time.UTC || (loc.String() == "UTC" && offset == 0)
}
