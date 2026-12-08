// Package session implements persistence for authentication sessions.
package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"

	"nexora/backend/internal/service/authentication"
)

var (
	uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

const sessionColumns = `id, public_id, user_id, family_id, token_hash, expires_at,
	created_at, last_used_at, revoked_at, replaced_by_session_id`

type Repository struct{}

func NewRepository() *Repository { return &Repository{} }

func validateUUID(name, value string) error {
	if !uuidPattern.MatchString(value) {
		return fmt.Errorf("%s must be a canonical lowercase UUID", name)
	}
	return nil
}

func validateNew(s authentication.NewSession) error {
	if err := validateUUID("public ID", s.PublicID); err != nil {
		return err
	}
	if s.UserID == 0 {
		return errors.New("user ID must be positive")
	}
	if err := validateUUID("family ID", s.FamilyID); err != nil {
		return err
	}
	if !hashPattern.MatchString(s.TokenHash) {
		return errors.New("token hash must be 64 lowercase hexadecimal characters")
	}
	if s.ExpiresAt.IsZero() {
		return errors.New("expiry time must not be zero")
	}
	return nil
}

func validTx(tx *sql.Tx) error {
	if tx == nil {
		return errors.New("session transaction is required")
	}
	return nil
}

func scanSession(row interface{ Scan(...any) error }) (*authentication.Session, error) {
	var s authentication.Session
	var lastUsed, revoked sql.NullTime
	var replacement sql.Null[uint64]
	if err := row.Scan(&s.ID, &s.PublicID, &s.UserID, &s.FamilyID, &s.TokenHash,
		&s.ExpiresAt, &s.CreatedAt, &lastUsed, &revoked, &replacement); err != nil {
		return nil, err
	}
	if lastUsed.Valid {
		v := lastUsed.Time
		s.LastUsedAt = &v
	}
	if revoked.Valid {
		v := revoked.Time
		s.RevokedAt = &v
	}
	if replacement.Valid {
		if replacement.V == 0 {
			return nil, errors.New("database returned invalid replacement session ID")
		}
		v := replacement.V
		s.ReplacedBySessionID = &v
	}
	return &s, nil
}

func databaseTime(at time.Time) time.Time { return at.UTC().Truncate(time.Millisecond) }

// lockSessionFamily acquires every row for the target's immutable family in the
// common ascending-ID order. Callers must use the locked snapshot to find and
// validate the target row.
func (r *Repository) lockSessionFamily(ctx context.Context, tx *sql.Tx, sessionID uint64) (string, []authentication.Session, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+sessionColumns+` FROM auth_sessions
		WHERE family_id = (SELECT family_id FROM auth_sessions WHERE id = ?)
		ORDER BY id ASC FOR UPDATE`, sessionID)
	if err != nil {
		return "", nil, fmt.Errorf("lock session family for mutation: %w", err)
	}
	family := make([]authentication.Session, 0)
	var targetFound bool
	var familyID string
	var resultErr error
	for rows.Next() {
		s, scanErr := scanSession(rows)
		if scanErr != nil {
			resultErr = fmt.Errorf("scan locked session family: %w", scanErr)
			break
		}
		if s.ID == sessionID {
			targetFound = true
			familyID = s.FamilyID
		}
		family = append(family, *s)
	}
	if resultErr == nil {
		if err := rows.Err(); err != nil {
			resultErr = fmt.Errorf("iterate locked session family: %w", err)
		}
	}
	if err := rows.Close(); err != nil {
		resultErr = errors.Join(resultErr, fmt.Errorf("close locked session family: %w", err))
	}
	if resultErr != nil {
		return "", nil, resultErr
	}
	if !targetFound {
		return "", nil, authentication.ErrSessionNotFound
	}
	return familyID, family, nil
}

func findSessionInFamily(family []authentication.Session, sessionID uint64) (*authentication.Session, bool) {
	for i := range family {
		if family[i].ID == sessionID {
			return &family[i], true
		}
	}
	return nil, false
}

