package session

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nexora/backend/internal/service/authentication"
)

func TestValidation(t *testing.T) {
	good := newSession()
	if err := validateNew(good); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*authentication.NewSession){
		"public uuid":    func(s *authentication.NewSession) { s.PublicID = strings.ToUpper(s.PublicID) },
		"family uuid":    func(s *authentication.NewSession) { s.FamilyID = "bad" },
		"zero user":      func(s *authentication.NewSession) { s.UserID = 0 },
		"hash length":    func(s *authentication.NewSession) { s.TokenHash = strings.Repeat("a", 63) },
		"hash uppercase": func(s *authentication.NewSession) { s.TokenHash = strings.Repeat("A", 64) },
		"zero expiry":    func(s *authentication.NewSession) { s.ExpiresAt = time.Time{} },
	} {
		t.Run(name, func(t *testing.T) {
			s := good
			mutate(&s)
			if validateNew(s) == nil {
				t.Fatal("expected validation failure")
			}
		})
	}
}

func TestNullableUnsignedReplacementScan(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
		want  *uint64
	}{
		{"null", nil, nil}, {"ordinary", []byte("42"), ptr(uint64(42))}, {"above signed", []byte(fmt.Sprint(uint64(math.MaxInt64) + 99)), ptr(uint64(math.MaxInt64) + 99)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := sessionRow()
			row[9] = tc.value
			got, err := scanSession(valueScanner{values: row})
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == nil {
				if got.ReplacedBySessionID != nil {
					t.Fatalf("got %v", *got.ReplacedBySessionID)
				}
			} else if got.ReplacedBySessionID == nil || *got.ReplacedBySessionID != *tc.want {
				t.Fatalf("got %v want %v", got.ReplacedBySessionID, *tc.want)
			}
		})
	}
	row := sessionRow()
	row[9] = []byte("not-a-number")
	if _, err := scanSession(valueScanner{values: row}); err == nil {
		t.Fatal("invalid unsigned value accepted")
	}
}

func TestNilTransactionsAreRejected(t *testing.T) {
	r, ctx := NewRepository(), context.Background()
	s := newSession()
	now := time.Now()
	if err := r.Create(ctx, nil, s); err == nil {
		t.Fatal("Create accepted nil tx")
	}
	if _, err := r.FindByTokenHash(ctx, nil, s.TokenHash); err == nil {
		t.Fatal("Find accepted nil tx")
	}
	if _, err := r.LockFamily(ctx, nil, s.FamilyID); err == nil {
		t.Fatal("LockFamily accepted nil tx")
	}
	if err := r.UpdateLastUsedAt(ctx, nil, 1, now); err == nil {
		t.Fatal("UpdateLastUsedAt accepted nil tx")
	}
	if err := r.Rotate(ctx, nil, 1, s, now); err == nil {
		t.Fatal("Rotate accepted nil tx")
	}
	if err := r.Revoke(ctx, nil, 1, now); err == nil {
		t.Fatal("Revoke accepted nil tx")
	}
	if err := r.RevokeFamily(ctx, nil, s.FamilyID, now); err == nil {
		t.Fatal("RevokeFamily accepted nil tx")
	}
}

func TestUpdateLastUsedAtIsMonotonicAndRowsAffectedZeroIsSuccess(t *testing.T) {
	for _, tc := range []struct {
		name     string
		affected int64
	}{
		{name: "timestamp updated", affected: 1},
		{name: "same or older timestamp unchanged", affected: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := newScript(queryStep([][]driver.Value{{nil}}), execStep(result{affected: tc.affected}, nil))
			_, tx := beginScript(t, state)
			defer tx.Rollback()
			at := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.FixedZone("test", 3600))
			if err := NewRepository().UpdateLastUsedAt(context.Background(), tx, 7, at); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(state.calls[1].query, "GREATEST(COALESCE(last_used_at, ?), ?)") {
				t.Fatalf("update is not monotonic: %s", state.calls[1].query)
			}
			want := at.UTC().Truncate(time.Millisecond)
			for _, arg := range []int{0, 1} {
				bound, ok := state.calls[1].args[arg].Value.(time.Time)
				if !ok || !bound.Equal(want) || bound.Nanosecond() != 123000000 || bound.Location() != time.UTC {
					t.Fatalf("bound time[%d]=%v want %v UTC", arg, state.calls[1].args[arg].Value, want)
				}
			}
			if got := fmt.Sprint(state.calls[1].args[2].Value); got != "7" {
				t.Fatalf("session ID argument=%v, want 7", got)
			}
		})
	}
}

