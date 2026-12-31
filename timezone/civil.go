package timezone

import "time"

// Go has no separate date and time-of-day types, so values that stand for only
// one of them are marked with a private location. They are UTC instants that
// are never converted to another time zone, and templates render them with
// DATE_FORMAT or TIME_FORMAT.
var (
	dateOnlyLocation = time.FixedZone("UTC", 0)
	timeOnlyLocation = time.FixedZone("UTC", 0)
)

// DateOnly marks value as a calendar date, like Django's datetime.date. The
// year, month and day are the ones value has in its own location. The zero time
// is returned unchanged.
func DateOnly(value time.Time) time.Time {
	if value.IsZero() {
		return value
	}
	year, month, day := value.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, dateOnlyLocation)
}

// TimeOnly marks value as a time of day, like Django's datetime.time.
func TimeOnly(value time.Time) time.Time {
	if value.IsZero() {
		return value
	}
	year, month, day := value.Date()
	hour, minute, second := value.Clock()
	return time.Date(year, month, day, hour, minute, second, value.Nanosecond(), timeOnlyLocation)
}

// IsDateOnly reports whether value was marked by DateOnly.
func IsDateOnly(value time.Time) bool { return value.Location() == dateOnlyLocation }

// IsTimeOnly reports whether value was marked by TimeOnly.
func IsTimeOnly(value time.Time) bool { return value.Location() == timeOnlyLocation }