func (r *Repository) Create(ctx context.Context, tx *sql.Tx, s authentication.NewSession) error {
	if err := validTx(tx); err != nil {
		return err
	}
	if err := validateNew(s); err != nil {
		return fmt.Errorf("validate new session: %w", err)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO auth_sessions
		(public_id, user_id, family_id, token_hash, expires_at) VALUES (?, ?, ?, ?, ?)`,
		s.PublicID, s.UserID, s.FamilyID, s.TokenHash, databaseTime(s.ExpiresAt))
	if err != nil {
		return fmt.Errorf("insert session: %w", err)
	}
	return nil
}

func (r *Repository) FindByTokenHash(ctx context.Context, tx *sql.Tx, tokenHash string) (*authentication.Session, error) {
	if err := validTx(tx); err != nil {
		return nil, err
	}
	if !hashPattern.MatchString(tokenHash) {
		return nil, errors.New("token hash must be 64 lowercase hexadecimal characters")
	}
	s, err := scanSession(tx.QueryRowContext(ctx, `SELECT `+sessionColumns+` FROM auth_sessions WHERE token_hash = ?`, tokenHash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, authentication.ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find session by token hash: %w", err)
	}
	return s, nil
}

// LockFamily locks existing family rows in ascending ID order. Family-wide
// mutations must call this before mutation; it does not guarantee protection
// against phantom inserts under every MariaDB isolation level.
func (r *Repository) LockFamily(ctx context.Context, tx *sql.Tx, familyID string) ([]authentication.Session, error) {
	if err := validTx(tx); err != nil {
		return nil, err
	}
	if err := validateUUID("family ID", familyID); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+sessionColumns+` FROM auth_sessions WHERE family_id = ? ORDER BY id ASC FOR UPDATE`, familyID)
	if err != nil {
		return nil, fmt.Errorf("lock session family: %w", err)
	}
	items := make([]authentication.Session, 0)
	var resultErr error
	for rows.Next() {
		s, scanErr := scanSession(rows)
		if scanErr != nil {
			resultErr = fmt.Errorf("scan locked session: %w", scanErr)
			break
		}
		items = append(items, *s)
	}
	if resultErr == nil {
		if err := rows.Err(); err != nil {
			resultErr = fmt.Errorf("iterate locked sessions: %w", err)
		}
	}
	if err := rows.Close(); err != nil {
		resultErr = errors.Join(resultErr, fmt.Errorf("close locked sessions: %w", err))
	}
	if resultErr != nil {
		return nil, resultErr
	}
	return items, nil
}

func (r *Repository) UpdateLastUsedAt(ctx context.Context, tx *sql.Tx, sessionID uint64, at time.Time) error {
	if err := validTx(tx); err != nil {
		return err
	}
	if sessionID == 0 {
		return errors.New("session ID must be positive")
	}
	if at.IsZero() {
		return errors.New("last-used time must not be zero")
	}
	var revoked sql.NullTime
	err := tx.QueryRowContext(ctx, `SELECT revoked_at FROM auth_sessions WHERE id = ? FOR UPDATE`, sessionID).Scan(&revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return authentication.ErrSessionNotFound
	}
	if err != nil {
		return fmt.Errorf("read session before last-used update: %w", err)
	}
	if revoked.Valid {
		return fmt.Errorf("update last-used time: %w", authentication.ErrSessionConflict)
	}
	lastUsedAt := databaseTime(at)
	_, err = tx.ExecContext(ctx, `UPDATE auth_sessions
		SET last_used_at = GREATEST(COALESCE(last_used_at, ?), ?)
		WHERE id = ? AND revoked_at IS NULL`, lastUsedAt, lastUsedAt, sessionID)
	if err != nil {
		return fmt.Errorf("update session last-used time: %w", err)
	}
	// The row was found and locked above, and that lock remains held through
	// this transaction. Therefore zero affected rows can mean the monotonic
	// expression left the value unchanged; it does not imply a missing or
	// revoked session. The initial locking read distinguishes those cases.
	return nil
}

func (r *Repository) Rotate(ctx context.Context, tx *sql.Tx, oldSessionID uint64, replacement authentication.NewSession, at time.Time) error {
	if err := validTx(tx); err != nil {
		return err
	}
	if oldSessionID == 0 {
		return errors.New("session ID must be positive")
	}
	if at.IsZero() {
		return errors.New("rotation time must not be zero")
	}
	if err := validateNew(replacement); err != nil {
		return fmt.Errorf("validate replacement session: %w", err)
	}
	_, family, err := r.lockSessionFamily(ctx, tx, oldSessionID)
	if err != nil {
		return err
	}
	old, ok := findSessionInFamily(family, oldSessionID)
	if !ok {
		return authentication.ErrSessionNotFound
	}
	if old.RevokedAt != nil || old.ReplacedBySessionID != nil || old.UserID != replacement.UserID || old.FamilyID != replacement.FamilyID {
		return authentication.ErrSessionConflict
	}
	// Login establishes the absolute expiry and rotation must carry that
	// boundary forward. The source row is locked above, so its persisted
	// expires_at is the authoritative bound for this family transition.
	absoluteExpiry := databaseTime(old.ExpiresAt)
	replacementExpiry := databaseTime(replacement.ExpiresAt)
	rotationTime := databaseTime(at)
	if !absoluteExpiry.After(rotationTime) || !replacementExpiry.After(rotationTime) || replacementExpiry.After(absoluteExpiry) {
		return authentication.ErrSessionConflict
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO auth_sessions
		(public_id, user_id, family_id, token_hash, expires_at) VALUES (?, ?, ?, ?, ?)`,
		replacement.PublicID, replacement.UserID, replacement.FamilyID, replacement.TokenHash, databaseTime(replacement.ExpiresAt))
	if err != nil {
		return fmt.Errorf("insert replacement session: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("get replacement session ID: %w", err)
	}
	if id <= 0 {
		return fmt.Errorf("invalid replacement session ID %d: %w", id, authentication.ErrSessionConflict)
	}
	updated, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET revoked_at = ?, replaced_by_session_id = ?
		WHERE id = ? AND revoked_at IS NULL AND replaced_by_session_id IS NULL`, databaseTime(at), uint64(id), oldSessionID)
	if err != nil {
		return fmt.Errorf("mark old session rotated: %w", err)
	}
	n, err := updated.RowsAffected()
	if err != nil {
		return fmt.Errorf("read rotation update row count: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("rotation update affected %d rows: %w", n, authentication.ErrSessionConflict)
	}
	return nil
}

func (r *Repository) Revoke(ctx context.Context, tx *sql.Tx, sessionID uint64, at time.Time) error {
	if err := validTx(tx); err != nil {
		return err
	}
	if sessionID == 0 {
		return errors.New("session ID must be positive")
	}
	if at.IsZero() {
		return errors.New("revocation time must not be zero")
	}
	_, family, err := r.lockSessionFamily(ctx, tx, sessionID)
	if err != nil {
		return err
	}
	s, ok := findSessionInFamily(family, sessionID)
	if !ok {
		return authentication.ErrSessionNotFound
	}
	if s.RevokedAt != nil {
		return nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?`, databaseTime(at), sessionID)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read revoke row count: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("revoke affected %d rows: %w", n, authentication.ErrSessionNotFound)
	}
	return nil
}

func (r *Repository) RevokeFamily(ctx context.Context, tx *sql.Tx, familyID string, at time.Time) error {
	if err := validTx(tx); err != nil {
		return err
	}
	if err := validateUUID("family ID", familyID); err != nil {
		return err
	}
	if at.IsZero() {
		return errors.New("revocation time must not be zero")
	}
	if _, err := r.LockFamily(ctx, tx, familyID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE auth_sessions SET revoked_at = COALESCE(revoked_at, ?) WHERE family_id = ?`, databaseTime(at), familyID)
	if err != nil {
		return fmt.Errorf("revoke session family: %w", err)
	}
	return nil
}
