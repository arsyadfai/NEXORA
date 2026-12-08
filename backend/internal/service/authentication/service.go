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

// ValidateSession validates a bearer cookie against a locked family snapshot and
// records activity monotonically. It never returns or persists the supplied token.
func (s *Service) ValidateSession(ctx context.Context, input SessionRequest) (*SessionResult, error) {
	return s.sessionLifecycle(ctx, input, false)
}

// RefreshSession rotates a session once it is at least 15 minutes old. Callers
// must replace their cookie only after this method returns successfully.
func (s *Service) RefreshSession(ctx context.Context, input SessionRequest) (*SessionResult, error) {
	return s.sessionLifecycle(ctx, input, true)
}

func (s *Service) logout(ctx context.Context, input SessionRequest) error {
	if s == nil {
		return ErrDependencyFailure
	}
	hash, valid := sessionTokenHash(input.Token)
	if !valid {
		return ErrAuthenticationFailed
	}
	rejected := false
	err := s.transactions.WithinTransaction(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		candidate, err := s.sessions.FindByTokenHash(txCtx, tx, hash)
		if errors.Is(err, ErrSessionNotFound) {
			rejected = true
			return nil
		}
		if err != nil {
			return err
		}
		if candidate == nil || candidate.ID == 0 || candidate.FamilyID == "" {
			return errors.New("invalid session repository result")
		}
		family, err := s.sessions.LockFamily(txCtx, tx, candidate.FamilyID)
		if err != nil {
			return err
		}
		var current *Session
		for i := range family {
			if family[i].ID == candidate.ID {
				current = &family[i]
				break
			}
		}
		if current == nil {
			rejected = true
			return nil
		}
		now := s.clock.Now().UTC()
		if now.IsZero() {
			return ErrDependencyFailure
		}
		if current.ReplacedBySessionID != nil {
			if err := s.sessions.RevokeFamily(txCtx, tx, current.FamilyID, now); err != nil {
				return err
			}
			if err := s.audit.RecordSession(txCtx, tx, SessionAuditEvent{ActorUserID: uint64Pointer(current.UserID), RequestID: input.RequestID,
				SourceIP: input.SourceIP, UserAgent: input.UserAgent, Action: AuditActionSessionReuseDetected,
				TargetSessionID: current.PublicID, Outcome: AuditOutcomeSuccess, ReasonCode: AuditReasonTokenReuse}); err != nil {
				return err
			}
			rejected = true
			return nil
		}
		if current.RevokedAt != nil {
			rejected = true
			return nil
		}
		if err := s.sessions.Revoke(txCtx, tx, current.ID, now); err != nil {
			return err
		}
		return s.audit.RecordSession(txCtx, tx, SessionAuditEvent{ActorUserID: uint64Pointer(current.UserID), RequestID: input.RequestID,
			SourceIP: input.SourceIP, UserAgent: input.UserAgent, Action: AuditActionSessionRevoked, TargetSessionID: current.PublicID, Outcome: AuditOutcomeSuccess})
	})
	if err != nil {
		return ErrDependencyFailure
	}
	if rejected {
		return ErrAuthenticationFailed
	}
	return nil
}

// Logout revokes the presented session and records its audit event atomically.
func (s *Service) Logout(ctx context.Context, input SessionRequest) error {
	return s.logout(ctx, input)
}

