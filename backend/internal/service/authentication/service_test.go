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
func (r *testUsers) FindForAuthentication(context.Context, *sql.Tx, uint64) (*UserCredential, error) {
	if r.user == nil {
		return nil, nil
	}
	copy := *r.user
	return &copy, r.err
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
	created       NewSession
	err           error
	calls         int
	found         *Session
	family        []Session
	updated       uint64
	revoked       uint64
	revokedFamily string
	rotated       *NewSession
}

func (r *testSessions) Create(_ context.Context, _ *sql.Tx, s NewSession) error {
	r.calls++
	r.created = s
	return r.err
}
func (r *testSessions) FindByTokenHash(context.Context, *sql.Tx, string) (*Session, error) {
	if r.found != nil {
		v := *r.found
		return &v, nil
	}
	return nil, ErrSessionNotFound
}
func (r *testSessions) LockFamily(context.Context, *sql.Tx, string) ([]Session, error) {
	return r.family, nil
}
func (r *testSessions) UpdateLastUsedAt(_ context.Context, _ *sql.Tx, id uint64, _ time.Time) error {
	r.updated = id
	return r.err
}
func (r *testSessions) Rotate(_ context.Context, _ *sql.Tx, _ uint64, replacement NewSession, _ time.Time) error {
	r.rotated = &replacement
	return nil
}
func (r *testSessions) Revoke(_ context.Context, _ *sql.Tx, id uint64, _ time.Time) error {
	r.revoked = id
	return r.err
}
func (r *testSessions) RevokeFamily(_ context.Context, _ *sql.Tx, family string, _ time.Time) error {
	r.revokedFamily = family
	return r.err
}

type testAudit struct {
	event         LoginAuditEvent
	err           error
	sessionEvents []SessionAuditEvent
}

func (r *testAudit) RecordLogin(_ context.Context, _ *sql.Tx, e LoginAuditEvent) error {
	r.event = e
	return r.err
}
func (r *testAudit) RecordSession(_ context.Context, _ *sql.Tx, e SessionAuditEvent) error {
	r.sessionEvents = append(r.sessionEvents, e)
	return r.err
}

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

func TestSessionLifecycleValidationAndExpiry(t *testing.T) {
	for _, tc := range []struct {
		name       string
		mutate     func(*Session)
		wantReason string
	}{
		{name: "absolute expiry", mutate: func(s *Session) { s.ExpiresAt = time.Date(2026, 12, 6, 18, 0, 0, 0, time.UTC) }, wantReason: AuditReasonAbsoluteExpired},
		{name: "idle expiry", mutate: func(s *Session) { old := time.Date(2026, 12, 6, 17, 0, 0, 0, time.UTC); s.LastUsedAt = &old }, wantReason: AuditReasonIdleExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, _, _, tx, sessions, audit := makeService(t)
			now := service.clock.Now().UTC()
			sessions.found = &Session{ID: 4, PublicID: "session-public", UserID: 7, FamilyID: "550e8400-e29b-41d4-a716-446655440001", CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}
			tc.mutate(sessions.found)
			sessions.family = []Session{*sessions.found}
			_, err := service.ValidateSession(context.Background(), SessionRequest{Token: validTokenForTest(t)})
			if err != ErrAuthenticationFailed || !tx.committed || tx.rolledBack {
				t.Fatalf("err=%v tx=%+v", err, tx)
			}
			if len(audit.sessionEvents) != 1 || audit.sessionEvents[0].ReasonCode != tc.wantReason {
				t.Fatalf("events=%+v", audit.sessionEvents)
			}
		})
	}
}

func TestSessionLifecycleRejectsMalformedAndUnknownTokens(t *testing.T) {
	service, _, _, tx, _, _ := makeService(t)
	for _, token := range []string{"bad", ""} {
		if _, err := service.ValidateSession(context.Background(), SessionRequest{Token: token}); err != ErrAuthenticationFailed {
			t.Fatalf("token rejected with %v", err)
		}
	}
	if tx.committed {
		t.Fatal("malformed token opened transaction")
	}
	_, err := service.ValidateSession(context.Background(), SessionRequest{Token: validTokenForTest(t)})
	if err != ErrAuthenticationFailed || !tx.committed {
		t.Fatalf("unknown token err=%v", err)
	}
}

func TestValidSessionUpdatesLastUsed(t *testing.T) {
	service, _, _, _, sessions, _ := makeService(t)
	now := service.clock.Now().UTC()
	sessions.found = &Session{ID: 3, PublicID: "session-public", UserID: 7, FamilyID: "550e8400-e29b-41d4-a716-446655440001", CreatedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}
	sessions.family = []Session{*sessions.found}
	result, err := service.ValidateSession(context.Background(), SessionRequest{Token: validTokenForTest(t)})
	if err != nil || result == nil || result.UserID != 7 || sessions.updated != 3 {
		t.Fatalf("result=%+v updated=%d err=%v", result, sessions.updated, err)
	}
}