func TestUpdateLastUsedAtRevokedMissingAndErrors(t *testing.T) {
	t.Run("revoked", func(t *testing.T) {
		s := newScript(queryStep([][]driver.Value{{time.Now()}}))
		_, tx := beginScript(t, s)
		defer tx.Rollback()
		if err := NewRepository().UpdateLastUsedAt(context.Background(), tx, 1, time.Now()); !errors.Is(err, authentication.ErrSessionConflict) {
			t.Fatalf("error=%v", err)
		}
		if len(s.calls) != 1 {
			t.Fatalf("unexpected update: %d calls", len(s.calls))
		}
	})
	t.Run("missing", func(t *testing.T) {
		s := newScript(queryStep(nil))
		_, tx := beginScript(t, s)
		defer tx.Rollback()
		if err := NewRepository().UpdateLastUsedAt(context.Background(), tx, 1, time.Now()); !errors.Is(err, authentication.ErrSessionNotFound) {
			t.Fatalf("error=%v", err)
		}
	})
	want := errors.New("driver exec failure")
	t.Run("exec", func(t *testing.T) {
		s := newScript(queryStep([][]driver.Value{{nil}}), execStep(result{}, want))
		_, tx := beginScript(t, s)
		defer tx.Rollback()
		if err := NewRepository().UpdateLastUsedAt(context.Background(), tx, 1, time.Now()); !errors.Is(err, want) {
			t.Fatalf("error=%v", err)
		}
	})
}

func TestLockFamilyClosesRowsAndJoinsFailures(t *testing.T) {
	scanErr := errors.New("scan failed")
	closeErr := errors.New("close failed")
	t.Run("scan and close", func(t *testing.T) {
		state := newScript(queryRowsStep([][]driver.Value{{int64(1)}}, nil, closeErr))
		_, tx := beginScript(t, state)
		defer tx.Rollback()
		_, err := NewRepository().LockFamily(context.Background(), tx, newSession().FamilyID)
		if !errors.Is(err, closeErr) || err == nil || !strings.Contains(err.Error(), "scan locked session") {
			t.Fatalf("error=%v", err)
		}
	})
	iterErr := errors.New("iteration failed")
	t.Run("rows err", func(t *testing.T) {
		state := newScript(queryRowsStep(nil, iterErr, nil))
		_, tx := beginScript(t, state)
		defer tx.Rollback()
		_, err := NewRepository().LockFamily(context.Background(), tx, newSession().FamilyID)
		if !errors.Is(err, iterErr) {
			t.Fatalf("iteration error=%v", err)
		}
	})
	t.Run("close error", func(t *testing.T) {
		state := newScript(queryRowsStep(nil, nil, closeErr))
		_, tx := beginScript(t, state)
		defer tx.Rollback()
		_, err := NewRepository().LockFamily(context.Background(), tx, newSession().FamilyID)
		if !errors.Is(err, closeErr) {
			t.Fatalf("close error=%v", err)
		}
	})
	t.Run("scan cause", func(t *testing.T) {
		state := newScript(queryRowsStep([][]driver.Value{{int64(1), "bad"}}, nil, nil))
		_, tx := beginScript(t, state)
		defer tx.Rollback()
		_, err := NewRepository().LockFamily(context.Background(), tx, newSession().FamilyID)
		if err == nil || !strings.Contains(err.Error(), "scan locked session") {
			t.Fatalf("error=%v (sentinel %v)", err, scanErr)
		}
	})
}

