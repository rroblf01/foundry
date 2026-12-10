package timezone

import (
	"context"
	"testing"
	"time"
)

func TestDefaultWithoutSettingsIsUTC(t *testing.T) {
	Deactivate()
	if loc := Default(); loc != time.UTC {
		t.Fatalf("Default = %v", loc)
	}
	if loc := Current(); loc != time.UTC {
		t.Fatalf("Current = %v", loc)
	}
	if !IsUTC(time.UTC) || IsUTC(time.FixedZone("x", 3600)) {
		t.Fatal("IsUTC")
	}
}

func TestActivateAndLocaltime(t *testing.T) {
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	previous := Activate(madrid)
	if loc := Current(); loc != madrid {
		t.Fatalf("Current = %v", loc)
	}
	value := time.Date(2026, 12, 10, 23, 30, 0, 0, time.UTC)
	converted := Localtime(value)
	if converted.Hour() != 0 || converted.Day() != 11 || converted.Location() != madrid {
		t.Fatalf("Localtime = %v", converted)
	}
	previous()
	if Current() != time.UTC {
		t.Fatalf("restore = %v", Current())
	}
	if !Localtime(time.Time{}).IsZero() {
		t.Fatal("zero time changed")
	}
}

func TestWithLocationPrecedesActivation(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	restore := Activate(madrid)
	defer restore()
	ctx := WithLocation(context.Background(), tokyo)
	if loc := Current(ctx); loc != tokyo {
		t.Fatalf("context location = %v", loc)
	}
	value := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := LocaltimeIn(value, tokyo).Hour(); got != 9 {
		t.Fatalf("LocaltimeIn hour = %d", got)
	}
	if got := LocaltimeIn(value, nil).Location(); got != madrid {
		t.Fatalf("nil location = %v", got)
	}
}

func TestNowAndTemplateLocaltime(t *testing.T) {
	Deactivate()
	before := time.Now()
	now := Now()
	if now.Before(before.Add(-time.Second)) || now.After(time.Now().Add(time.Second)) {
		t.Fatalf("Now = %v", now)
	}
	value := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	if got := TemplateLocaltime(value); !got.Equal(value) {
		t.Fatalf("TemplateLocaltime without USE_TZ = %v", got)
	}
}
