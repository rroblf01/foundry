package sqlite

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Analyze rebuilds sqlite_stat1 with table and index statistics. The native
// executor does not depend on these rows, but external SQLite tools do.
func (db *DB) Analyze(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return db.writeTransaction(func() error {
		if _, ok := db.Table("sqlite_stat1"); !ok {
			columns := []Column{{Name: "tbl"}, {Name: "idx"}, {Name: "stat"}}
			if err := db.createTable("sqlite_stat1", columns, nil, nil, nil, false, false); err != nil {
				return err
			}
		}
		if _, err := db.execute("DELETE FROM sqlite_stat1", nil); err != nil {
			return err
		}
		tables := append([]Table(nil), db.Tables()...)
		sort.Slice(tables, func(i, j int) bool { return tables[i].Name < tables[j].Name })
		for _, table := range tables {
			if strings.HasPrefix(strings.ToLower(table.Name), "sqlite_") {
				continue
			}
			columns, err := db.Columns(table.Name)
			if err != nil {
				return err
			}
			rows, err := db.loadRawRows(table.Name)
			if err != nil {
				return err
			}
			if _, err := db.execute(
				"INSERT INTO sqlite_stat1 (tbl, idx, stat) VALUES (?, ?, ?)",
				[]any{table.Name, nil, strconv.Itoa(len(rows))}); err != nil {
				return err
			}
			indexes, err := db.indexesFor(table.Name)
			if err != nil {
				return err
			}
			for _, index := range indexes {
				if len(index.Columns) == 0 {
					continue
				}
				positions := make([]int, 0, len(index.Columns))
				valid := true
				for _, name := range index.Columns {
					position := findColumn(columns, name)
					if position < 0 {
						valid = false
						break
					}
					positions = append(positions, position)
				}
				if !valid {
					continue
				}
				distinct := make(map[string]bool, len(rows))
				for _, row := range rows {
					var key strings.Builder
					for _, position := range positions {
						if position < len(row.values) {
							fmt.Fprintf(&key, "%v\x1f", row.values[position])
						}
					}
					distinct[key.String()] = true
				}
				average := 0
				if len(distinct) > 0 {
					average = (len(rows) + len(distinct) - 1) / len(distinct)
				}
				stat := fmt.Sprintf("%d %d", len(rows), average)
				if _, err := db.execute(
					"INSERT INTO sqlite_stat1 (tbl, idx, stat) VALUES (?, ?, ?)",
					[]any{table.Name, index.Name, stat}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
