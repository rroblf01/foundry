package orm

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/rroblf01/foundry/v3/db"
	"github.com/rroblf01/foundry/v3/errs"
)

var savepointCounter atomic.Int64

// Atomic runs fn inside a database transaction. Returning an error rolls the
// transaction back; returning nil commits it. Nested calls use savepoints, like
// Django's transaction.atomic.
//
//	err := foundry.Atomic(ctx, func(ctx context.Context) error {
//		if err := foundry.Create(ctx, &post); err != nil {
//			return err
//		}
//		return foundry.Objects[Comment]().Create(ctx, &comment)
//	})
//
// The following panics are rolled back and re-raised.
func Atomic(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	return AtomicOn(ctx, defaultTransactionAlias(), fn)
}

// AtomicOn runs fn inside a transaction on a specific database alias. Use it
// with custom routers whose write alias cannot be inferred from a
// ReadReplicaRouter. Transactions always run on a primary/write alias; inside
// the callback ORM calls use the transaction regardless of their read alias.
func AtomicOn(ctx context.Context, alias string, fn func(ctx context.Context) error) (err error) {
	if tx, ok := txFromContext(ctx); ok {
		return atomicNested(ctx, tx, fn)
	}
	connection, err := database(ctx, alias)
	if err != nil {
		return err
	}
	beginner, ok := connection.(interface {
		Begin(context.Context) (db.Tx, error)
	})
	if !ok {
		return errs.ImproperlyConfigured("foundry: this database handle cannot start transactions")
	}
	tx, err := beginner.Begin(ctx)
	if err != nil {
		return fmt.Errorf("foundry: begin transaction: %w", err)
	}
	txCtx := contextWithTx(ctx, txConn{Tx: tx, dialect: connection.Dialect()})

	defer func() {
		if recovered := recover(); recovered != nil {
			if rollbackErr := tx.Rollback(context.Background()); rollbackErr != nil {
				panic(fmt.Errorf("%v (rollback failed: %w)", recovered, rollbackErr))
			}
			panic(recovered)
		}
		if err != nil {
			_ = tx.Rollback(context.Background())
			return
		}
		if commitErr := tx.Commit(ctx); commitErr != nil {
			err = fmt.Errorf("foundry: commit transaction: %w", commitErr)
		}
	}()

	err = fn(txCtx)
	return err
}

func atomicNested(ctx context.Context, tx conn, fn func(ctx context.Context) error) (err error) {
	name := fmt.Sprintf("foundry_sp_%d", savepointCounter.Add(1))
	if _, err := tx.Exec(ctx, "SAVEPOINT "+name); err != nil {
		return fmt.Errorf("foundry: create savepoint: %w", err)
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			_, _ = tx.Exec(context.Background(), "ROLLBACK TO SAVEPOINT "+name)
			panic(recovered)
		}
		if err != nil {
			_, _ = tx.Exec(context.Background(), "ROLLBACK TO SAVEPOINT "+name)
		}
	}()
	if err := fn(ctx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "RELEASE SAVEPOINT "+name); err != nil {
		return fmt.Errorf("foundry: release savepoint: %w", err)
	}
	return nil
}

// WithTx attaches tx to ctx so ORM calls run on that transaction. It is used
// by migration RunPython functions, which receive the migration transaction.
func WithTx(ctx context.Context, tx db.Tx) context.Context {
	return contextWithTx(ctx, txConn{Tx: tx, dialect: tx.Dialect()})
}

// InAtomic reports whether the context carries an active transaction.
func InAtomic(ctx context.Context) bool {
	_, ok := txFromContext(ctx)
	return ok
}

// ErrNoTransaction is returned by transaction-only helpers when the context is
// not inside Atomic.
var ErrNoTransaction = errs.ImproperlyConfigured("foundry: no active transaction in this context")

// AtomicWrite starts a transaction on the write alias routed for model.
func AtomicWrite(ctx context.Context, model string, fn func(ctx context.Context) error) error {
	return AtomicOn(ctx, WriteDatabaseFor(model), fn)
}

func defaultTransactionAlias() string {
	routerMu.RLock()
	snapshot := append([]Router(nil), routers...)
	routerMu.RUnlock()
	for _, router := range snapshot {
		if primary, ok := router.(interface{ PrimaryAlias() string }); ok {
			if alias := primary.PrimaryAlias(); alias != "" {
				return alias
			}
		}
	}
	return ""
}
