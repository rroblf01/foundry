.PHONY: all fmt vet test test-race test-postgres test-sqlite coverage fuzz-smoke verify docs-install docs-serve docs-build

DOCS_VENV ?= .venv-docs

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

coverage:
	tools/check_coverage.sh

fuzz-smoke:
	go test ./db/sqlite -run '^$$' -fuzz FuzzParseSQL -fuzztime=30s
	go test ./db/sqlite -run '^$$' -fuzz FuzzDecodeRecord -fuzztime=30s
	go test ./forms -run '^$$' -fuzz FuzzFormBinding -fuzztime=30s
	go test ./i18n -run '^$$' -fuzz FuzzPluralDecimal -fuzztime=30s

verify: vet test-race

docs-install:
	python3 -m venv $(DOCS_VENV)
	$(DOCS_VENV)/bin/pip install -r requirements-docs.txt

docs-serve:
	$(DOCS_VENV)/bin/mkdocs serve

docs-build:
	$(DOCS_VENV)/bin/mkdocs build --strict
