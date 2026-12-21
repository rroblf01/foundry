package auth

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/rroblf01/foundry/v3/db/postgres"
	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/errs"
	"github.com/rroblf01/foundry/v3/internal/testenv"
	"github.com/rroblf01/foundry/v3/orm"
)

type customUser struct {
	orm.Model
	Username    string     `foundry:"CharField,max_length=150,unique,column=username"`
	Password    string     `foundry:"CharField,max_length=256,column=password"`
	Email       string     `foundry:"EmailField,max_length=254,blank,column=email"`
	FirstName   string     `foundry:"CharField,max_length=150,blank,column=first_name"`
	LastName    string     `foundry:"CharField,max_length=150,blank,column=last_name"`
	IsStaff     bool       `foundry:"BooleanField,default=false,column=is_staff"`
	IsActive    bool       `foundry:"BooleanField,default=true,column=is_active"`
	IsSuperuser bool       `foundry:"BooleanField,default=false,column=is_superuser"`
	DateJoined  time.Time  `foundry:"DateTimeField,auto_now_add,column=date_joined"`
	LastLogin   *time.Time `foundry:"DateTimeField,null,column=last_login"`
	Nickname    string     `foundry:"CharField,max_length=100,blank,column=nickname"`
}

func (customUser) Meta() orm.Meta {
	return orm.Meta{TableName: "custom_users", AppLabel: "customauth", Ordering: []string{"id"}}
}

func init() { _ = orm.TryRegister[customUser]() }

type customUserAdapter struct{}

func (customUserAdapter) Name() string { return "custom_users" }

func customToUser(row *customUser) *User {
	if row == nil {
		return nil
	}
	return &User{
		Model: row.Model, Username: row.Username, Password: row.Password,
		Email: row.Email, FirstName: row.FirstName, LastName: row.LastName,
		IsStaff: row.IsStaff, IsActive: row.IsActive, IsSuperuser: row.IsSuperuser,
		DateJoined: row.DateJoined, LastLogin: row.LastLogin,
	}
}

func (customUserAdapter) FindByID(ctx context.Context, id int64) (*User, error) {
	row, err := orm.Objects[customUser]().Filter("ID", id).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return customToUser(row), nil
}

func (customUserAdapter) FindByUsername(ctx context.Context, username string) (*User, error) {
	row, err := orm.Objects[customUser]().Filter("Username", username).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return customToUser(row), nil
}

