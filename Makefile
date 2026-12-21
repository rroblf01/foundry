.PHONY: all fmt vet test test-race test-postgres test-sqlite coverage fuzz-smoke verify docs-install docs-serve docs-build docs-build-en docs-serve-en integration-up integration-down integration-test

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
	TEST_DATABASE_URL='$(PG_URL)' TEST_REQUIRE_SERVICES=TEST_DATABASE_URL go test ./orm ./migrations ./forms ./contrib/admin ./fixtures ./sessions ./cache ./testcase ./contrib/auth ./contrib/postgres ./db/postgres ./db/sqlite ./internal/query ./i18n ./channels

integration-up:
	tools/integration.sh up

integration-test:
	tools/integration.sh test

integration-down:
	tools/integration.sh down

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

docs-build-en:
	$(DOCS_VENV)/bin/python tools/build_docs_en.py --site-dir site/en

docs-build:
	@tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	if [ -d site/en ]; then cp -a site/en "$$tmp/en"; fi; \
	$(DOCS_VENV)/bin/mkdocs build --strict; \
	if [ -d "$$tmp/en" ]; then rm -rf site/en; cp -a "$$tmp/en" site/en; fi; \
	$(DOCS_VENV)/bin/python tools/build_docs_en.py --site-dir site/en

docs-serve-en:
	FOUNDRY_DOCS_VERSION=$$(sed -n 's/.*Version = "\(.*\)"/\1/p' internal/buildinfo/buildinfo.go) $(DOCS_VENV)/bin/mkdocs serve -f mkdocs.en.yml --site-dir site-en
