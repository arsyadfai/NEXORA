package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
)

type txDriver struct {
	commitErr, rollbackErr error
	commits, rollbacks     *int32
}

func (d *txDriver) Open(string) (driver.Conn, error) { return &txConn{d: d}, nil }

type txConn struct{ d *txDriver }

func (c *txConn) Prepare(string) (driver.Stmt, error)                          { return nil, errors.New("not supported") }
func (c *txConn) Close() error                                                 { return nil }
func (c *txConn) Begin() (driver.Tx, error)                                    { return &txState{d: c.d}, nil }
func (c *txConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) { return c.Begin() }

type txState struct{ d *txDriver }

func (t *txState) Commit() error   { atomic.AddInt32(t.d.commits, 1); return t.d.commitErr }
func (t *txState) Rollback() error { atomic.AddInt32(t.d.rollbacks, 1); return t.d.rollbackErr }

var testDriverID int32

func openTransactionTestDB(t *testing.T, commitErr, rollbackErr error) (*sql.DB, *int32, *int32) {
	t.Helper()
	var commits, rollbacks int32
	id := atomic.AddInt32(&testDriverID, 1)
	driverName := fmt.Sprintf("nexora-transaction-test-%d", id)
	driverInstance := &txDriver{commitErr: commitErr, rollbackErr: rollbackErr, commits: &commits, rollbacks: &rollbacks}
	sql.Register(driverName, driverInstance)
	db, err := sql.Open(driverName, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, &commits, &rollbacks
}

func TestWithinTransactionCommitsOnSuccess(t *testing.T) {
	db, commits, rollbacks := openTransactionTestDB(t, nil, nil)
	if err := WithinTransaction(context.Background(), db, func(*sql.Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(commits) != 1 || atomic.LoadInt32(rollbacks) != 0 {
		t.Fatalf("commit/rollback = %d/%d", *commits, *rollbacks)
	}
}

func TestWithinTransactionRollsBackCallbackFailure(t *testing.T) {
	want := errors.New("callback failed")
	db, commits, rollbacks := openTransactionTestDB(t, nil, nil)
	err := WithinTransaction(context.Background(), db, func(*sql.Tx) error { return want })
	if !errors.Is(err, want) || atomic.LoadInt32(commits) != 0 || atomic.LoadInt32(rollbacks) != 1 {
		t.Fatalf("error=%v commit/rollback=%d/%d", err, *commits, *rollbacks)
	}
}

func TestWithinTransactionReportsCommitFailure(t *testing.T) {
	want := errors.New("commit failed")
	db, commits, rollbacks := openTransactionTestDB(t, want, nil)
	err := WithinTransaction(context.Background(), db, func(*sql.Tx) error { return nil })
	if !errors.Is(err, want) || atomic.LoadInt32(commits) != 1 || atomic.LoadInt32(rollbacks) != 0 {
		t.Fatalf("error=%v commit/rollback=%d/%d", err, *commits, *rollbacks)
	}
}

func TestWithinTransactionRollbackErrorDoesNotHideCallbackError(t *testing.T) {
	callbackErr, rollbackErr := errors.New("callback failed"), errors.New("rollback failed")
	db, _, rollbacks := openTransactionTestDB(t, nil, rollbackErr)
	err := WithinTransaction(context.Background(), db, func(*sql.Tx) error { return callbackErr })
	if !errors.Is(err, callbackErr) || !errors.Is(err, rollbackErr) || atomic.LoadInt32(rollbacks) != 1 {
		t.Fatalf("error=%v rollbacks=%d", err, *rollbacks)
	}
}

func TestWithinTransactionRollsBackAndRethrowsPanic(t *testing.T) {
	db, commits, rollbacks := openTransactionTestDB(t, nil, errors.New("rollback failed"))
	defer func() {
		if got := recover(); got != "panic sentinel" {
			t.Fatalf("panic=%v", got)
		}
		if atomic.LoadInt32(commits) != 0 || atomic.LoadInt32(rollbacks) != 1 {
			t.Fatalf("commit/rollback=%d/%d", *commits, *rollbacks)
		}
	}()
	_ = WithinTransaction(context.Background(), db, func(*sql.Tx) error { panic("panic sentinel") })
}
