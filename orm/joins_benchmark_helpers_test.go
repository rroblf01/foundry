package orm

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/rroblf01/foundry/v3/db/sqlite"
)

func sqliteBenchmarkDB(path string) (*sqlite.DB, error) {
	connection, err := sqlite.Open(filepath.Join(path))
	if err != nil {
		return nil, err
	}
	for _, statement := range []string{
		`DROP TABLE IF EXISTS jc_people`,
		`DROP TABLE IF EXISTS jc_addresses`,
		`DROP TABLE IF EXISTS jc_cities`,
		`DROP TABLE IF EXISTS jc_countries`,
		`CREATE TABLE jc_countries (id INTEGER PRIMARY KEY, name TEXT NOT NULL)`,
		`CREATE TABLE jc_cities (id INTEGER PRIMARY KEY, name TEXT NOT NULL, country_id INTEGER NOT NULL)`,
		`CREATE TABLE jc_addresses (id INTEGER PRIMARY KEY, street TEXT NOT NULL, city_id INTEGER NOT NULL)`,
		`CREATE TABLE jc_people (id INTEGER PRIMARY KEY, name TEXT NOT NULL, address_id INTEGER NOT NULL)`,
	} {
		if _, err := connection.Exec(context.Background(), statement); err != nil {
			connection.Close()
			return nil, err
		}
	}
	return connection, nil
}

func seedJoinBenchmark(ctx context.Context, connection *sqlite.DB) error {
	const countries = 5
	const cities = 10
	const addresses = 100
	const people = 100
	insert := func(table string, columns int, rows [][]any) error {
		for start := 0; start < len(rows); start += 100 {
			end := start + 100
			if end > len(rows) {
				end = len(rows)
			}
			var builder strings.Builder
			builder.WriteString("INSERT INTO ")
			builder.WriteString(table)
			builder.WriteString(" VALUES ")
			args := make([]any, 0, (end-start)*columns)
			for i := start; i < end; i++ {
				if i > start {
					builder.WriteString(",")
				}
				builder.WriteString("(")
				for j := 0; j < columns; j++ {
					if j > 0 {
						builder.WriteString(",")
					}
					builder.WriteString("?")
					args = append(args, rows[i][j])
				}
				builder.WriteString(")")
			}
			if _, err := connection.Exec(ctx, builder.String(), args...); err != nil {
				return err
			}
		}
		return nil
	}
	countryRows := make([][]any, countries)
	for i := 0; i < countries; i++ {
		countryRows[i] = []any{int64(i + 1), fmt.Sprintf("Country %d", i+1)}
	}
	if err := insert("jc_countries", 2, countryRows); err != nil {
		return err
	}
	cityRows := make([][]any, cities)
	for i := 0; i < cities; i++ {
		cityRows[i] = []any{int64(i + 1), fmt.Sprintf("City %d", i+1), int64(i%countries + 1)}
	}
	if err := insert("jc_cities", 3, cityRows); err != nil {
		return err
	}
	addressRows := make([][]any, addresses)
	for i := 0; i < addresses; i++ {
		addressRows[i] = []any{int64(i + 1), fmt.Sprintf("Street %d", i+1), int64(i%cities + 1)}
	}
	if err := insert("jc_addresses", 3, addressRows); err != nil {
		return err
	}
	peopleRows := make([][]any, people)
	for i := 0; i < people; i++ {
		peopleRows[i] = []any{int64(i + 1), fmt.Sprintf("Person %d", i+1), int64(i%addresses + 1)}
	}
	return insert("jc_people", 3, peopleRows)
}