func TestRotateStateChecksAndPostInsertFailureRollback(t *testing.T) {
	r := NewRepository()
	ctx := context.Background()
	old := sessionRow()
	replacement := newSession()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		mutate func([]driver.Value, authentication.NewSession) ([]driver.Value, authentication.NewSession)
		want   error
	}{
		{"missing", func(row []driver.Value, s authentication.NewSession) ([]driver.Value, authentication.NewSession) {
			return nil, s
		}, authentication.ErrSessionNotFound},
		{"revoked", func(row []driver.Value, s authentication.NewSession) ([]driver.Value, authentication.NewSession) {
			row[8] = now
			return row, s
		}, authentication.ErrSessionConflict},
		{"replaced", func(row []driver.Value, s authentication.NewSession) ([]driver.Value, authentication.NewSession) {
			row[9] = []byte("12")
			return row, s
		}, authentication.ErrSessionConflict},
		{"user mismatch", func(row []driver.Value, s authentication.NewSession) ([]driver.Value, authentication.NewSession) {
			s.UserID++
			return row, s
		}, authentication.ErrSessionConflict},
		{"family mismatch", func(row []driver.Value, s authentication.NewSession) ([]driver.Value, authentication.NewSession) {
			s.FamilyID = "550e8400-e29b-41d4-a716-446655440099"
			return row, s
		}, authentication.ErrSessionConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row, s := tc.mutate(append([]driver.Value(nil), old...), replacement)
			state := newScript(queryStep(rowsFrom(row)))
			_, tx := beginScript(t, state)
			defer tx.Rollback()
			err := r.Rotate(ctx, tx, 1, s, now)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error=%v want %v", err, tc.want)
			}
			if len(state.calls) != 1 {
				t.Fatalf("mutation occurred before state validation: %d calls", len(state.calls))
			}
		})
	}

	for _, tc := range []struct {
		name   string
		update execResponse
		want   error
	}{
		{"update exec", execResponse{err: errors.New("update failure")}, nil},
		{"zero rows", execResponse{result: result{affected: 0}}, authentication.ErrSessionConflict},
		{"rows affected error", execResponse{result: result{affectedErr: errors.New("affected failure")}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := newScript(queryStep(rowsFrom(old)), execStep(result{lastID: 44}, nil), execStep(tc.update.result, tc.update.err))
			_, tx := beginScript(t, state)
			err := r.Rotate(ctx, tx, 1, replacement, now)
			if err == nil {
				t.Fatal("expected failure")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error=%v want %v", err, tc.want)
			}
			if tc.update.err != nil && !errors.Is(err, tc.update.err) {
				t.Fatalf("update cause lost: %v", err)
			}
			if tc.update.result.affectedErr != nil && !errors.Is(err, tc.update.result.affectedErr) {
				t.Fatalf("RowsAffected cause lost: %v", err)
			}
			if tx != nil {
				_ = tx.Rollback()
			}
			if state.persisted {
				t.Fatal("replacement persisted after caller rollback")
			}
			if state.commits != 0 || state.rollbacks != 1 {
				t.Fatalf("commit/rollback=%d/%d", state.commits, state.rollbacks)
			}
		})
	}
}

