package identity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"nexora/backend/internal/identity/email"
	"nexora/backend/internal/service/authentication"
)

const administratorRoleCode = "administrator"

var ErrAdministratorRoleNotFound = errors.New("administrator role not found")
var ErrAdministratorAlreadyBootstrapped = errors.New("administrator bootstrap has already been completed")

type Executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) Scanner
}

type Scanner interface{ Scan(...any) error }

type txExecutor struct{ tx *sql.Tx }

func (e txExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return e.tx.ExecContext(ctx, query, args...)
}
func (e txExecutor) QueryRowContext(ctx context.Context, query string, args ...any) Scanner {
	return e.tx.QueryRowContext(ctx, query, args...)
}

type dbExecutor struct{ db *sql.DB }

func (e dbExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return e.db.ExecContext(ctx, query, args...)
}
func (e dbExecutor) QueryRowContext(ctx context.Context, query string, args ...any) Scanner {
	return e.db.QueryRowContext(ctx, query, args...)
}

// Repository uses the transaction executor supplied by its caller.
type Repository struct{ exec Executor }

func NewRepository(tx *sql.Tx) *Repository { return &Repository{exec: txExecutor{tx: tx}} }

// NewDBRepository creates a repository for lookups that do not need a caller-owned transaction.
func NewDBRepository(db *sql.DB) *Repository {
	if db == nil {
		return &Repository{}
	}
	return &Repository{exec: dbExecutor{db: db}}
}

func newRepository(exec Executor) *Repository { return &Repository{exec: exec} }

func (r *Repository) LockAdministratorRole(ctx context.Context) (uint64, error) {
	if r == nil || r.exec == nil {
		return 0, errors.New("identity SQL executor is required")
	}
	var roleID uint64
	err := r.exec.QueryRowContext(ctx, `SELECT id FROM roles WHERE code = ? FOR UPDATE`, administratorRoleCode).Scan(&roleID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrAdministratorRoleNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("lock administrator role: %w", err)
	}
	return roleID, nil
}

func (r *Repository) HasAdministratorAssignment(ctx context.Context, roleID uint64) (bool, error) {
	var exists int
	err := r.exec.QueryRowContext(ctx, `SELECT 1 FROM user_roles WHERE role_id = ? LIMIT 1`, roleID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check administrator assignment: %w", err)
	}
	return true, nil
}

func (r *Repository) CreateUser(ctx context.Context, publicID, email, displayName, passwordHash string) (uint64, error) {
	result, err := r.exec.ExecContext(ctx, `INSERT INTO users
		(public_id, email, display_name, password_hash, status, must_change_password, department_id)
		VALUES (?, ?, ?, ?, 'active', FALSE, NULL)`, publicID, email, displayName, passwordHash)
	if err != nil {
		return 0, fmt.Errorf("insert bootstrap user: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("get bootstrap user ID: %w", err)
	}
	if id <= 0 {
		return 0, errors.New("insert bootstrap user returned invalid ID")
	}
	return uint64(id), nil
}

func (r *Repository) CreateAdministratorAssignment(ctx context.Context, userID, roleID uint64) error {
	_, err := r.exec.ExecContext(ctx, `INSERT INTO user_roles (user_id, role_id, granted_by_user_id) VALUES (?, ?, NULL)`, userID, roleID)
	if err != nil {
		return fmt.Errorf("insert administrator assignment: %w", err)
	}
	return nil
}

// FindByEmail returns the credential fields needed by login. Email must already be canonicalized.
func (r *Repository) FindByEmail(ctx context.Context, normalizedEmail string) (*authentication.UserCredential, error) {
	canonical, err := email.Canonicalize(normalizedEmail)
	if err != nil {
		return nil, fmt.Errorf("validate authentication email: %w", err)
	}
	if r == nil {
		return nil, errors.New("identity SQL executor is required")
	}
	return findCredential(ctx, r.exec, canonical)
}

// FindForAuthentication re-reads an account through the transaction used for authentication mutations.
func (r *Repository) FindForAuthentication(ctx context.Context, tx *sql.Tx, userID uint64) (*authentication.UserCredential, error) {
	if tx == nil {
		return nil, errors.New("identity transaction is required")
	}
	if userID == 0 {
		return nil, errors.New("user ID must be positive")
	}
	return findCredential(ctx, txExecutor{tx: tx}, userID)
}

type credentialLookup interface {
	QueryRowContext(context.Context, string, ...any) Scanner
}

func findCredential(ctx context.Context, r credentialLookup, key any) (*authentication.UserCredential, error) {
	if r == nil {
		return nil, errors.New("identity SQL executor is required")
	}
	var credential authentication.UserCredential
	var deletedAt sql.NullTime
	query := `SELECT id, public_id, password_hash, status, must_change_password, deleted_at FROM users WHERE email = ?`
	if userID, ok := key.(uint64); ok {
		query = `SELECT id, public_id, password_hash, status, must_change_password, deleted_at FROM users WHERE id = ?`
		key = userID
	}
	err := r.QueryRowContext(ctx, query, key).Scan(&credential.UserID, &credential.UserPublicID,
		&credential.PasswordHash, &credential.Status, &credential.MustChangePassword, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find authentication credential: %w", err)
	}
	credential.Deleted = deletedAt.Valid
	return &credential, nil
}

func NewUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate UUID: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(b[:])
	return strings.Join([]string{encoded[:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:]}, "-"), nil
}
