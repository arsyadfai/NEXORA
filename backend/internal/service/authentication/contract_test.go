package authentication

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
)

const transactionTestDriverName = "nexora_authentication_transaction_test"

type transactionTestDriver struct {
	begins    atomic.Int32
	commits   atomic.Int32
	rollbacks atomic.Int32
}

var transactionTestDriverInstance = &transactionTestDriver{}

func init() {
	sql.Register(transactionTestDriverName, transactionTestDriverInstance)
}

func (d *transactionTestDriver) Open(string) (driver.Conn, error) {
	return &transactionTestConn{driver: d}, nil
}

type transactionTestConn struct{ driver *transactionTestDriver }

func (*transactionTestConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepare is not supported by transaction test driver")
}
func (*transactionTestConn) Close() error { return nil }
func (c *transactionTestConn) Begin() (driver.Tx, error) {
	c.driver.begins.Add(1)
	return transactionTestTx{driver: c.driver}, nil
}

type transactionTestTx struct{ driver *transactionTestDriver }

func (tx transactionTestTx) Commit() error {
	tx.driver.commits.Add(1)
	return nil
}
func (tx transactionTestTx) Rollback() error {
	tx.driver.rollbacks.Add(1)
	return nil
}

type transactionCapturingSession struct{ tx *sql.Tx }

func (r *transactionCapturingSession) Create(_ context.Context, tx *sql.Tx, _ NewSession) error {
	r.tx = tx
	return nil
}

type transactionCapturingIdentity struct{ tx *sql.Tx }

func (r *transactionCapturingIdentity) FindByEmail(context.Context, string) (*UserCredential, error) {
	return nil, errors.New("unexpected email lookup in transaction test")
}
func (r *transactionCapturingIdentity) FindForAuthentication(_ context.Context, tx *sql.Tx, _ uint64) (*UserCredential, error) {
	r.tx = tx
	return nil, nil
}

type transactionCapturingAudit struct{ tx *sql.Tx }

func (r *transactionCapturingAudit) RecordLogin(_ context.Context, tx *sql.Tx, _ LoginAuditEvent) error {
	r.tx = tx
	return nil
}

func TestSQLTransactionRunnerSharesConcreteTransactionHandle(t *testing.T) {
	driverInstance := transactionTestDriverInstance
	driverInstance.begins.Store(0)
	driverInstance.commits.Store(0)
	driverInstance.rollbacks.Store(0)
	db, err := sql.Open(transactionTestDriverName, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	session := &transactionCapturingSession{}
	audit := &transactionCapturingAudit{}
	identity := &transactionCapturingIdentity{}
	runner := SQLTransactionRunner{DB: db}
	var callbackTx *sql.Tx
	err = runner.WithinTransaction(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		callbackTx = tx
		if _, err := identity.FindForAuthentication(ctx, tx, 1); err != nil {
			return err
		}
		if err := session.Create(ctx, tx, NewSession{UserID: 1, TokenHash: "hash"}); err != nil {
			return err
		}
		return audit.RecordLogin(ctx, tx, LoginAuditEvent{Outcome: "success"})
	})
	if err != nil {
		t.Fatalf("WithinTransaction() error = %v", err)
	}
	if callbackTx == nil {
		t.Fatal("transaction callback did not receive a concrete transaction")
	}
	if identity.tx != callbackTx || session.tx != callbackTx || audit.tx != callbackTx {
		t.Fatal("identity, session, and audit repositories did not receive the callback transaction")
	}
	if got := driverInstance.begins.Load(); got != 1 {
		t.Fatalf("transactions begun = %d, want 1", got)
	}
	if got := driverInstance.commits.Load(); got != 1 {
		t.Fatalf("transactions committed = %d, want 1", got)
	}
	if got := driverInstance.rollbacks.Load(); got != 0 {
		t.Fatalf("transactions rolled back = %d, want 0", got)
	}
}

func TestSQLTransactionRunnerRollsBackAndReturnsCallbackError(t *testing.T) {
	driverInstance := transactionTestDriverInstance
	driverInstance.begins.Store(0)
	driverInstance.commits.Store(0)
	driverInstance.rollbacks.Store(0)
	db, err := sql.Open(transactionTestDriverName, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	callbackErr := errors.New("callback rejected transaction")
	err = (SQLTransactionRunner{DB: db}).WithinTransaction(context.Background(), func(_ context.Context, tx *sql.Tx) error {
		if tx == nil {
			return errors.New("transaction callback received nil transaction")
		}
		return callbackErr
	})
	if !errors.Is(err, callbackErr) {
		t.Fatalf("WithinTransaction() error = %v, want callback error", err)
	}
	if got := driverInstance.begins.Load(); got != 1 {
		t.Fatalf("transactions begun = %d, want 1", got)
	}
	if got := driverInstance.rollbacks.Load(); got != 1 {
		t.Fatalf("transactions rolled back = %d, want 1", got)
	}
	if got := driverInstance.commits.Load(); got != 0 {
		t.Fatalf("transactions committed = %d, want 0", got)
	}
}

func TestSQLTransactionRunnerRejectsInvalidConfiguration(t *testing.T) {
	var nilDB *sql.DB
	callbackCalled := false
	if err := (SQLTransactionRunner{DB: nilDB}).WithinTransaction(context.Background(), func(context.Context, *sql.Tx) error {
		callbackCalled = true
		return nil
	}); !errors.Is(err, ErrDependencyFailure) {
		t.Fatalf("nil DB error = %v, want ErrDependencyFailure", err)
	}
	if callbackCalled {
		t.Fatal("callback ran with nil database")
	}

	db, err := sql.Open(transactionTestDriverName, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := (SQLTransactionRunner{DB: db}).WithinTransaction(context.Background(), nil); !errors.Is(err, ErrDependencyFailure) {
		t.Fatalf("nil callback error = %v, want ErrDependencyFailure", err)
	}
}

func TestAuthenticationErrorsSeparateSafeRejectionFromInternalFailure(t *testing.T) {
	if ErrAuthenticationFailed == ErrDependencyFailure {
		t.Fatal("authentication rejection and dependency failure must be distinct")
	}
	for _, err := range []error{ErrAuthenticationFailed, ErrInvalidInput, ErrDependencyFailure} {
		message := strings.ToLower(err.Error())
		for _, sensitive := range []string{"password", "token", "hash", "account", "email"} {
			if strings.Contains(message, sensitive) {
				t.Errorf("error %q exposes sensitive detail %q", err, sensitive)
			}
		}
	}
	if !errors.Is(ErrAuthenticationFailed, ErrAuthenticationFailed) {
		t.Fatal("authentication failure sentinel must support errors.Is")
	}
	if errors.Is(fmt.Errorf("%w: database unavailable", ErrDependencyFailure), ErrAuthenticationFailed) {
		t.Fatal("internal dependency failure must not map to generic authentication rejection")
	}
}
