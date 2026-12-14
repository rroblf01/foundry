package checks

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/conf"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestCheckSettings(t *testing.T) {
	if results := checkSettings(&conf.Settings{}); len(results) != 0 {
		t.Fatalf("blank settings produced %v", results)
	}
	settings := &conf.Settings{
		Debug:        false,
		SecretKey:    "short",
		AllowedHosts: nil,
		Databases: map[string]conf.Database{
			"default": {Engine: "bogus"},
		},
		TimeZone:         "Invalid/Zone",
		DefaultAutoField: "Nope",
		InstalledApps:    []string{"github.com/acme/missing"},
	}
	results := checkSettings(settings)
	ids := map[string]bool{}
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"config.E002", "config.E003", "config.E005", "config.W001",
		"config.E006", "config.E007", "config.E008"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
	if !HasErrors(results) {
		t.Error("HasErrors = false")
	}

	valid := &conf.Settings{
		SecretKey:    "0123456789abcdef0123456789abcdef",
		Debug:        false,
		AllowedHosts: []string{"example.com"},
		Databases: map[string]conf.Database{
			"default": {Engine: conf.EngineSQLite, Path: "test.db"},
		},
		RootHandler:      http.NotFoundHandler(),
		TimeZone:         "UTC",
		DefaultAutoField: "BigAutoField",
	}
	if results := checkSettings(valid); len(results) != 0 {
		t.Fatalf("valid settings produced %v", results)
	}
}

func TestCheckModelsAndFields(t *testing.T) {
	valid := []orm.SchemaModel{{
		Name: "Item", Table: "items",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", PrimaryKey: true, Auto: true},
			{Name: "Name", Column: "name", Type: "CharField", MaxLength: 50},
		},
	}}
	if results := checkModels(valid); len(results) != 0 {
		t.Fatalf("valid models = %v", results)
	}
	if results := checkFields(valid); len(results) != 0 {
		t.Fatalf("valid fields = %v", results)
	}

	invalid := []orm.SchemaModel{
		{Name: "NoFields", Table: "no_fields"},
		{Name: "NoKey", Table: "no_key", Fields: []orm.SchemaField{{Name: "Name", Column: "name"}}},
		{Name: "Duplicate", Table: "no_key", Fields: []orm.SchemaField{
			{Name: "A", Column: "same"}, {Name: "B", Column: "same"},
		}},
	}
	results := checkModels(invalid)
	ids := map[string]bool{}
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"models.E002", "models.E003", "models.E005", "models.E006"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}

	badFields := []orm.SchemaModel{{
		Name: "Bad", Table: "bad",
		Fields: []orm.SchemaField{
			{Name: "ID", Column: "id", Type: "BigAutoField", PrimaryKey: true, Auto: true, Null: true},
			{Name: "Auto", Column: "auto", Type: "IntegerField", Auto: true},
			{Name: "Char", Column: "char", Type: "CharField"},
			{Name: "Link", Column: "link", Type: "ForeignKey", OnDelete: "EXPLODE"},
		},
	}}
	results = checkFields(badFields)
	ids = map[string]bool{}
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"fields.E001", "fields.E002", "fields.E003", "fields.E004", "fields.E005"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
}

func TestRunTagsAndFormatting(t *testing.T) {
	tag := "checks-test-unique"
	Register([]string{tag}, func(context.Context, *conf.Settings) []Check {
		return []Check{
			{ID: "test.W001", Level: Warning, Message: "warning", Hint: "hint"},
			{ID: "test.E001", Level: Error, Message: "error"},
		}
	})
	results := Run(context.Background(), nil, tag)
	if len(results) != 2 || results[0].ID != "test.E001" {
		t.Fatalf("results = %v", results)
	}
	if !strings.Contains(results[0].String(), "ERROR") || !strings.Contains(results[1].String(), "hint") {
		t.Errorf("format = %q / %q", results[0].String(), results[1].String())
	}
	if CountErrors(results) != 1 || !HasErrors(results) {
		t.Errorf("count = %d", CountErrors(results))
	}
	if other := Run(context.Background(), nil, "another-tag"); len(other) != 0 {
		t.Errorf("unselected results = %v", other)
	}
}

func TestLevelString(t *testing.T) {
	for level, want := range map[Level]string{
		Debug: "DEBUG", Info: "INFO", Warning: "WARNING", Error: "ERROR", Critical: "CRITICAL",
	} {
		if got := level.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", level, got, want)
		}
	}
}

func TestDeployChecks(t *testing.T) {
	results := deployChecks(context.Background(), &conf.Settings{Debug: true})
	ids := map[string]bool{}
	for _, result := range results {
		ids[result.ID] = true
	}
	for _, want := range []string{"security.W018", "security.W009", "security.W020", "security.W004", "security.W008", "security.W012", "security.W016", "security.W021"} {
		if !ids[want] {
			t.Errorf("missing %s in %v", want, results)
		}
	}
	hardened := &conf.Settings{
		SecretKey:                     strings.Repeat("a", 50),
		AllowedHosts:                  []string{"example.com"},
		SecurityHSTSSeconds:           31536000,
		SecurityHSTSIncludeSubdomains: true,
		SecuritySSLRedirect:           true,
		SecurityContentSecurityPolicy: "default-src 'self'",
		SessionCookieSecure:           true,
		CSRFCookieSecure:              true,
	}
	if results := deployChecks(context.Background(), hardened); len(results) != 0 {
		t.Fatalf("hardened settings produced %v", results)
	}
	if results := Run(context.Background(), hardened, "deploy"); len(results) != 0 {
		t.Fatalf("deploy tag produced %v", results)
	}
	for _, result := range Run(context.Background(), hardened) {
		if strings.HasPrefix(result.ID, "security.") {
			t.Fatalf("untagged deploy check ran: %v", result)
		}
	}
}
