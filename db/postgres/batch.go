package postgres

import (
	"bytes"
	"context"
	"errors"

	"github.com/rroblf01/foundry/v3/db"
)

// BatchQuery is one statement in a pipelined batch.
type BatchQuery struct {
	SQL  string
	Args []any
}

// QueryBatch pipelines several statements over one connection and returns one
// result set per statement. Statements are not wrapped in an implicit
// transaction; use an ORM transaction or explicit BEGIN/COMMIT when atomicity
// is required. If any statement returns a server error, the remaining
// responses are drained so the connection stays reusable, and the first error
// is returned.
func (p *Pool) QueryBatch(ctx context.Context, queries []BatchQuery) ([]db.Rows, error) {
	results, err := p.queryBatch(ctx, queries)
	if err != nil {
		return nil, err
	}
	rows := make([]db.Rows, len(results))
	for i := range results {
		rows[i] = results[i]
	}
	return rows, nil
}

// ExecBatch pipelines statements and returns their affected-row results.
func (p *Pool) ExecBatch(ctx context.Context, queries []BatchQuery) ([]db.Result, error) {
	results, err := p.queryBatch(ctx, queries)
	if err != nil {
		return nil, err
	}
	out := make([]db.Result, len(results))
	for i := range results {
		out[i] = db.Result{RowsAffected: results[i].affected}
	}
	return out, nil
}

func (p *Pool) queryBatch(ctx context.Context, queries []BatchQuery) ([]*rows, error) {
	if len(queries) == 0 {
		return []*rows{}, nil
	}
	c, err := p.acquire(ctx)
	if err != nil {
		return nil, err
	}
	results, err := c.queryBatch(ctx, queries)
	p.release(c)
	return results, err
}

func (c *conn) queryBatch(ctx context.Context, queries []BatchQuery) ([]*rows, error) {
	var results []*rows
	err := c.run(ctx, func() error {
		var buf bytes.Buffer
		names := make([]string, len(queries))
		for i, statement := range queries {
			if len(statement.Args) == 0 {
				appendMessageTo(&buf, 'Q', cString(statement.SQL))
				continue
			}
			name, err := c.queueExtendedTo(&buf, statement.SQL, statement.Args)
			if err != nil {
				return err
			}
			names[i] = name
		}
		if _, err := c.bw.Write(buf.Bytes()); err != nil {
			return err
		}
		if err := c.bw.Flush(); err != nil {
			return err
		}
		results = make([]*rows, len(queries))
		var firstErr error
		for i := range queries {
			result, err := c.readResults()
			if err != nil {
				var serverErr *db.Error
				if !errors.As(err, &serverErr) {
					return err
				}
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			results[i] = result
			if names[i] != "" {
				c.rememberStatement(queries[i].SQL, names[i], result.fields)
			}
		}
		if firstErr != nil {
			return firstErr
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}
