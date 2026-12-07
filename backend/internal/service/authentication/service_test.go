package authentication

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"
)

type testUsers struct {
	user *UserCredential
	err  error
	got  string
}

func (r *testUsers) FindByEmail(_ context.Context, email string) (*UserCredential, error) {
	r.got = email
	return r.user, r.err
}
func (*testUsers) FindForAuthentication(context.Context, *sql.Tx, uint64) (*UserCredential, error) {
	return nil, errors.New("unexpected lookup")
}

type testVerifier struct {
	match  bool
	err    error
	plain  string
	hash   string
	calls  int
	hashes []string
}

func (v *testVerifier) Verify(plain, hash string) (bool, bool, error) {
	v.plain, v.hash = plain, hash
	v.calls++
	v.hashes = append(v.hashes, hash)
	return v.match, true, v.err
}

type testTransaction struct {
	committed  bool
	rolledBack bool
	err        error
}

func (t *testTransaction) WithinTransaction(ctx context.Context, fn func(context.Context, *sql.Tx) error) error {
	if t.err != nil {
		return t.err
	}
	err := fn(ctx, nil)
	if err != nil {
		t.rolledBack = true
		return err
	}
	t.committed = true
	return nil
}

type testSessions struct {
	created NewSession
	err     error
	calls   int
}

func (r *testSessions) Create(_ context.Context, _ *sql.Tx, s NewSession) error {
	r.calls++
	r.created = s
	return r.err
}
func (*testSessions) FindByTokenHash(context.Context, *sql.Tx, string) (*Session, error) {
	return nil, nil
}
func (*testSessions) LockFamily(context.Context, *sql.Tx, string) ([]Session, error)     { return nil, nil }
func (*testSessions) UpdateLastUsedAt(context.Context, *sql.Tx, uint64, time.Time) error { return nil }
func (*testSessions) Rotate(context.Context, *sql.Tx, uint64, NewSession, time.Time) error {
	return nil
}
func (*testSessions) Revoke(context.Context, *sql.Tx, uint64, time.Time) error       { return nil }
func (*testSessions) RevokeFamily(context.Context, *sql.Tx, string, time.Time) error { return nil }

type testAudit struct {
	event LoginAuditEvent
	err   error
}

func (r *testAudit) RecordLogin(_ context.Context, _ *sql.Tx, e LoginAuditEvent) error {
	r.event = e
	return r.err
}
func (*testAudit) RecordSession(context.Context, *sql.Tx, SessionAuditEvent) error { return nil }

type testToken struct {
	raw, hash string
	err       error
}

func (g testToken) Generate() (string, string, error) { return g.raw, g.hash, g.err }

type testClock struct{ now time.Time }

func (c testClock) Now() time.Time { return c.now }

func makeService(t *testing.T) (*Service, *testUsers, *testVerifier, *testTransaction, *testSessions, *testAudit) {
	t.Helper()
	users := &testUsers{user: &UserCredential{UserID: 7, UserPublicID: "user-public", PasswordHash: "stored-hash", Status: "active", MustChangePassword: true}}
	verifier := &testVerifier{match: true}
	transaction := &testTransaction{}
	sessions := &testSessions{}
	audit := &testAudit{}
	rawToken := validTokenForTest(t)
	digest := sha256.Sum256([]byte(rawToken))
	service, err := NewService(Dependencies{Users: users, Passwords: verifier, Transactions: transaction,
		Sessions: sessions, Audit: audit, Tokens: testToken{raw: rawToken, hash: hex.EncodeToString(digest[:])},
		Clock: testClock{now: time.Date(2026, 12, 7, 1, 2, 3, 0, time.FixedZone("test", 7*60*60))}})
	if err != nil {
		t.Fatal(err)
	}
	return service, users, verifier, transaction, sessions, audit
}

func validTokenForTest(t *testing.T) string {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func TestLoginSuccessPersistsOnlyTokenHashAndAuditsAtomically(t *testing.T) {
	service, users, verifier, transaction, sessions, audit := makeService(t)
	result, err := service.Login(context.Background(), LoginInput{Email: " Admin@EXAMPLE.test ", Password: "secret password"})
	if err != nil {
		t.Fatal(err)
	}
	if users.got != "admin@example.test" {
		t.Fatalf("lookup email = %q", users.got)
	}
	if verifier.plain != "secret password" || verifier.hash != "stored-hash" {
		t.Fatal("password verifier received unexpected credentials")
	}
	if result.SessionToken == "" || result.UserPublicID != "user-public" || !result.MustChangePassword {
		t.Fatalf("unexpected login result: %+v", result)
	}
	wantExpiry := time.Date(2026, 12, 7, 1, 2, 3, 0, time.FixedZone("test", 7*60*60)).UTC().Add(AbsoluteSessionLifetime)
	if !result.SessionExpiresAt.Equal(wantExpiry) || !sessions.created.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("expiry = %v, want %v", result.SessionExpiresAt, wantExpiry)
	}
	digest := sha256.Sum256([]byte(result.SessionToken))
	if sessions.created.TokenHash != hex.EncodeToString(digest[:]) || strings.Contains(sessions.created.TokenHash, result.SessionToken) {
		t.Fatal("raw token was persisted or hash was unexpected")
	}
	if !transaction.committed || transaction.rolledBack || audit.event.Outcome != AuditOutcomeSuccess || audit.event.ActorUserID == nil || *audit.event.ActorUserID != 7 {
		t.Fatal("session and audit did not complete in one transaction")
	}
}