func TestSessionRotationPreservesAbsoluteExpiryAndAuditsAtomically(t *testing.T) {
	service, _, _, tx, sessions, audit := makeService(t)
	now := service.clock.Now().UTC()
	old := Session{ID: 9, PublicID: "session-old", UserID: 7, FamilyID: "550e8400-e29b-41d4-a716-446655440001", CreatedAt: now.Add(-SessionRotationInterval), ExpiresAt: now.Add(time.Hour)}
	sessions.found = &old
	sessions.family = []Session{old}
	newToken := validTokenForTest(t)
	digest := sha256.Sum256([]byte(newToken))
	service.tokens = testToken{raw: newToken, hash: hex.EncodeToString(digest[:])}
	result, err := service.RefreshSession(context.Background(), SessionRequest{Token: validTokenForTest(t)})
	if err != nil {
		t.Fatal(err)
	}
	if result.SessionToken != newToken || !result.ExpiresAt.Equal(old.ExpiresAt) || sessions.rotated == nil || !sessions.rotated.ExpiresAt.Equal(old.ExpiresAt) {
		t.Fatal("rotation did not preserve expiry or return replacement token")
	}
	if !tx.committed || len(audit.sessionEvents) != 1 || audit.sessionEvents[0].Action != AuditActionSessionRotated {
		t.Fatal("rotation and audit were not atomic")
	}
}

func TestReusedSessionRevokesFamilyAndAuditFailureRollsBack(t *testing.T) {
	service, _, _, tx, sessions, audit := makeService(t)
	now := service.clock.Now().UTC()
	replacementID := uint64(10)
	old := Session{ID: 9, PublicID: "session-old", UserID: 7, FamilyID: "550e8400-e29b-41d4-a716-446655440001", CreatedAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour), ReplacedBySessionID: &replacementID}
	sessions.found = &old
	sessions.family = []Session{old}
	_, err := service.ValidateSession(context.Background(), SessionRequest{Token: validTokenForTest(t)})
	if err != ErrAuthenticationFailed || sessions.revokedFamily != old.FamilyID || !tx.committed || len(audit.sessionEvents) != 1 || audit.sessionEvents[0].Action != AuditActionSessionReuseDetected {
		t.Fatalf("reuse handling err=%v", err)
	}
	service, _, _, tx, sessions, audit = makeService(t)
	sessions.found = &old
	sessions.family = []Session{old}
	audit.err = errors.New("audit failed")
	_, err = service.ValidateSession(context.Background(), SessionRequest{Token: validTokenForTest(t)})
	if !errors.Is(err, ErrDependencyFailure) || !tx.rolledBack || sessions.revokedFamily == "" {
		t.Fatal("audit failure did not roll back family revocation")
	}
}

func TestLogoutRevokesActiveSessionAndAudits(t *testing.T) {
	service, _, _, tx, sessions, audit := makeService(t)
	now := service.clock.Now().UTC()
	active := Session{ID: 12, PublicID: "session-active", UserID: 7, FamilyID: "family-1", CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	sessions.found, sessions.family = &active, []Session{active}
	err := service.Logout(context.Background(), SessionRequest{Token: validTokenForTest(t), RequestID: "req-1"})
	if err != nil || sessions.revoked != active.ID || !tx.committed || tx.rolledBack {
		t.Fatalf("logout err=%v revoked=%d tx=%+v", err, sessions.revoked, tx)
	}
	if len(audit.sessionEvents) != 1 || audit.sessionEvents[0].Action != AuditActionSessionRevoked || audit.sessionEvents[0].Outcome != AuditOutcomeSuccess {
		t.Fatalf("unexpected audit events: %+v", audit.sessionEvents)
	}
}

func TestLogoutReusedSessionRevokesFamilyAndAudits(t *testing.T) {
	service, _, _, tx, sessions, audit := makeService(t)
	now := service.clock.Now().UTC()
	replacementID := uint64(13)
	old := Session{ID: 12, PublicID: "session-old", UserID: 7, FamilyID: "family-1", CreatedAt: now, ExpiresAt: now.Add(time.Hour), ReplacedBySessionID: &replacementID}
	sessions.found, sessions.family = &old, []Session{old}
	err := service.Logout(context.Background(), SessionRequest{Token: validTokenForTest(t), RequestID: "req-2"})
	if err != ErrAuthenticationFailed || sessions.revokedFamily != old.FamilyID || !tx.committed || tx.rolledBack {
		t.Fatalf("logout reuse err=%v family=%q tx=%+v", err, sessions.revokedFamily, tx)
	}
	if len(audit.sessionEvents) != 1 {
		t.Fatalf("audit events=%+v", audit.sessionEvents)
	}
	event := audit.sessionEvents[0]
	if event.Action != AuditActionSessionReuseDetected || event.Outcome != AuditOutcomeSuccess || event.ReasonCode != AuditReasonTokenReuse {
		t.Fatalf("unexpected reuse audit: %+v", event)
	}
}

func TestLogoutReuseAuditFailureRollsBack(t *testing.T) {
	service, _, _, tx, sessions, audit := makeService(t)
	now := service.clock.Now().UTC()
	replacementID := uint64(13)
	old := Session{ID: 12, PublicID: "session-old", UserID: 7, FamilyID: "family-1", CreatedAt: now, ExpiresAt: now.Add(time.Hour), ReplacedBySessionID: &replacementID}
	sessions.found, sessions.family = &old, []Session{old}
	audit.err = errors.New("audit failed")
	err := service.Logout(context.Background(), SessionRequest{Token: validTokenForTest(t)})
	if !errors.Is(err, ErrDependencyFailure) || !tx.rolledBack || tx.committed || sessions.revokedFamily != old.FamilyID {
		t.Fatalf("audit failure err=%v family=%q tx=%+v", err, sessions.revokedFamily, tx)
	}
}

func TestLogoutUnknownTokenIsRejected(t *testing.T) {
	service, _, _, tx, _, _ := makeService(t)
	err := service.Logout(context.Background(), SessionRequest{Token: validTokenForTest(t)})
	if err != ErrAuthenticationFailed || !tx.committed || tx.rolledBack {
		t.Fatalf("unknown token err=%v tx=%+v", err, tx)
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
