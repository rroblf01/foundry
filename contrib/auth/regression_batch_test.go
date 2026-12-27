package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/orm"
	"github.com/rroblf01/foundry/v3/sessions"
	"github.com/rroblf01/foundry/v3/web"
)

func TestInstallEnforcesAuthConstraints(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "auth_constraints.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	restore := orm.SetDatabase(connection)
	defer restore()
	if err := Install(ctx, connection); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO auth_user (id, username, password, email, first_name, last_name, is_staff, is_active, is_superuser, date_joined) VALUES (1, 'dup', 'x', '', '', '', 0, 1, 0, '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO auth_user (id, username, password, email, first_name, last_name, is_staff, is_active, is_superuser, date_joined) VALUES (2, 'dup', 'x', '', '', '', 0, 1, 0, '2026-01-01')`); err == nil {
		t.Fatal("duplicate auth_user username accepted")
	}
	if _, err := connection.Exec(ctx, `INSERT INTO auth_group (id, name) VALUES (1, 'admins')`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO auth_user_groups (user_id, group_id) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := connection.Exec(ctx, `INSERT INTO auth_user_groups (user_id, group_id) VALUES (1, 1)`); err == nil {
		t.Fatal("duplicate many-to-many row accepted")
	}
	if _, err := connection.Exec(ctx, `DELETE FROM auth_user WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	rows, err := connection.Query(ctx, `SELECT COUNT(*) FROM auth_user_groups`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("count row missing")
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("join rows survived auth_user delete: %d", count)
	}
}

func TestLoginRotatesSessionKey(t *testing.T) {
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "login_rotate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	ctx := context.Background()
	store, err := sessions.NewDBStore(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	manager := sessions.NewManager(store)
	user := &User{Username: "rotator", Email: "r@example.com"}
	user.ID = 42
	handler := manager.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/init" {
			sessions.FromContext(r).Set("anonymous", true)
			_, _ = w.Write([]byte("init"))
			return
		}
		if err := Login(w, &web.Request{Request: r, Params: map[string]string{}}, user); err != nil {
			t.Error(err)
			return
		}
		_, _ = w.Write([]byte("login"))
	}))
	request := httptest.NewRequest(http.MethodGet, "/init", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var before *http.Cookie
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == "sessionid" && cookie.Value != "" {
			before = cookie
		}
	}
	if before == nil {
		t.Fatal("no pre-login session cookie")
	}
	request = httptest.NewRequest(http.MethodGet, "/login", nil)
	request.AddCookie(before)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	var after *http.Cookie
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == "sessionid" && cookie.Value != "" {
			after = cookie
		}
	}
	if after == nil || after.Value == before.Value {
		t.Fatalf("login did not rotate session key: %+v -> %+v", before, after)
	}
	if _, found, err := store.Load(ctx, before.Value); err != nil || found {
		t.Fatalf("pre-login session key still valid: found=%v err=%v", found, err)
	}
}
