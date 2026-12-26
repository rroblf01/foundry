package migrations

import (
	"context"
	"sync"

	"github.com/rroblf01/foundry/v3/db"
)

// Prerequisite prepares a connection before migrations are applied. It is used
// by built-in applications whose tables migrations may depend on.
type Prerequisite func(context.Context, db.DB) error

var prerequisites struct {
	sync.RWMutex
	funcs []Prerequisite
}

// RegisterPrerequisite registers a setup function that runs before pending
// migrations are applied to a connection.
func RegisterPrerequisite(fn Prerequisite) {
	if fn == nil {
		return
	}
	prerequisites.Lock()
	defer prerequisites.Unlock()
	prerequisites.funcs = append(prerequisites.funcs, fn)
}

func runPrerequisites(ctx context.Context, connection db.DB) error {
	prerequisites.RLock()
	hooks := append([]Prerequisite(nil), prerequisites.funcs...)
	prerequisites.RUnlock()
	for _, hook := range hooks {
		if err := hook(ctx, connection); err != nil {
			return err
		}
	}
	return nil
}
