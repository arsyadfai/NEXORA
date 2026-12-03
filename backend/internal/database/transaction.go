package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Beginner is implemented by *sql.DB and keeps transaction creation testable.
type Beginner interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

// WithinTransaction commits callback changes together, or rolls them back.
// The callback receives only the transaction so its writes can share atomicity.
func WithinTransaction(ctx context.Context, db Beginner, fn func(*sql.Tx) error) (err error) {
	if db == nil || fn == nil {
		return errors.New("transaction database and callback are required")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	finished := false
	defer func() {
		if recovered := recover(); recovered != nil {
			if !finished {
				if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
					// Preserve the panic; rollback failure cannot replace it.
				}
			}
			panic(recovered)
		}
	}()

	if err = fn(tx); err != nil {
		rollbackErr := tx.Rollback()
		finished = true
		if rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			return errors.Join(err, fmt.Errorf("rollback transaction: %w", rollbackErr))
		}
		return err
	}
	if err = tx.Commit(); err != nil {
		finished = true
		return fmt.Errorf("commit transaction: %w", err)
	}
	finished = true
	return nil
}
