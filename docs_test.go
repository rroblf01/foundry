package foundry_test

import (
	"os"
	"strings"
	"testing"
)

func TestRequiredGuidesExist(t *testing.T) {
	required := []string{
		"docs/tutorial.md",
		"docs/admin_guide.md",
		"docs/customization.md",
		"docs/production.md",
		"docs/views_and_templates.md",
		"docs/api.md",
		"docs/services.md",
		"docs/security_saas.md",
		"docs/realtime.md",
		"docs/plugins.md",
		"docs/cookbook.md",
		"docs/ecosystem.md",
		"docs/contrib.md",
		"docs/orm.md",
		"docs/migrations.md",
		"docs/testcase.md",
		"docs/deployment.md",
		"docs/observability.md",
		"docs/postgres.md",
		"docs/staticfiles.md",
		"docs/gis.md",
		"docs/migration_1.x_to_2.0.md",
		"docs/migration_2.x_to_3.0.md",
		"docs/parity_audit.md",
		"docs/admin_checks.md",
		"docs/admin_parity.md",
		"docs/testing.md",
		"docs/release_checklist.md",
	}
	for _, path := range required {
		info, err := os.Stat(path)
		if err != nil {
			t.Errorf("missing documentation %s: %v", path, err)
			continue
		}
		if info.Size() == 0 {
			t.Errorf("empty documentation %s", path)
		}
	}
}

func TestReadmeLinksGuides(t *testing.T) {
	data, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{
		"docs/admin_guide.md",
		"docs/customization.md",
		"docs/production.md",
		"docs/views_and_templates.md",
		"docs/api.md",
		"docs/services.md",
		"docs/security_saas.md",
		"docs/realtime.md",
		"docs/plugins.md",
		"docs/cookbook.md",
		"docs/ecosystem.md",
		"docs/contrib.md",
		"docs/orm.md",
		"docs/migrations.md",
		"docs/testcase.md",
		"docs/deployment.md",
		"docs/observability.md",
		"docs/postgres.md",
		"docs/staticfiles.md",
		"docs/gis.md",
		"docs/migration_1.x_to_2.0.md",
		"docs/migration_2.x_to_3.0.md",
	} {
		if !strings.Contains(string(data), link) {
			t.Errorf("README does not link %s", link)
		}
	}
}

func TestExampleDocsExist(t *testing.T) {
	for _, path := range []string{
		"examples/blog/README.md",
		"examples/saas/README.md",
		"examples/custom-admin/README.md",
	} {
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			t.Errorf("missing example documentation %s: %v", path, err)
		}
	}
}

func TestMigrationGuideCoversDeprecations(t *testing.T) {
	data, err := os.ReadFile("docs/migration_2.x_to_3.0.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"InBulk", "InBulkBy", "InBulkKeys", "ErrWithoutRowID", "API freeze"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("migration guide does not mention %s", want)
		}
	}
}
