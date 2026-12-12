.PHONY: all fmt vet test test-race test-postgres test-sqlite verify

PG_URL ?= postgres://foundry:foundry@127.0.0.1:5432/foundry?sslmode=disable

all: verify

fmt:
	gofmt -l -w .

vet:
	go vet ./...

test:
	go test ./...

test-race:
	go test -race ./...

# Integration packages that need a live PostgreSQL server.
test-postgres:
	TEST_DATABASE_URL='$(PG_URL)' go test ./orm ./migrations ./forms ./contrib/admin ./fixtures ./sessions ./cache ./testcase ./contrib/auth ./db/postgres ./db/sqlite ./internal/query ./i18n

# SQLite engine and SQL-compiler tests; the sqlite3 CLI is an oracle only.
test-sqlite:
	go test ./db/sqlite ./internal/query ./orm

verify: vet test-race