func TestRotateEnforcesSourceAbsoluteExpiry(t *testing.T) {
	r := NewRepository()
	at := time.Date(2026, 12, 1, 0, 0, 0, 123000000, time.UTC)
	sourceExpiry := time.Date(2027, 1, 1, 0, 0, 0, 456000000, time.UTC)
	for _, tc := range []struct {
		name         string
		sourceExpiry time.Time
		replacement  time.Time
		wantConflict bool
	}{
		{name: "same absolute expiry accepted", sourceExpiry: sourceExpiry, replacement: sourceExpiry.Add(900 * time.Microsecond)},
		{name: "expiry beyond source rejected", sourceExpiry: sourceExpiry, replacement: sourceExpiry.Add(time.Millisecond), wantConflict: true},
		{name: "replacement expires at rotation rejected", sourceExpiry: sourceExpiry, replacement: at, wantConflict: true},
		{name: "replacement expired before rotation rejected", sourceExpiry: sourceExpiry, replacement: at.Add(-time.Millisecond), wantConflict: true},
		{name: "source already expired rejected", sourceExpiry: at, replacement: at, wantConflict: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := sessionRow()
			row[5] = tc.sourceExpiry
			replacement := newSession()
			replacement.ExpiresAt = tc.replacement
			state := newScript(queryStep(rowsFrom(row)))
			if !tc.wantConflict {
				state = newScript(queryStep(rowsFrom(row)), execStep(result{lastID: 44}, nil), execStep(result{affected: 1}, nil))
			}
			_, tx := beginScript(t, state)
			defer tx.Rollback()
			err := r.Rotate(context.Background(), tx, 1, replacement, at)
			if tc.wantConflict {
				if !errors.Is(err, authentication.ErrSessionConflict) {
					t.Fatalf("error=%v want %v", err, authentication.ErrSessionConflict)
				}
				if len(state.calls) != 1 {
					t.Fatalf("expiry conflict performed mutation SQL: %d calls", len(state.calls))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			bound, ok := state.calls[1].args[4].Value.(time.Time)
			want := databaseTime(tc.sourceExpiry)
			if !ok || !bound.Equal(want) || bound.Location() != time.UTC {
				t.Fatalf("replacement expiry bound=%v want %v UTC", state.calls[1].args[4].Value, want)
			}
		})
	}
}

func TestRotateInsertAndLastInsertIDErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		insert execResponse
		want   error
	}{
		{"insert error", execResponse{err: errors.New("insert failed")}, nil},
		{"last insert id error", execResponse{result: result{idErr: errors.New("last id failed")}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := newScript(queryStep(rowsFrom(sessionRow())), execStep(tc.insert.result, tc.insert.err))
			_, tx := beginScript(t, state)
			defer tx.Rollback()
			err := NewRepository().Rotate(context.Background(), tx, 1, newSession(), time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error=%v", err)
			}
			if tc.insert.err != nil && !errors.Is(err, tc.insert.err) {
				t.Fatalf("insert cause lost: %v", err)
			}
			if tc.insert.result.idErr != nil && !errors.Is(err, tc.insert.result.idErr) {
				t.Fatalf("LastInsertId cause lost: %v", err)
			}
		})
	}
}

func TestSessionMethodsWrapQueryAndExecErrors(t *testing.T) {
	want := errors.New("query failed")
	state := newScript(queryStepError(want))
	_, tx := beginScript(t, state)
	defer tx.Rollback()
	_, err := NewRepository().FindByTokenHash(context.Background(), tx, newSession().TokenHash)
	if !errors.Is(err, want) {
		t.Fatalf("query cause lost: %v", err)
	}
	want = errors.New("scan failed")
	state = newScript(queryStep(rowsFrom([]driver.Value{int64(1), "bad"})))
	_, tx = beginScript(t, state)
	defer tx.Rollback()
	_, err = NewRepository().FindByTokenHash(context.Background(), tx, newSession().TokenHash)
	if err == nil {
		t.Fatal("expected scan error")
	}
	want = errors.New("create failed")
	state = newScript(execStep(result{}, want))
	_, tx = beginScript(t, state)
	defer tx.Rollback()
	if err = NewRepository().Create(context.Background(), tx, newSession()); !errors.Is(err, want) {
		t.Fatalf("exec cause lost: %v", err)
	}
}

func TestDatabaseTimeTruncatesUTC(t *testing.T) {
	in := time.Date(2026, 2, 3, 4, 5, 6, 987654321, time.FixedZone("offset", 7*3600))
	got := databaseTime(in)
	if got.Location() != time.UTC || got.Nanosecond() != 987000000 || !got.Equal(in.UTC().Truncate(time.Millisecond)) {
		t.Fatalf("normalized time=%v", got)
	}
}