func (s *Service) sessionLifecycle(ctx context.Context, input SessionRequest, refresh bool) (*SessionResult, error) {
	if s == nil {
		return nil, ErrDependencyFailure
	}
	hash, valid := sessionTokenHash(input.Token)
	if !valid {
		return nil, ErrAuthenticationFailed
	}
	var result *SessionResult
	var rejected bool
	err := s.transactions.WithinTransaction(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		candidate, err := s.sessions.FindByTokenHash(txCtx, tx, hash)
		if errors.Is(err, ErrSessionNotFound) {
			rejected = true
			return nil
		}
		if err != nil {
			return err
		}
		if candidate == nil || candidate.ID == 0 || candidate.FamilyID == "" {
			return errors.New("invalid session repository result")
		}
		family, err := s.sessions.LockFamily(txCtx, tx, candidate.FamilyID)
		if err != nil {
			return err
		}
		now := s.clock.Now().UTC()
		if now.IsZero() {
			return ErrDependencyFailure
		}
		var current *Session
		for i := range family {
			if family[i].ID == candidate.ID {
				current = &family[i]
				break
			}
		}
		if current == nil {
			rejected = true
			return nil
		}
		audit := func(action, outcome, reason string) error {
			return s.audit.RecordSession(txCtx, tx, SessionAuditEvent{ActorUserID: uint64Pointer(current.UserID), RequestID: input.RequestID,
				SourceIP: input.SourceIP, UserAgent: input.UserAgent, Action: action, TargetSessionID: current.PublicID, Outcome: outcome, ReasonCode: reason})
		}
		if current.ReplacedBySessionID != nil {
			if err := s.sessions.RevokeFamily(txCtx, tx, current.FamilyID, now); err != nil {
				return err
			}
			if err := audit(AuditActionSessionReuseDetected, AuditOutcomeSuccess, AuditReasonTokenReuse); err != nil {
				return err
			}
			rejected = true
			return nil
		}
		if current.RevokedAt != nil {
			rejected = true
			return nil
		}
		user, err := s.users.FindForAuthentication(txCtx, tx, current.UserID)
		if err != nil {
			return err
		}
		if user == nil || user.UserID != current.UserID || user.Status != "active" || user.Deleted {
			if err := audit(AuditActionSessionValidationFailed, AuditOutcomeFailure, ""); err != nil {
				return err
			}
			rejected = true
			return nil
		}
		lastActivity := current.CreatedAt
		if current.LastUsedAt != nil {
			lastActivity = *current.LastUsedAt
		}
		reason := ""
		if !current.ExpiresAt.After(now) {
			reason = AuditReasonAbsoluteExpired
		} else if !lastActivity.Add(IdleSessionLifetime).After(now) {
			reason = AuditReasonIdleExpired
		}
		if reason != "" {
			if err := audit(AuditActionSessionValidationFailed, AuditOutcomeFailure, reason); err != nil {
				return err
			}
			rejected = true
			return nil
		}
		if refresh && !now.Before(current.CreatedAt.Add(SessionRotationInterval)) {
			raw, tokenHash, err := s.tokens.Generate()
			if err != nil || !validGeneratedSessionToken(raw) || !validGeneratedTokenHash(raw, tokenHash) {
				return errors.New("invalid generated session token")
			}
			publicID, err := newUUIDv4()
			if err != nil {
				return err
			}
			replacement := NewSession{PublicID: publicID, UserID: current.UserID, FamilyID: current.FamilyID, TokenHash: tokenHash, ExpiresAt: current.ExpiresAt}
			if err := s.sessions.Rotate(txCtx, tx, current.ID, replacement, now); err != nil {
				return err
			}
			if err := audit(AuditActionSessionRotated, AuditOutcomeSuccess, ""); err != nil {
				return err
			}
			result = &SessionResult{UserID: current.UserID, UserPublicID: user.UserPublicID, MustChangePassword: user.MustChangePassword, SessionPublicID: publicID, SessionToken: raw, ExpiresAt: current.ExpiresAt}
			return nil
		}
		if err := s.sessions.UpdateLastUsedAt(txCtx, tx, current.ID, now); err != nil {
			return err
		}
		result = &SessionResult{UserID: current.UserID, UserPublicID: user.UserPublicID, MustChangePassword: user.MustChangePassword, SessionPublicID: current.PublicID, ExpiresAt: current.ExpiresAt}
		return nil
	})
	if err != nil {
		return nil, ErrDependencyFailure
	}
	if rejected {
		return nil, ErrAuthenticationFailed
	}
	return result, nil
}

func sessionTokenHash(raw string) (string, bool) {
	if !validGeneratedSessionToken(raw) {
		return "", false
	}
	digest := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(digest[:]), true
}

func uint64Pointer(value uint64) *uint64 { return &value }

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
