package testcase

import (
	"testing"

	"github.com/rroblf01/foundry/v3/contrib/auth"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestNewWithAuthPrerequisite(t *testing.T) {
	environment := New(t)
	if _, err := orm.Objects[Note]().Count(environment.Ctx); err != nil {
		t.Fatalf("application table was not created: %v", err)
	}
	user, err := auth.CreateUser(environment.Ctx, "auto-auth-user", "auto@example.com", "Pass1234!")
	if err != nil {
		t.Fatalf("auth table was not ready: %v", err)
	}
	if user.ID == 0 {
		t.Fatal("created auth user has no ID")
	}
}

func TestNewWithExplicitAuthModelsAndPrerequisite(t *testing.T) {
	environment := New(t, WithModels(orm.Schema()...))
	if _, err := orm.Objects[Note]().Count(environment.Ctx); err != nil {
		t.Fatalf("application table was not created: %v", err)
	}
	if _, err := orm.Objects[auth.User]().Count(environment.Ctx); err != nil {
		t.Fatalf("auth table was not ready: %v", err)
	}
}

func TestNewWithOnlyPrerequisiteModels(t *testing.T) {
	schema, err := orm.SchemaFor[auth.User]()
	if err != nil {
		t.Fatal(err)
	}
	environment := New(t, WithModels(schema))
	if _, err := orm.Objects[auth.User]().Count(environment.Ctx); err != nil {
		t.Fatalf("prerequisite tables were not created: %v", err)
	}
}
