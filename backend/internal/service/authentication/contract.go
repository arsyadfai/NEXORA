// Package authentication defines the service boundary for authentication flows.
// It intentionally contains contracts only; orchestration belongs to a later step.
package authentication

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"time"

	"nexora/backend/internal/database"
)

var (
	// ErrAuthenticationFailed is the single public-safe result for rejected credentials
	// or an account that cannot authenticate. Callers must not distinguish the cause.
	ErrAuthenticationFailed = errors.New("authentication failed")
	// ErrInvalidInput is safe to map to a client validation response.
	ErrInvalidInput = errors.New("invalid authentication input")
	// ErrDependencyFailure is an internal category. Preserve its cause for protected
	// diagnostics; transport code must not return it or its cause to the caller.
	ErrDependencyFailure = errors.New("authentication dependency failed")
	ErrSessionNotFound   = errors.New("session not found")
	ErrSessionConflict   = errors.New("session state conflict")
)

const (
	IdleSessionLifetime     = 30 * time.Minute
	SessionRotationInterval = 15 * time.Minute
)

// LoginInput is supplied by the transport layer. Password must never be logged or
// included in an error or result.
type LoginInput struct {
	Email    string
	Password string
}

// LoginResult contains only values needed by the caller to establish the browser
// session. SessionToken exists only for the transport to set the configured secure,
// HttpOnly cookie after successful service completion. It must not be logged,
// persisted, included in errors, or sent in a response body. The transport must
// discard it after setting the cookie.
type LoginResult struct {
	UserPublicID       string
	SessionToken       string
	SessionExpiresAt   time.Time
	MustChangePassword bool
}

// SessionRequest carries the opaque cookie and sanitized request audit context.
type SessionRequest struct {
	Token     string
	RequestID string
	SourceIP  net.IP
	UserAgent string
}

// SessionResult contains a replacement token only when rotation occurred.
type SessionResult struct {
	UserID             uint64
	UserPublicID       string
	MustChangePassword bool
	SessionPublicID    string
	SessionToken       string
	ExpiresAt          time.Time
}

// UserCredential is an internal lookup result. PasswordHash is required for password
// verification and must not be copied to LoginResult, logged, or included in errors.
type UserCredential struct {
	UserID             uint64
	UserPublicID       string
	PasswordHash       string
	Status             string
	Deleted            bool
	MustChangePassword bool
}

type UserLookup interface {
	FindByEmail(ctx context.Context, normalizedEmail string) (*UserCredential, error)
	FindForAuthentication(ctx context.Context, tx *sql.Tx, userID uint64) (*UserCredential, error)
}

type PasswordVerifier interface {
	Verify(plainPassword, encodedHash string) (matches bool, needsRehash bool, err error)
}

type TransactionRunner interface {
	WithinTransaction(ctx context.Context, fn func(context.Context, *sql.Tx) error) error
}

type SessionRepository interface {
	Create(ctx context.Context, tx *sql.Tx, session NewSession) error
	FindByTokenHash(ctx context.Context, tx *sql.Tx, tokenHash string) (*Session, error)
	LockFamily(ctx context.Context, tx *sql.Tx, familyID string) ([]Session, error)
	UpdateLastUsedAt(ctx context.Context, tx *sql.Tx, sessionID uint64, at time.Time) error
	Rotate(ctx context.Context, tx *sql.Tx, oldSessionID uint64, replacement NewSession, at time.Time) error
	Revoke(ctx context.Context, tx *sql.Tx, sessionID uint64, at time.Time) error
	RevokeFamily(ctx context.Context, tx *sql.Tx, familyID string, at time.Time) error
}

type AuditRepository interface {
	RecordLogin(ctx context.Context, tx *sql.Tx, event LoginAuditEvent) error
	RecordSession(ctx context.Context, tx *sql.Tx, event SessionAuditEvent) error
}

const (
	AuditOutcomeSuccess = "success"
	AuditOutcomeFailure = "failure"

	AuditActionSessionCreated          = "auth.session.created"
	AuditActionSessionRotated          = "auth.session.rotated"
	AuditActionSessionRevoked          = "auth.session.revoked"
	AuditActionSessionFamilyRevoked    = "auth.session.family_revoked"
	AuditActionSessionReuseDetected    = "auth.session.reuse_detected"
	AuditActionSessionValidationFailed = "auth.session.validation_failed"

	// Session lifecycle reason codes describe why validation failed or a
	// session family was revoked. Rotation is represented by its own action.
	AuditReasonTokenReuse      = "token_reuse"
	AuditReasonIdleExpired     = "idle_expired"
	AuditReasonAbsoluteExpired = "absolute_expired"
)

// SessionAuditEvent contains only categorical data and an optional public session
// identifier (the session's public ID, never its internal database ID). Its type deliberately has no field for
// a raw token or token hash. Action must be one of the AuditActionSession* values.
type SessionAuditEvent struct {
	ActorUserID     *uint64
	RequestID       string
	SourceIP        net.IP
	UserAgent       string
	Action          string
	TargetSessionID string
	Outcome         string
	ReasonCode      string
}

// Session lifecycle audit outcomes are "success" or "failure". A detected
// reuse is a successful security mutation even though the request is rejected
// after its transaction commits.

// SQLTransactionRunner adapts the shared database transaction helper to the
// authentication contract. The callback receives the exact *sql.Tx opened by the
// helper; callers must pass that handle to every repository and must not begin a
// nested transaction inside the callback.
type SQLTransactionRunner struct {
	DB *sql.DB
}

func (r SQLTransactionRunner) WithinTransaction(ctx context.Context, fn func(context.Context, *sql.Tx) error) error {
	if r.DB == nil {
		return fmt.Errorf("%w: transaction database is required", ErrDependencyFailure)
	}
	if fn == nil {
		return fmt.Errorf("%w: transaction callback is required", ErrDependencyFailure)
	}
	return database.WithinTransaction(ctx, r.DB, func(tx *sql.Tx) error {
		return fn(ctx, tx)
	})
}

type Clock interface {
	Now() time.Time
}

type TokenGenerator interface {
	Generate() (rawToken string, tokenHash string, err error)
}

// NewSession deliberately accepts only a token hash, never the raw browser token.
type NewSession struct {
	PublicID  string
	UserID    uint64
	FamilyID  string
	TokenHash string
	ExpiresAt time.Time
}

// Session is the persisted state needed by authentication policy. Raw bearer
// tokens are never returned by the repository.
type Session struct {
	ID                  uint64
	PublicID            string
	UserID              uint64
	FamilyID            string
	TokenHash           string
	ExpiresAt           time.Time
	CreatedAt           time.Time
	LastUsedAt          *time.Time
	RevokedAt           *time.Time
	ReplacedBySessionID *uint64
}

// LoginAuditEvent contains categorical outcome data and no credentials or tokens.
// Failed login events use a separate audit transaction and never create a session.
type LoginAuditEvent struct {
	ActorUserID *uint64
	Outcome     string
	ReasonCode  string
}
