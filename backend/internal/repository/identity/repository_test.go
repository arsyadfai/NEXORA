package identity

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

type fakeRow struct {
	value any
	err   error
}

func (r fakeRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	switch p := dest[0].(type) {
	case *uint64:
		*p = r.value.(uint64)
	case *int:
		*p = r.value.(int)
	}
	return nil
}

type fakeResult struct {
	id  int64
	err error
}

func (r fakeResult) LastInsertId() (int64, error) { return r.id, r.err }
func (r fakeResult) RowsAffected() (int64, error) { return 1, nil }

type fakeExecutor struct {
	queries    []string
	args       [][]any
	rowErrors  []error
	execErrors []error
	rows       []any
	result     sql.Result
}

func (f *fakeExecutor) QueryRowContext(_ context.Context, q string, args ...any) Scanner {
	f.queries = append(f.queries, q)
	f.args = append(f.args, args)
	i := len(f.queries) - 1
	if i < len(f.rowErrors) && f.rowErrors[i] != nil {
		return fakeRow{err: f.rowErrors[i]}
	}
	if i >= len(f.rows) {
		return fakeRow{err: errors.New("fake row value unavailable")}
	}
	return fakeRow{value: f.rows[i]}
}
func (f *fakeExecutor) ExecContext(_ context.Context, q string, args ...any) (sql.Result, error) {
	f.queries = append(f.queries, q)
	f.args = append(f.args, args)
	i := len(f.queries) - 1
	if i < len(f.execErrors) && f.execErrors[i] != nil {
		return nil, f.execErrors[i]
	}
	if f.result != nil {
		return f.result, nil
	}
	return fakeResult{id: 42}, nil
}

func TestLockAdministratorRole(t *testing.T) {
	f := &fakeExecutor{rows: []any{uint64(7)}}
	id, err := newRepository(f).LockAdministratorRole(context.Background())
	if err != nil || id != 7 || !strings.Contains(f.queries[0], "FOR UPDATE") || f.args[0][0] != "administrator" {
		t.Fatalf("id=%d err=%v query=%q", id, err, f.queries[0])
	}
}
func TestLockAdministratorRoleNotFound(t *testing.T) {
	f := &fakeExecutor{rowErrors: []error{sql.ErrNoRows}}
	_, err := newRepository(f).LockAdministratorRole(context.Background())
	if !errors.Is(err, ErrAdministratorRoleNotFound) {
		t.Fatalf("error=%v", err)
	}
}
func TestBootstrapAlreadyDoneChecksAllAssignments(t *testing.T) {
	f := &fakeExecutor{rows: []any{uint64(3), 1}}
	r := newRepository(f)
	roleID, err := r.LockAdministratorRole(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	exists, err := r.HasAdministratorAssignment(context.Background(), roleID)
	if err != nil || !exists || strings.Contains(strings.ToLower(f.queries[1]), "status") || strings.Contains(strings.ToLower(f.queries[1]), "deleted_at") {
		t.Fatalf("exists=%v err=%v query=%q", exists, err, f.queries[1])
	}
}
func TestHasAdministratorAssignmentScanError(t *testing.T) {
	want := errors.New("scan failure")
	f := &fakeExecutor{rowErrors: []error{want}}
	_, err := newRepository(f).HasAdministratorAssignment(context.Background(), 7)
	if !errors.Is(err, want) {
		t.Fatalf("error=%v, want %v", err, want)
	}
}
func TestCreateUserAndAssignment(t *testing.T) {
	f := &fakeExecutor{}
	r := newRepository(f)
	id, err := r.CreateUser(context.Background(), "uuid", "admin@example.test", "Admin", "hash")
	if err != nil || id != 42 || len(f.args[0]) != 4 || !strings.Contains(f.queries[0], "VALUES (?, ?, ?, ?, 'active', FALSE, NULL)") {
		t.Fatalf("id=%d err=%v", id, err)
	}
	if err := r.CreateAdministratorAssignment(context.Background(), id, 7); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.queries[1], "granted_by_user_id) VALUES (?, ?, NULL)") {
		t.Fatal(f.queries[1])
	}
}
func TestCreateUserLastInsertIDErrors(t *testing.T) {
	want := errors.New("last insert id failure")
	if _, err := newRepository(&fakeExecutor{result: fakeResult{err: want}}).CreateUser(context.Background(), "u", "e", "d", "h"); !errors.Is(err, want) {
		t.Fatalf("error=%v, want %v", err, want)
	}
	for _, id := range []int64{0, -1} {
		if _, err := newRepository(&fakeExecutor{result: fakeResult{id: id}}).CreateUser(context.Background(), "u", "e", "d", "h"); err == nil {
			t.Fatalf("id=%d: expected error", id)
		}
	}
}
func TestCreateAdministratorAssignmentExecError(t *testing.T) {
	want := errors.New("assignment insert failure")
	f := &fakeExecutor{execErrors: []error{want}}
	err := newRepository(f).CreateAdministratorAssignment(context.Background(), 5, 7)
	if !errors.Is(err, want) {
		t.Fatalf("error=%v, want %v", err, want)
	}
}
func TestRepositorySQLFailures(t *testing.T) {
	want := errors.New("sql failure")
	f := &fakeExecutor{rowErrors: []error{want}, execErrors: []error{nil, want}}
	if _, err := newRepository(f).LockAdministratorRole(context.Background()); !errors.Is(err, want) {
		t.Fatalf("lock error=%v", err)
	}
	if _, err := newRepository(f).CreateUser(context.Background(), "u", "e", "d", "h"); !errors.Is(err, want) {
		t.Fatalf("insert error=%v", err)
	}
}
func TestUUIDv4(t *testing.T) {
	id, err := NewUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 36 || id[14] != '4' || !strings.ContainsAny(string(id[19]), "89ab") {
		t.Fatalf("not UUIDv4: %q", id)
	}
}
