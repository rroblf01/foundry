package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

func TestAllowAllUsersModelBackend(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "inactive-model", "inactive@example.com", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	user.IsActive = false
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if found, err := (ModelBackend{}).Authenticate(ctx, Credentials{Username: "inactive-model", Password: "Pass1234!"}); err != nil || found != nil {
		t.Fatalf("ModelBackend inactive = %v, %v", found, err)
	}
	found, err := (AllowAllUsersModelBackend{}).Authenticate(ctx, Credentials{Username: "inactive-model", Password: "Pass1234!"})
	if err != nil || found == nil || found.ID != user.ID {
		t.Fatalf("AllowAllUsersModelBackend = %+v, %v", found, err)
	}
	if err := user.RefreshFromDB(ctx); err != nil {
		t.Fatal(err)
	}
	if user.LastLogin == nil {
		t.Fatal("last login not updated")
	}
	if loaded, err := LoadUser(ctx, AllowAllUsersModelBackendName, user.ID); err != nil || loaded == nil {
		t.Fatalf("LoadUser allow-all = %+v, %v", loaded, err)
	}
	if loaded, err := LoadUser(ctx, ModelBackendName, user.ID); err != nil || loaded != nil {
		t.Fatalf("LoadUser model = %+v, %v", loaded, err)
	}
}

func TestRemoteUserBackend(t *testing.T) {
	_, ctx := setup(t)
	user, err := CreateUser(ctx, "remote-user", "", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	request := func(header, value string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set(header, value)
		return r
	}
	backend := NewRemoteUserBackend()
	found, err := backend.Authenticate(ctx, Credentials{Request: request("Remote-User", "remote-user")})
	if err != nil || found == nil || found.ID != user.ID {
		t.Fatalf("remote user = %+v, %v", found, err)
	}
	if found, err := backend.Authenticate(ctx, Credentials{}); err != nil || found != nil {
		t.Fatalf("missing request = %+v, %v", found, err)
	}
	if found, err := backend.Authenticate(ctx, Credentials{Request: request("Remote-User", "")}); err != nil || found != nil {
		t.Fatalf("empty header = %+v, %v", found, err)
	}
	if found, err := backend.Authenticate(ctx, Credentials{Request: request("X-Remote-User", "remote-user")}); err != nil || found == nil {
		t.Fatalf("fallback header = %+v, %v", found, err)
	}

	user.IsActive = false
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if found, err := backend.Authenticate(ctx, Credentials{Request: request("Remote-User", "remote-user")}); err != nil || found != nil {
		t.Fatalf("inactive remote = %+v, %v", found, err)
	}
	if found, err := (NewAllowAllUsersRemoteUserBackend()).Authenticate(ctx, Credentials{Request: request("Remote-User", "remote-user")}); err != nil || found == nil {
		t.Fatalf("allow-all remote inactive = %+v, %v", found, err)
	}
	if loaded, err := LoadUser(ctx, AllowAllUsersRemoteUserBackendName, user.ID); err != nil || loaded == nil {
		t.Fatalf("LoadUser allow-all remote = %+v, %v", loaded, err)
	}
	if loaded, err := LoadUser(ctx, RemoteUserBackendName, user.ID); err != nil || loaded != nil {
		t.Fatalf("LoadUser remote = %+v, %v", loaded, err)
	}

	created, err := backend.Authenticate(ctx, Credentials{Request: request("Remote-User", "remote-created")})
	if err != nil || created == nil {
		t.Fatalf("create remote = %+v, %v", created, err)
	}
	if created.Username != "remote-created" || !created.IsActive || created.HasUsablePassword() || created.CheckPassword("") {
		t.Fatalf("created user = %+v", created)
	}
	if found, err := (RemoteUserBackend{}).Authenticate(ctx, Credentials{Request: request("Remote-User", "remote-strict")}); err != nil || found != nil {
		t.Fatalf("strict remote = %+v, %v", found, err)
	}
}

func TestBuiltinBackendRegistry(t *testing.T) {
	names := []string{ModelBackendName, EmailBackendName, AllowAllUsersModelBackendName, RemoteUserBackendName, AllowAllUsersRemoteUserBackendName}
	for _, name := range names {
		backend, ok := BackendByName(name)
		if !ok || backend == nil {
			t.Errorf("backend %s not registered", name)
		}
	}
	backend, _ := BackendByName(RemoteUserBackendName)
	remote, ok := backend.(RemoteUserBackend)
	if !ok || !remote.CreateUnknownUser {
		t.Fatalf("remote backend = %#v", backend)
	}
}

func TestBuiltinBackendsPostgres(t *testing.T) {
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
	_, _ = pool.Exec(ctx, "DELETE FROM auth_user WHERE username IN ('pg-allow-inactive', 'pg-remote-header')")
	user, err := CreateUser(ctx, "pg-allow-inactive", "", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	user.IsActive = false
	if err := orm.Save(ctx, user); err != nil {
		t.Fatal(err)
	}
	if found, err := (AllowAllUsersModelBackend{}).Authenticate(ctx, Credentials{Username: "pg-allow-inactive", Password: "Pass1234!"}); err != nil || found == nil {
		t.Fatalf("postgres allow-all = %+v, %v", found, err)
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header.Set("Remote-User", "pg-remote-header")
	if found, err := NewRemoteUserBackend().Authenticate(ctx, Credentials{Request: request}); err != nil || found == nil {
		t.Fatalf("postgres remote = %+v, %v", found, err)
	}
}
