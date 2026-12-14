package orm

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/rroblf01/foundry/v3/db/sqlite"
	"github.com/rroblf01/foundry/v3/internal/query"
)

type joinCountry struct {
	Model
	Name string `foundry:"CharField,max_length=100"`
}

func (joinCountry) Meta() Meta { return Meta{TableName: "jc_countries"} }

type joinCity struct {
	Model
	Name    string          `foundry:"CharField,max_length=100"`
	Country FK[joinCountry] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (joinCity) Meta() Meta { return Meta{TableName: "jc_cities"} }

type joinAddress struct {
	Model
	Street string       `foundry:"CharField,max_length=100"`
	City   FK[joinCity] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (joinAddress) Meta() Meta { return Meta{TableName: "jc_addresses"} }

type joinPerson struct {
	Model
	Name    string          `foundry:"CharField,max_length=100"`
	Address FK[joinAddress] `foundry:"ForeignKey,on_delete=CASCADE"`
}

func (joinPerson) Meta() Meta { return Meta{TableName: "jc_people"} }

func init() {
	Register[joinCountry]()
	Register[joinCity]()
	Register[joinAddress]()
	Register[joinPerson]()
}

func joinFixture(t *testing.T) *sqlite.DB {
	t.Helper()
	connection, err := sqlite.Open(filepath.Join(t.TempDir(), "joins.db"))
	if err != nil {
		t.Fatal(err)
	}
	previous := dbOverride
	dbOverride = connection
	t.Cleanup(func() {
		dbOverride = previous
		_ = connection.Close()
	})
	ctx := context.Background()
	for _, statement := range []string{
		`CREATE TABLE jc_countries (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE jc_cities (id INTEGER PRIMARY KEY, name TEXT NOT NULL, country_id INTEGER NOT NULL)`,
		`CREATE TABLE jc_addresses (id INTEGER PRIMARY KEY, street TEXT NOT NULL, city_id INTEGER NOT NULL)`,
		`CREATE TABLE jc_people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, address_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	return connection
}

func seedJoinFixture(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	wonderland := joinCountry{Name: "Wonderland"}
	other := joinCountry{Name: "Otherland"}
	for _, country := range []*joinCountry{&wonderland, &other} {
		if err := Create(ctx, country); err != nil {
			t.Fatal(err)
		}
	}
	capital := joinCity{Name: "Capital"}
	if err := capital.Country.Set(&wonderland); err != nil {
		t.Fatal(err)
	}
	elsewhere := joinCity{Name: "Elsewhere"}
	if err := elsewhere.Country.Set(&other); err != nil {
		t.Fatal(err)
	}
	for _, city := range []*joinCity{&capital, &elsewhere} {
		if err := Create(ctx, city); err != nil {
			t.Fatal(err)
		}
	}
	main := joinAddress{Street: "Main Street"}
	if err := main.City.Set(&capital); err != nil {
		t.Fatal(err)
	}
	otherStreet := joinAddress{Street: "Other Street"}
	if err := otherStreet.City.Set(&elsewhere); err != nil {
		t.Fatal(err)
	}
	for _, address := range []*joinAddress{&main, &otherStreet} {
		if err := Create(ctx, address); err != nil {
			t.Fatal(err)
		}
	}
	for _, person := range []struct {
		name    string
		address *joinAddress
	}{
		{"Alice", &main},
		{"Bob", &otherStreet},
		{"Carol", &main},
	} {
		item := joinPerson{Name: person.name}
		if err := item.Address.Set(person.address); err != nil {
			t.Fatal(err)
		}
		if err := Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
}

func personNames(items []joinPerson) []string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Name
	}
	sort.Strings(names)
	return names
}

func TestJoinNestedLookupMatchesSubquery(t *testing.T) {
	joinFixture(t)
	seedJoinFixture(t)
	ctx := context.Background()

	joinedQuery := Objects[joinPerson]().Filter("Address__City__Country__Name", "Wonderland")
	joined, err := joinedQuery.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	subquery, err := Objects[joinPerson]().FilterQ(Q("Address__City__Country__Name", "Wonderland")).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(personNames(joined), ","), strings.Join(personNames(subquery), ","); got != want {
		t.Fatalf("join names = %q, subquery names = %q", got, want)
	}
	if got := strings.Join(personNames(joined), ","); got != "Alice,Carol" {
		t.Fatalf("names = %q", got)
	}

	statement := Objects[joinPerson]().Filter("Address__City__Country__Name", "Wonderland").selectStatement(nil)
	sql, _, err := query.Compile(dbDialect{}, statement)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sql, "JOIN") || strings.Contains(sql, "IN (SELECT") {
		t.Fatalf("expected JOIN SQL, got:\n%s", sql)
	}

	excluded, err := Objects[joinPerson]().Exclude("Address__City__Country__Name", "Wonderland").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(personNames(excluded), ","); got != "Bob" {
		t.Fatalf("excluded = %q", got)
	}

	count, err := Objects[joinPerson]().Filter("Address__City__Country__Name", "Wonderland").Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("count = %d", count)
	}
}

func TestJoinNestedLookupUpdate(t *testing.T) {
	joinFixture(t)
	seedJoinFixture(t)
	ctx := context.Background()
	affected, err := Objects[joinPerson]().Filter("Address__City__Country__Name", "Wonderland").Update(ctx, "Name", "Renamed")
	if err != nil {
		t.Fatal(err)
	}
	if affected != 2 {
		t.Fatalf("affected = %d", affected)
	}
	var names []string
	for _, person := range mustAllPeople(t, ctx) {
		names = append(names, person.Name)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "Bob,Renamed,Renamed" {
		t.Fatalf("names = %v", names)
	}
}

func mustAllPeople(t *testing.T, ctx context.Context) []joinPerson {
	t.Helper()
	items, err := Objects[joinPerson]().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

type dbDialect struct{}

func (dbDialect) Name() string                  { return "test" }
func (dbDialect) Placeholder(int) string        { return "?" }
func (dbDialect) QuoteIdent(name string) string { return `"` + name + `"` }
func (dbDialect) SupportsReturning() bool       { return true }
func (dbDialect) LikeOperator(bool) string      { return "LIKE" }

func TestJoinNestedLookupPostgres(t *testing.T) {
	pool := integrationPool(t)
	ctx := context.Background()
	for _, statement := range []string{
		`DROP TABLE IF EXISTS jc_people`,
		`DROP TABLE IF EXISTS jc_addresses`,
		`DROP TABLE IF EXISTS jc_cities`,
		`DROP TABLE IF EXISTS jc_countries`,
		`CREATE TABLE jc_countries (id BIGSERIAL PRIMARY KEY, name VARCHAR(100) NOT NULL)`,
		`CREATE TABLE jc_cities (id BIGSERIAL PRIMARY KEY, name VARCHAR(100) NOT NULL, country_id BIGINT NOT NULL)`,
		`CREATE TABLE jc_addresses (id BIGSERIAL PRIMARY KEY, street VARCHAR(100) NOT NULL, city_id BIGINT NOT NULL)`,
		`CREATE TABLE jc_people (id BIGSERIAL PRIMARY KEY, name VARCHAR(100) NOT NULL, address_id BIGINT NOT NULL)`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, table := range []string{"jc_people", "jc_addresses", "jc_cities", "jc_countries"} {
			_, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS `+table)
		}
	})
	seedJoinFixture(t)

	joined, err := Objects[joinPerson]().Filter("Address__City__Country__Name", "Wonderland").All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	subquery, err := Objects[joinPerson]().FilterQ(Q("Address__City__Country__Name", "Wonderland")).All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(personNames(joined), ","), strings.Join(personNames(subquery), ","); got != want {
		t.Fatalf("join names = %q, subquery names = %q", got, want)
	}
	affected, err := Objects[joinPerson]().Filter("Address__City__Country__Name", "Wonderland").Update(ctx, "Name", "Renamed")
	if err != nil {
		t.Fatal(err)
	}
	if affected != 2 {
		t.Fatalf("affected = %d", affected)
	}
}
