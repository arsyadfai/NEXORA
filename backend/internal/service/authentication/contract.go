// Package authentication defines the service boundary for authentication flows.
// It intentionally contains contracts only; orchestration belongs to a later step.
// Session rotation, token reuse detection, and family revocation belong to a later
// session lifecycle step and are not supported by the interfaces in this package yet.
package authentication

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
}

type AuditRepository interface {
	RecordLogin(ctx context.Context, tx *sql.Tx, event LoginAuditEvent) error
}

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
	UserID    uint64
	TokenHash string
	ExpiresAt time.Time
}

// LoginAuditEvent contains categorical outcome data and no credentials or tokens.
// Failed login events use a separate audit transaction and never create a session.
type LoginAuditEvent struct {
	ActorUserID *uint64
	Outcome     string
	ReasonCode  string
}
