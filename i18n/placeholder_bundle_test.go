package i18n

import (
	"strings"
	"testing"
)

func TestMiddlewareHoldingTheInitialBundle(t *testing.T) {
	middleware := LocaleMiddleware{Bundle: initialBundle}
	previous := DefaultBundle
	loaded := NewBundle("en")
	if err := loaded.LoadPO("es", strings.NewReader("msgid \"Hello\"\nmsgstr \"Hola\"\n")); err != nil {
		t.Fatal(err)
	}
	SetDefaultBundle(loaded)
	t.Cleanup(func() { Reset(); DefaultBundle = previous })
	if got := middleware.available("es"); got != "es" {
		t.Fatalf("available(es) = %q", got)
	}
}