func (customUserAdapter) FindByEmail(ctx context.Context, email string) (*User, error) {
	row, err := orm.Objects[customUser]().Filter("Email__iexact", email).First(ctx)
	if err != nil {
		if errors.Is(err, errs.ErrDoesNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return customToUser(row), nil
}

func (customUserAdapter) Create(ctx context.Context, user *User) (*User, error) {
	row := &customUser{
		Username: user.Username, Password: user.Password, Email: user.Email,
		FirstName: user.FirstName, LastName: user.LastName,
		IsStaff: user.IsStaff, IsActive: user.IsActive, IsSuperuser: user.IsSuperuser,
		LastLogin: user.LastLogin, Nickname: "custom-default",
	}
	if err := orm.Create(ctx, row); err != nil {
		return nil, err
	}
	return customToUser(row), nil
}

func (customUserAdapter) Save(ctx context.Context, user *User) error {
	row, err := orm.Objects[customUser]().Filter("ID", user.ID).First(ctx)
	if err != nil {
		return err
	}
	row.Username = user.Username
	row.Password = user.Password
	row.Email = user.Email
	row.FirstName = user.FirstName
	row.LastName = user.LastName
	row.IsStaff = user.IsStaff
	row.IsActive = user.IsActive
	row.IsSuperuser = user.IsSuperuser
	row.LastLogin = user.LastLogin
	if err := orm.Save(ctx, row); err != nil {
		return err
	}
	*user = *customToUser(row)
	return nil
}

func setupCustomUserSQLite(t *testing.T) (*sqlite.DB, context.Context) {
	t.Helper()
	connection, ctx := setup(t)
	if _, err := connection.Exec(ctx, `CREATE TABLE custom_users (
		id INTEGER PRIMARY KEY, username TEXT NOT NULL, password TEXT NOT NULL,
		email TEXT NOT NULL, first_name TEXT NOT NULL, last_name TEXT NOT NULL,
		is_staff INTEGER NOT NULL, is_active INTEGER NOT NULL,
		is_superuser INTEGER NOT NULL, date_joined TEXT NOT NULL,
		last_login TEXT, nickname TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	restore := RegisterUserModel(customUserAdapter{})
	t.Cleanup(restore)
	return connection, ctx
}

func TestCustomUserModelSQLite(t *testing.T) {
	connection, ctx := setupCustomUserSQLite(t)
	user, err := Users.CreateUser(ctx, "custom-user", "Custom@Example.com", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	if user.ID == 0 {
		t.Fatal("custom user has no id")
	}
	row, err := orm.Objects[customUser]().Filter("ID", user.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if row.Nickname != "custom-default" || row.Username != "custom-user" || row.Email != "custom@example.com" {
		t.Fatalf("custom row = %+v", row)
	}
	if count, err := orm.Objects[User]().Count(ctx); err != nil || count != 0 {
		t.Fatalf("built-in users = %d, %v", count, err)
	}
	if _, err := Users.CreateUser(ctx, "custom-user", "", "Pass1234!"); err == nil {
		t.Fatal("duplicate custom username accepted")
	}

	row.Nickname = "kept"
	if err := orm.Save(ctx, row); err != nil {
		t.Fatal(err)
	}
	authenticated, err := Authenticate(ctx, "custom-user", "Pass1234!")
	if err != nil || authenticated == nil || authenticated.ID != user.ID {
		t.Fatalf("authenticate = %+v, %v", authenticated, err)
	}
	row, err = orm.Objects[customUser]().Filter("ID", user.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if row.LastLogin == nil || row.Nickname != "kept" {
		t.Fatalf("custom row after login = %+v", row)
	}
	if found, err := FindUserByEmail(ctx, "CUSTOM@example.com"); err != nil || found == nil || found.ID != user.ID {
		t.Fatalf("find by email = %+v, %v", found, err)
	}
	emailUser, err := (EmailBackend{}).Authenticate(ctx, Credentials{Username: "CUSTOM@example.com", Password: "Pass1234!"})
	if err != nil || emailUser == nil || emailUser.ID != user.ID {
		t.Fatalf("email backend = %+v, %v", emailUser, err)
	}
	superuser, err := Users.CreateSuperuser(ctx, "custom-super", "", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	if !superuser.IsStaff || !superuser.IsSuperuser {
		t.Fatalf("superuser = %+v", superuser)
	}
	row, err = orm.Objects[customUser]().Filter("ID", superuser.ID).First(ctx)
	if err != nil || !row.IsStaff || !row.IsSuperuser {
		t.Fatalf("custom superuser row = %+v, %v", row, err)
	}
	token, err := GeneratePasswordResetToken(emailUser)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResetPasswordByID(ctx, user.ID, token, "NewPass456!"); err != nil {
		t.Fatal(err)
	}
	if authenticated, err := Authenticate(ctx, "custom-user", "NewPass456!"); err != nil || authenticated == nil {
		t.Fatalf("new password = %+v, %v", authenticated, err)
	}
	if loaded, err := LoadUser(ctx, ModelBackendName, user.ID); err != nil || loaded == nil {
		t.Fatalf("load user = %+v, %v", loaded, err)
	}
	if connection == nil {
		t.Fatal("connection is nil")
	}
}

func TestCustomUserModelPostgres(t *testing.T) {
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
	restoreDB := orm.SetDatabase(pool)
	defer restoreDB()
	if err := Install(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS custom_users (
		id BIGSERIAL PRIMARY KEY, username TEXT NOT NULL, password TEXT NOT NULL,
		email TEXT NOT NULL, first_name TEXT NOT NULL, last_name TEXT NOT NULL,
		is_staff BOOLEAN NOT NULL, is_active BOOLEAN NOT NULL,
		is_superuser BOOLEAN NOT NULL, date_joined TIMESTAMPTZ NOT NULL,
		last_login TIMESTAMPTZ, nickname TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM custom_users WHERE username LIKE 'pg-custom-%'"); err != nil {
		t.Fatal(err)
	}
	restore := RegisterUserModel(customUserAdapter{})
	defer restore()
	user, err := Users.CreateUser(ctx, "pg-custom-user", "pg-custom@example.com", "Pass1234!")
	if err != nil {
		t.Fatal(err)
	}
	authenticated, err := Authenticate(ctx, "pg-custom-user", "Pass1234!")
	if err != nil || authenticated == nil || authenticated.ID != user.ID {
		t.Fatalf("postgres authenticate = %+v, %v", authenticated, err)
	}
	row, err := orm.Objects[customUser]().Filter("ID", user.ID).First(ctx)
	if err != nil || row.LastLogin == nil || row.Nickname != "custom-default" {
		t.Fatalf("postgres custom row = %+v, %v", row, err)
	}
}
