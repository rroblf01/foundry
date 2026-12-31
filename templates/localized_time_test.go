package templates

import (
	"strings"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/conf"
)

type civilModel struct {
	Born    time.Time  `foundry:"DateField"`
	Died    *time.Time `foundry:"DateField,null"`
	Alarm   time.Time  `foundry:"TimeField"`
	Created time.Time  `foundry:"DateTimeField"`
}

func civilSettings() conf.Settings {
	return conf.Settings{
		SecretKey: strings.Repeat("s", 40), LanguageCode: "es", TimeZone: "America/New_York", UseTZ: true,
		Databases: map[string]conf.Database{"default": {Engine: conf.EngineSQLite, Path: ":memory:"}},
	}
}

func TestLocalizedTimeValues(t *testing.T) {
	previous, configured := conf.Lookup()
	conf.Reset()
	defer func() {
		conf.Reset()
		if configured {
			_ = conf.Configure(*previous)
		}
	}()
	if err := conf.Configure(civilSettings()); err != nil {
		t.Fatal(err)
	}

	died := time.Date(2024, 3, 2, 0, 0, 0, 0, time.UTC)
	data := D{"m": &civilModel{
		Born:    time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Died:    &died,
		Alarm:   time.Date(1, 1, 1, 7, 30, 0, 0, time.UTC),
		Created: time.Date(2024, 1, 5, 12, 0, 0, 0, time.UTC),
	}, "empty": &civilModel{}}
	for source, want := range map[string]string{
		"{{ m.Born }}":    "5 de enero de 2024",
		"{{ m.born }}":    "5 de enero de 2024",
		"{{ m.Died }}":    "2 de marzo de 2024",
		"{{ m.Alarm }}":   "07:30",
		"{{ m.Created }}": "5 de enero de 2024 a las 07:00",
		"{% with d=m.Born %}{{ d }}{% endwith %}":                    "5 de enero de 2024",
		"{% firstof m.Born %}":                                       "5 de enero de 2024",
		"{{ m.Born|date:\"Y-m-d H\" }}":                              "2024-01-05 00",
		"{% localize off %}{{ m.Born }}{% endlocalize %}":            "2024-01-05",
		"{% localize off %}{{ m.Created }}{% endlocalize %}":         "2024-01-05 07:00:00-05:00",
		"{{ m.Alarm|unlocalize }}":                                   "07:30:00",
		"{{ empty.Born }}{{ empty.Died }}{{ empty.Created }}":        "",
		"{% if m.Born < m.Died %}y{% else %}n{% endif %}":            "y",
		"{% if m.Born == m.Born %}y{% endif %}":                      "y",
		"{% timezone \"Asia/Tokyo\" %}{{ m.Born }}{% endtimezone %}": "5 de enero de 2024",
	} {
		got := renderCivil(t, source, data)
		if got != want {
			t.Errorf("%s = %q, want %q", source, got, want)
		}
	}

	disabled := civilSettings()
	disabled.DisableL10N = true
	if err := conf.Configure(disabled); err != nil {
		t.Fatal(err)
	}
	got := renderCivil(t, "{{ m.Born }}|{% localize on %}{{ m.Born }}{% endlocalize %}", data)
	if got != "2024-01-05|5 de enero de 2024" {
		t.Errorf("disabled: %q", got)
	}
}

func renderCivil(t *testing.T, source string, data D) string {
	t.Helper()
	var buffer strings.Builder
	if err := New().RenderString(&buffer, "civil.html", source, data); err != nil {
		t.Fatalf("%s: %v", source, err)
	}
	return buffer.String()
}
