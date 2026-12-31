// Package templatehook lets the ORM answer template lookups, so that the
// templates package does not depend on it.
package templatehook

import "context"

// Many is a related collection that has not been loaded yet. Templates reach
// its rows with .all and their number with .count.
type Many struct {
	Load func(context.Context) (any, error)
}

// TemplateAll loads the related rows.
func (m *Many) TemplateAll(ctx context.Context) (any, error) { return m.Load(ctx) }

// Reverse resolves name as a reverse relation of the model object: a Many, or
// for a one-to-one relation the related object, nil when there is none. It
// reports whether name is such a relation. The ORM sets it.
var Reverse func(ctx context.Context, object any, name string) (any, bool, error)
