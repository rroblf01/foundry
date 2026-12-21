# Test environments and factories

The `testcase` package provides Django-style isolated test databases and a
generic factory for building test models.

## 1. SQLite (default)

```go
func TestNotes(t *testing.T) {
    env := testcase.New(t)
    note := &Note{Title: "first"}
    if err := orm.Create(env.Ctx, note); err != nil {
        t.Fatal(err)
    }
}
```

`New` creates a temporary SQLite database, synchronises the registered schema
and installs it as the process default for the duration of the test.

## 2. PostgreSQL

```go
env := testcase.New(t, testcase.WithPostgres(os.Getenv("TEST_DATABASE_URL")))
```

A fresh schema (`foundry_test_<suffix>`) is created and dropped automatically.
`testcase.WithPostgresFromEnv()` falls back to SQLite when
`TEST_DATABASE_URL` is unset; `TEST_REQUIRE_POSTGRES=1` turns the fallback into
a failure.

## 3. MySQL/MariaDB

```go
env := testcase.New(t,
    testcase.WithMySQL("mysql://foundry:foundry@127.0.0.1:3306/foundry"),
    testcase.WithMySQLAdmin("mysql://root:root@127.0.0.1:3306/"),
)
```

- A temporary database `foundry_test_<suffix>` is created, the schema is
  synchronised inside it, and it is dropped at cleanup.
- The admin DSN creates/drops the database and is also used for the test
  connection, so the app user does not need global privileges.
- Without `WithMySQLAdmin` the `WithMySQL` user must be able to `CREATE` and
  `DROP` databases.
- `WithMySQLFromEnv()` uses `TEST_MYSQL_URL` and `TEST_MYSQL_ADMIN_URL`;
  `TEST_REQUIRE_MYSQL=1` makes a missing DSN fatal.

The CI `mysql` matrix sets root-host access and `TEST_MYSQL_ADMIN_URL`, so the
same test runs against MariaDB 10.11/11 and MySQL 8.0/8.4.

## 4. Migrations, fixtures and transactions

```go
env := testcase.New(t, testcase.WithModels(schema))
env.LoadFixtures(t, "testdata/notes.json")
env.LoadFixtureData(t, []byte(`[{"model":"tests.Note","pk":10,"fields":{"Title":"Loaded"}}]`))

env.Transaction(t, func(ctx context.Context) {
    // every ORM call must use ctx; the transaction is rolled back afterwards
})
```

`WithMigrations` applies explicit migrations instead of auto-detected schema.
`WithoutSchema` skips schema creation. `Transaction` also rolls back after a
panic and re-panics.

## 5. Factories

```go
factory := testcase.NewFactory(t, func(user *auth.User, sequence int) {
    user.Username = fmt.Sprintf("user-%d", sequence)
    user.Email = fmt.Sprintf("user-%d@example.com", sequence)
})

built := factory.Build(func(user *auth.User) { user.FirstName = "Ada" })
created := factory.Create(env.Ctx)
many := factory.CreateMany(env.Ctx, 3)
```

- The sequence increments on every `Build`/`Create`.
- Defaults run first, then per-call overrides.
- `Create` calls `orm.Create` and fails the test on error.
- `CreateMany` is a convenience loop.
- `Reset` restarts the sequence.
- `testcase.Set(object, "Field", value)` assigns a field by Go name for
  overrides where a typed literal is verbose.

Factories use no reflection for construction, so models stay type-safe and
compile-time checked.
