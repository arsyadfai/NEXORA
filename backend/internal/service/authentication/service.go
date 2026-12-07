package authentication

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	identityemail "nexora/backend/internal/identity/email"
	"nexora/backend/internal/security/password"
	"nexora/backend/internal/security/sessiontoken"
)

const AbsoluteSessionLifetime = 12 * time.Hour

const dummyLoginPassword = "nexora-dummy-login-password"

var (
	dummyPasswordHashOnce  sync.Once
	dummyPasswordHashValue string
	dummyPasswordHashErr   error
)

type Service struct {
	users        UserLookup
	passwords    PasswordVerifier
	transactions TransactionRunner
	sessions     SessionRepository
	audit        AuditRepository
	tokens       TokenGenerator
	clock        Clock
}

type Dependencies struct {
	Users        UserLookup
	Passwords    PasswordVerifier
	Transactions TransactionRunner
	Sessions     SessionRepository
	Audit        AuditRepository
	Tokens       TokenGenerator
	Clock        Clock
}

func NewService(deps Dependencies) (*Service, error) {
	if deps.Users == nil || deps.Passwords == nil || deps.Transactions == nil || deps.Sessions == nil || deps.Audit == nil || deps.Tokens == nil || deps.Clock == nil {
		return nil, fmt.Errorf("%w: all login dependencies are required", ErrDependencyFailure)
	}
	dummyPasswordHashOnce.Do(func() {
		dummyPasswordHashValue, dummyPasswordHashErr = password.Hash(dummyLoginPassword)
	})
	if dummyPasswordHashErr != nil {
		return nil, ErrDependencyFailure
	}
	return &Service{users: deps.Users, passwords: deps.Passwords, transactions: deps.Transactions,
		sessions: deps.Sessions, audit: deps.Audit, tokens: deps.Tokens, clock: deps.Clock}, nil
}

// Login verifies credentials and atomically persists a session and success audit record.
func (s *Service) Login(ctx context.Context, input LoginInput) (*LoginResult, error) {
	if s == nil {
		return nil, ErrDependencyFailure
	}
	normalizedEmail, err := identityemail.Canonicalize(input.Email)
	if err != nil || input.Password == "" {
		return nil, ErrAuthenticationFailed
	}
	user, err := s.users.FindByEmail(ctx, normalizedEmail)
	if err != nil {
		return nil, ErrDependencyFailure
	}
	if user == nil {
		s.verifyDummyPassword(input.Password)
		return nil, ErrAuthenticationFailed
	}
	if user.Status != "active" || user.Deleted || user.UserID == 0 || user.UserPublicID == "" {
		s.verifyDummyPassword(input.Password)
		return nil, ErrAuthenticationFailed
	}
	matches, _, err := s.passwords.Verify(input.Password, user.PasswordHash)
	if err != nil {
		s.verifyDummyPassword(input.Password)
		return nil, ErrAuthenticationFailed
	}
	if !matches {
		return nil, ErrAuthenticationFailed
	}

	now := s.clock.Now().UTC()
	if now.IsZero() {
		return nil, ErrDependencyFailure
	}
	rawToken, tokenHash, err := s.tokens.Generate()
	if err != nil || !validGeneratedSessionToken(rawToken) || !validGeneratedTokenHash(rawToken, tokenHash) {
		return nil, ErrDependencyFailure
	}
	publicID, err := newUUIDv4()
	if err != nil {
		return nil, ErrDependencyFailure
	}
	familyID, err := newUUIDv4()
	if err != nil {
		return nil, ErrDependencyFailure
	}
	expiresAt := now.Add(AbsoluteSessionLifetime)
	newSession := NewSession{PublicID: publicID, UserID: user.UserID, FamilyID: familyID,
		TokenHash: tokenHash, ExpiresAt: expiresAt}
	err = s.transactions.WithinTransaction(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		if err := s.sessions.Create(txCtx, tx, newSession); err != nil {
			return err
		}
		actorID := user.UserID
		return s.audit.RecordLogin(txCtx, tx, LoginAuditEvent{ActorUserID: &actorID, Outcome: AuditOutcomeSuccess})
	})
	if err != nil {
		return nil, ErrDependencyFailure
	}
	return &LoginResult{UserPublicID: user.UserPublicID, SessionToken: rawToken,
		SessionExpiresAt: expiresAt, MustChangePassword: user.MustChangePassword}, nil
}

// verifyDummyPassword spends the same Argon2id verification work for rejected accounts.
// The one-time hash is generated with the existing baseline password policy and is never persisted.
func (s *Service) verifyDummyPassword(plainPassword string) {
	_, _, _ = s.passwords.Verify(plainPassword, dummyPasswordHashValue)
}

func validGeneratedSessionToken(token string) bool {
	if token == "" {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(decoded) != sessiontoken.TokenBytes {
		return false
	}
	return base64.RawURLEncoding.EncodeToString(decoded) == token
}

func validGeneratedTokenHash(token, tokenHash string) bool {
	if len(tokenHash) != 64 {
		return false
	}
	digest := sha256.Sum256([]byte(token))
	expected := hex.EncodeToString(digest[:])
	return subtle.ConstantTimeCompare([]byte(expected), []byte(tokenHash)) == 1
}

func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errors.New("UUID generation failed")
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(b[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:]), nil
}

type Argon2PasswordVerifier struct{}

func (Argon2PasswordVerifier) Verify(plainPassword, encodedHash string) (bool, bool, error) {
	return password.Verify(plainPassword, encodedHash)
}
