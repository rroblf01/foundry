package auth

import (
	"context"
	"os"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type syncModel struct {
	orm.Model
	Name string `foundry:"CharField,max_length=100"`
}

func (syncModel) Meta() orm.Meta { return orm.Meta{TableName: "sync_models"} }

func init() { _ = orm.TryRegister[syncModel]() }

func TestEmailBackend(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "email-user", "Email@Example.com", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	backend := EmailBackend{}
	authenticated, err := backend.Authenticate(ctx, Credentials{Username: "email@example.com", Password: "Pass1234!"})
	if err != nil || authenticated == nil || authenticated.ID != user.ID {
		t.Fatalf("email auth = %+v, %v", authenticated, err)
	}
	if found, err := backend.Authenticate(ctx, Credentials{Username: "email@example.com", Password: "wrong"}); err != nil || found != nil {
		t.Fatalf("wrong password = %v, %v", found, err)
	}
	user.IsActive = false
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if found, err := backend.Authenticate(ctx, Credentials{Username: "email@example.com", Password: "Pass1234!"}); err != nil || found != nil {
		t.Fatalf("inactive = %v, %v", found, err)
	}

	restore := SetBackends(EmailBackendName)
	defer restore()
	user.IsActive = true
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	found, err := Authenticate(ctx, "EMAIL@example.com", "Pass1234!")
	if err != nil || found == nil || found.ID != user.ID {
		t.Fatalf("chain = %+v, %v", found, err)
	}
}

func TestAutomaticPermissions(t *testing.T) {
	connection, ctx := setup(t)
	if err := SyncPermissions(ctx, connection); err != nil {
		t.Fatal(err)
	}
	contentType, err := orm.Objects[ContentType]().Filter("AppLabel", "auth").Filter("ModelName", "user").First(ctx)
	if err != nil {
		t.Fatalf("content type: %v", err)
	}
	if contentType.ID == 0 {
		t.Fatal("content type has no id")
	}
	for _, codename := range []string{"add_user", "change_user", "delete_user", "view_user", "view_syncmodel"} {
		if _, err := orm.Objects[Permission]().Filter("Codename", codename).First(ctx); err != nil {
			t.Errorf("permission %s missing: %v", codename, err)
		}
	}
	before, err := orm.Objects[Permission]().Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := SyncPermissions(ctx, connection); err != nil {
		t.Fatal(err)
	}
	after, err := orm.Objects[Permission]().Count(ctx)
	if err != nil || before != after {
		t.Fatalf("permissions not idempotent: %d -> %d, %v", before, after, err)
	}
}

func TestAutomaticPermissionsPostgres(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		testenv.Skip(t, "TEST_DATABASE_URL", "set TEST_DATABASE_URL to run PostgreSQL auth tests")
	}
	ctx := context.Background()
	pool, err := postgres.OpenDSN(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	restore := orm.SetDatabase(pool)
	defer restore()
	if err := Install(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := orm.Objects[Permission]().Filter("Codename", "view_user").First(ctx); err != nil {
		t.Fatalf("view_user missing: %v", err)
	}
	if _, err := orm.Objects[ContentType]().Filter("AppLabel", "auth").Filter("ModelName", "user").First(ctx); err != nil {
		t.Fatalf("content type missing: %v", err)
	}
}