func TestEveryWriteBindsUTCMillisecondTime(t *testing.T) {
	r := NewRepository()
	ctx := context.Background()
	input := time.Date(2026, 2, 3, 4, 5, 6, 987654321, time.FixedZone("offset", 7*3600))
	want := input.UTC().Truncate(time.Millisecond)
	assertTime := func(t *testing.T, got any) {
		t.Helper()
		at, ok := got.(time.Time)
		if !ok || at.Location() != time.UTC || !at.Equal(want) || at.Nanosecond() != 987000000 {
			t.Fatalf("bound timestamp=%#v want %v UTC", got, want)
		}
	}
	t.Run("Create", func(t *testing.T) {
		state := newScript(execStep(result{}, nil))
		_, tx := beginScript(t, state)
		defer tx.Rollback()
		s := newSession()
		s.ExpiresAt = input
		if err := r.Create(ctx, tx, s); err != nil {
			t.Fatal(err)
		}
		assertTime(t, state.calls[0].args[4].Value)
	})
	t.Run("Rotate", func(t *testing.T) {
		state := newScript(queryStep(rowsFrom(sessionRow())), execStep(result{lastID: 44}, nil), execStep(result{affected: 1}, nil))
		_, tx := beginScript(t, state)
		defer tx.Rollback()
		s := newSession()
		s.ExpiresAt = input.Add(time.Hour)
		if err := r.Rotate(ctx, tx, 1, s, input); err != nil {
			t.Fatal(err)
		}
		replacementExpiry, ok := state.calls[1].args[4].Value.(time.Time)
		wantExpiry := databaseTime(input.Add(time.Hour))
		if !ok || !replacementExpiry.Equal(wantExpiry) || replacementExpiry.Location() != time.UTC || replacementExpiry.Nanosecond() != 987000000 {
			t.Fatalf("replacement expiry=%#v want %v UTC", state.calls[1].args[4].Value, wantExpiry)
		}
		assertTime(t, state.calls[2].args[0].Value)
	})
	t.Run("Revoke", func(t *testing.T) {
		state := newScript(queryStep(rowsFrom(sessionRow())), execStep(result{affected: 1}, nil))
		_, tx := beginScript(t, state)
		defer tx.Rollback()
		if err := r.Revoke(ctx, tx, 1, input); err != nil {
			t.Fatal(err)
		}
		assertTime(t, state.calls[1].args[0].Value)
	})
	t.Run("RevokeFamily", func(t *testing.T) {
		state := newScript(queryStep(nil), execStep(result{}, nil))
		_, tx := beginScript(t, state)
		defer tx.Rollback()
		if err := r.RevokeFamily(ctx, tx, newSession().FamilyID, input); err != nil {
			t.Fatal(err)
		}
		assertTime(t, state.calls[1].args[0].Value)
	})
}

func newSession() authentication.NewSession {
	return authentication.NewSession{PublicID: "550e8400-e29b-41d4-a716-446655440000", UserID: 9, FamilyID: "550e8400-e29b-41d4-a716-446655440001", TokenHash: strings.Repeat("a", 64), ExpiresAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
}
func sessionRow() []driver.Value {
	return []driver.Value{int64(1), "550e8400-e29b-41d4-a716-446655440000", []byte("9"), "550e8400-e29b-41d4-a716-446655440001", strings.Repeat("a", 64), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), nil, nil, nil}
}
func rowsFrom(row []driver.Value) [][]driver.Value {
	if row == nil {
		return nil
	}
	return [][]driver.Value{row}
}
func ptr[T any](v T) *T { return &v }

type valueScanner struct{ values []driver.Value }

func (v valueScanner) Scan(dest ...any) error {
	if len(dest) != len(v.values) {
		return fmt.Errorf("dest count %d != value count %d", len(dest), len(v.values))
	}
	for i := range dest {
		if s, ok := dest[i].(interface{ Scan(any) error }); ok {
			if err := s.Scan(v.values[i]); err != nil {
				return err
			}
			continue
		}
		switch p := dest[i].(type) {
		case *uint64:
			var n uint64
			switch x := v.values[i].(type) {
			case int64:
				n = uint64(x)
			case []byte:
				parsed, e := strconv.ParseUint(string(x), 10, 64)
				if e != nil {
					return e
				}
				n = parsed
			default:
				return fmt.Errorf("unsupported uint value %T", x)
			}
			*p = n
		case *int64:
			if x, ok := v.values[i].(int64); ok {
				*p = x
			} else {
				return fmt.Errorf("bad int64 %T", v.values[i])
			}
		case *string:
			if x, ok := v.values[i].(string); ok {
				*p = x
			} else if x, ok := v.values[i].([]byte); ok {
				*p = string(x)
			} else {
				return fmt.Errorf("bad string %T", v.values[i])
			}
		case *time.Time:
			if x, ok := v.values[i].(time.Time); ok {
				*p = x
			} else {
				return fmt.Errorf("bad time %T", v.values[i])
			}
		default:
			return fmt.Errorf("unsupported scan destination %T", dest[i])
		}
	}
	return nil
}

