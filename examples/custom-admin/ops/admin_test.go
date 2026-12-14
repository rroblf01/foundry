package ops

import (
	"context"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v2/contrib/admin"
)

func TestCustomAdminConfiguration(t *testing.T) {
	if Site.Prefix() != "/ops/" || Site.NamespaceName() != "ops" {
		t.Fatalf("site prefix=%q namespace=%q", Site.Prefix(), Site.NamespaceName())
	}
	if Site.Theme.Accent != "#0b6bcb" || Site.Logo == "" || Site.Favicon == "" {
		t.Fatalf("theme = %+v logo=%q favicon=%q", Site.Theme, Site.Logo, Site.Favicon)
	}
	registered := Site.Registered()
	if len(registered) != 1 {
		t.Fatalf("registered = %d", len(registered))
	}
	options := registered[0].Options
	if len(options.SensitiveFields) != 1 || options.SensitiveFields[0] != "Internal" {
		t.Fatalf("sensitive = %v", options.SensitiveFields)
	}
	var publish *admin.Action
	for i := range options.Actions {
		if options.Actions[i].Name == "publish" {
			publish = &options.Actions[i]
		}
	}
	if publish == nil || publish.Preview == nil {
		t.Fatalf("actions = %+v", options.Actions)
	}
	preview, err := publish.Preview(context.Background(), []int64{1, 2})
	if err != nil || !strings.Contains(preview, "2 article") {
		t.Fatalf("preview = %q, %v", preview, err)
	}
	if Slugify("Hello Ops") != "hello-ops" || IsPublished(Article{Published: true}) != true {
		t.Fatal("helper behavior changed")
	}
}