func TestLoginRejectedCredentialsAreGeneric(t *testing.T) {
	for name, setup := range map[string]func(*testUsers, *testVerifier){
		"email missing":    func(u *testUsers, _ *testVerifier) { u.user = nil },
		"wrong password":   func(_ *testUsers, v *testVerifier) { v.match = false },
		"inactive account": func(u *testUsers, _ *testVerifier) { u.user.Status = "disabled" },
		"deleted account":  func(u *testUsers, _ *testVerifier) { u.user.Deleted = true },
	} {
		t.Run(name, func(t *testing.T) {
			service, users, verifier, transaction, _, _ := makeService(t)
			setup(users, verifier)
			_, err := service.Login(context.Background(), LoginInput{Email: "admin@example.test", Password: "secret password"})
			if err != ErrAuthenticationFailed {
				t.Fatalf("error = %v", err)
			}
			if verifier.calls != 1 {
				t.Fatalf("password verifier calls = %d, want one", verifier.calls)
			}
			if name != "wrong password" && verifier.hashes[0] != dummyPasswordHashValue {
				t.Fatal("rejected account was not checked against the dummy hash")
			}
			if transaction.committed || transaction.rolledBack {
				t.Fatal("rejected login opened a transaction")
			}
		})
	}
}

func TestLoginIdentityAndSessionFailuresAreSafe(t *testing.T) {
	t.Run("identity repository", func(t *testing.T) {
		service, users, _, _, _, _ := makeService(t)
		users.err = errors.New("query error containing secret password and stored hash")
		_, err := service.Login(context.Background(), LoginInput{Email: "admin@example.test", Password: "never-return-this"})
		assertSafeDependencyError(t, err, "never-return-this", "stored hash")
	})
	t.Run("session repository", func(t *testing.T) {
		service, _, _, transaction, sessions, _ := makeService(t)
		sessions.err = errors.New("session insert failed")
		_, err := service.Login(context.Background(), LoginInput{Email: "admin@example.test", Password: "never-return-this"})
		assertSafeDependencyError(t, err, "never-return-this")
		if !transaction.rolledBack || transaction.committed {
			t.Fatal("session failure did not roll back transaction")
		}
	})
}

func TestLoginAuditFailureRollsBackSession(t *testing.T) {
	service, _, _, transaction, sessions, audit := makeService(t)
	audit.err = errors.New("audit insert failed")
	_, err := service.Login(context.Background(), LoginInput{Email: "admin@example.test", Password: "secret password"})
	assertSafeDependencyError(t, err, "secret password")
	if sessions.created.TokenHash == "" || !transaction.rolledBack || transaction.committed {
		t.Fatal("audit failure did not roll back session transaction")
	}
}

func TestLoginDoesNotExposeVerifierErrorsOrRehashResult(t *testing.T) {
	service, _, verifier, _, _, _ := makeService(t)
	verifier.err = errors.New("stored hash failed verification")
	_, err := service.Login(context.Background(), LoginInput{Email: "admin@example.test", Password: "secret password"})
	if err != ErrAuthenticationFailed {
		t.Fatalf("error = %v", err)
	}
}

func TestDummyVerificationNeverAuthenticates(t *testing.T) {
	service, users, verifier, transaction, sessions, _ := makeService(t)
	users.user = nil
	verifier.match = true
	result, err := service.Login(context.Background(), LoginInput{Email: "missing@example.test", Password: "any password"})
	if result != nil || err != ErrAuthenticationFailed {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if verifier.calls != 1 || transaction.committed || sessions.calls != 0 {
		t.Fatal("dummy verification created an authenticated session")
	}
}

func TestMalformedGeneratedTokensAreRejectedBeforeSessionInsert(t *testing.T) {
	valid := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	shortBytes := base64.RawURLEncoding.EncodeToString(make([]byte, 31))
	for name, token := range map[string]string{
		"empty":                       "",
		"malformed":                   "%%%",
		"padding":                     valid + "=",
		"decoded length":              shortBytes,
		"non canonical trailing bits": valid[:len(valid)-1] + "B",
	} {
		t.Run(name, func(t *testing.T) {
			service, _, _, transaction, sessions, _ := makeService(t)
			digest := sha256.Sum256([]byte(token))
			service.tokens = testToken{raw: token, hash: hex.EncodeToString(digest[:])}
			result, err := service.Login(context.Background(), LoginInput{Email: "admin@example.test", Password: "secret password"})
			if result != nil || err != ErrDependencyFailure {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if sessions.calls != 0 || transaction.committed || transaction.rolledBack {
				t.Fatal("malformed token reached session transaction")
			}
		})
	}
}

func TestTokenHashMismatchIsRejectedBeforeSessionInsert(t *testing.T) {
	service, _, _, transaction, sessions, _ := makeService(t)
	service.tokens = testToken{raw: validTokenForTest(t), hash: strings.Repeat("0", 64)}
	result, err := service.Login(context.Background(), LoginInput{Email: "admin@example.test", Password: "secret password"})
	if result != nil || err != ErrDependencyFailure {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if sessions.calls != 0 || transaction.committed || transaction.rolledBack {
		t.Fatal("mismatched token hash reached session transaction")
	}
}

func assertSafeDependencyError(t *testing.T, err error, forbidden ...string) {
	t.Helper()
	if !errors.Is(err, ErrDependencyFailure) {
		t.Fatalf("error = %v, want dependency failure", err)
	}
	for _, text := range forbidden {
		if text != "" && strings.Contains(err.Error(), text) {
			t.Fatalf("error leaked sensitive value %q: %v", text, err)
		}
	}
}
