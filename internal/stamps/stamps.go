// Package stamps maintains timestamps that are stored as text.
package stamps

import (
	"context"
	"fmt"
	"time"

	"github.com/rroblf01/foundry/v3/db"
)

// Layout is fixed-width so that stored UTC timestamps sort and compare as
// strings in chronological order.
const Layout = "2006-01-02T15:04:05.000000000Z07:00"

const width = len("2006-01-02T15:04:05.000000000Z")

const batch = 500

// Widen rewrites the values of column written in the variable-width RFC 3339
// format of earlier releases, which sorted out of order. key names a unique
// column of table. Empty and unparsable values are left alone.
func Widen(ctx context.Context, database db.DB, table, key, column string) error {
	dialect := database.Dialect()
	t, k, c := dialect.QuoteIdent(table), dialect.QuoteIdent(key), dialect.QuoteIdent(column)
	query := fmt.Sprintf(`SELECT %s, %s FROM %s WHERE %s LIKE %s AND LENGTH(%s) < %d AND %s > %s ORDER BY %s LIMIT %d`,
		k, c, t, c, dialect.Placeholder(1), c, width, k, dialect.Placeholder(2), k, batch)
	update := fmt.Sprintf(`UPDATE %s SET %s = %s WHERE %s = %s`, t, c, dialect.Placeholder(1), k, dialect.Placeholder(2))
	type row struct {
		key   any
		value string
	}
	// after starts below any integer or string key.
	var after any = ""
	if key == "id" {
		after = int64(0)
	}
	for {
		rows, err := database.Query(ctx, query, "%Z", after)
		if err != nil {
			return err
		}
		var found []row
		for rows.Next() {
			var r row
			var id int64
			var name string
			if key == "id" {
				err = rows.Scan(&id, &r.value)
				r.key = id
			} else {
				err = rows.Scan(&name, &r.value)
				r.key = name
			}
			if err != nil {
				rows.Close()
				return err
			}
			found = append(found, r)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, r := range found {
			parsed, err := time.Parse(time.RFC3339Nano, r.value)
			if err != nil {
				continue
			}
			if _, err := database.Exec(ctx, update, parsed.UTC().Format(Layout), r.key); err != nil {
				return err
			}
		}
		if len(found) < batch {
			return nil
		}
		after = found[len(found)-1].key
	}
}