// Scripted driver exposes database/sql boundaries so repository errors and bound
// values can be tested without a production dependency or a real database.
const scriptedDriverName = "nexora_session_scripted"

var scriptedOnce sync.Once
var currentScript *script

type script struct {
	mu                 sync.Mutex
	steps              []step
	calls              []call
	commits, rollbacks int
	staged, persisted  bool
}
type step struct {
	queryRows                     [][]driver.Value
	queryErr, errorNext, closeErr error
	exec                          result
	execErr                       error
}
type call struct {
	query string
	args  []driver.NamedValue
}
type execResponse struct {
	result result
	err    error
}

func newScript(steps ...step) *script {
	scriptedOnce.Do(func() { sql.Register(scriptedDriverName, scriptDriver{}) })
	s := &script{steps: steps}
	currentScript = s
	return s
}
func beginScript(t *testing.T, s *script) (*sql.DB, *sql.Tx) {
	t.Helper()
	db, err := sql.Open(scriptedDriverName, "")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, tx
}
func queryStep(rows [][]driver.Value) step { return step{queryRows: rows} }
func queryStepError(err error) step        { return step{queryErr: err} }
func queryRowsStep(rows [][]driver.Value, nextErr, closeErr error) step {
	return step{queryRows: rows, errorNext: nextErr, closeErr: closeErr}
}
func execStep(res result, err error) step { return step{exec: res, execErr: err} }

type scriptDriver struct{}

func (scriptDriver) Open(string) (driver.Conn, error) { return scriptConn{}, nil }

type scriptConn struct{}

func (scriptConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("prepare unsupported") }
func (scriptConn) Close() error                        { return nil }
func (scriptConn) Begin() (driver.Tx, error)           { return scriptTx{s: currentScript}, nil }
func (scriptConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return scriptTx{s: currentScript}, nil
}
func (scriptConn) take(q string, args []driver.NamedValue) step {
	s := currentScript
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call{q, append([]driver.NamedValue(nil), args...)})
	if len(s.steps) == 0 {
		return step{queryErr: errors.New("unexpected SQL call")}
	}
	st := s.steps[0]
	s.steps = s.steps[1:]
	return st
}
func (c scriptConn) QueryContext(_ context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	st := c.take(q, args)
	if st.queryErr != nil {
		return nil, st.queryErr
	}
	cols := []string{"id", "public_id", "user_id", "family_id", "token_hash", "expires_at", "created_at", "last_used_at", "revoked_at", "replaced_by_session_id"}
	if strings.Contains(strings.ToLower(q), "select revoked_at") {
		cols = []string{"revoked_at"}
	}
	return &scriptRows{rows: st.queryRows, columns: cols, nextErr: st.errorNext, closeErr: st.closeErr}, nil
}
func (c scriptConn) ExecContext(_ context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	st := c.take(q, args)
	if st.execErr != nil {
		return nil, st.execErr
	}
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "INSERT INTO AUTH_SESSIONS") {
		currentScript.staged = true
	}
	return st.exec, nil
}

type scriptTx struct{ s *script }

func (tx scriptTx) Commit() error {
	tx.s.mu.Lock()
	defer tx.s.mu.Unlock()
	tx.s.commits++
	tx.s.persisted = tx.s.staged
	return nil
}
func (tx scriptTx) Rollback() error {
	tx.s.mu.Lock()
	defer tx.s.mu.Unlock()
	tx.s.rollbacks++
	tx.s.staged = false
	return nil
}

type result struct {
	lastID             int64
	affected           int64
	idErr, affectedErr error
}

func (r result) LastInsertId() (int64, error) { return r.lastID, r.idErr }
func (r result) RowsAffected() (int64, error) { return r.affected, r.affectedErr }

type scriptRows struct {
	rows              [][]driver.Value
	columns           []string
	index             int
	nextErr, closeErr error
	closed            bool
}

func (r *scriptRows) Columns() []string { return r.columns }
func (r *scriptRows) Close() error      { r.closed = true; return r.closeErr }
func (r *scriptRows) Next(dest []driver.Value) error {
	if r.index < len(r.rows) {
		copy(dest, r.rows[r.index])
		r.index++
		return nil
	}
	if r.nextErr != nil {
		return r.nextErr
	}
	return io.EOF
}
