package session

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"nexora/backend/internal/database"
	"nexora/backend/internal/service/authentication"
)

func TestMariaDBSessionLifecycle(t *testing.T) {
	if os.Getenv("NEXORA_RUN_DB_INTEGRATION") != "true" {
		t.Skip("set NEXORA_RUN_DB_INTEGRATION=true with a dedicated *_test database to opt in")
	}
	get := os.Getenv
	name := get("NEXORA_TEST_DB_NAME")
	if name == "" || !strings.HasSuffix(strings.ToLower(name), "_test") {
		t.Fatal("integration database name must end in _test")
	}
	port := 3306
	if raw := get("NEXORA_TEST_DB_PORT"); raw != "" {
		if _, err := fmt.Sscanf(raw, "%d", &port); err != nil {
			t.Fatal("invalid integration database port")
		}
	}
	cfg := database.Config{Host: get("NEXORA_TEST_DB_HOST"), Port: port, User: get("NEXORA_TEST_DB_USER"), Password: get("NEXORA_TEST_DB_PASSWORD"), Name: name, MaxOpenConns: 8, MaxIdleConns: 4}
	if cfg.Host == "" || cfg.User == "" || cfg.Password == "" {
		t.Fatal("integration database configuration is incomplete")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatal("open integration database")
	}
	defer db.Close()
	if err := db.QueryRow("SELECT 1 FROM auth_sessions LIMIT 0").Err(); err != nil {
		t.Fatal("dedicated test database must have identity migration")
	}
	var randBytes [16]byte
	if _, err := rand.Read(randBytes[:]); err != nil {
		t.Fatal("generate test identifiers")
	}
	suffix := hex.EncodeToString(randBytes[:])
	userPublic := uuidFromHex(suffix)
	family := uuidFromHex(hex.EncodeToString(append([]byte{1}, randBytes[:15]...)))
	public1 := uuidFromHex(hex.EncodeToString(append([]byte{2}, randBytes[:15]...)))
	public2 := uuidFromHex(hex.EncodeToString(append([]byte{3}, randBytes[:15]...)))
	token1 := strings.Repeat("a", 62) + "01"
	if _, err := db.ExecContext(ctx, `INSERT INTO users (public_id,email,display_name,password_hash,status) VALUES (?,?,?,?,'active')`, userPublic, "session-test-"+suffix+"@example.test", "Session Integration", "test-hash"); err != nil {
		t.Fatal("create isolated integration user")
	}
	defer func() { _, _ = db.ExecContext(ctx, "DELETE FROM users WHERE public_id = ?", userPublic) }()
	defer func() { _, _ = db.ExecContext(ctx, "DELETE FROM auth_sessions WHERE family_id = ?", family) }()
	var userID uint64
	if err := db.QueryRowContext(ctx, "SELECT id FROM users WHERE public_id = ?", userPublic).Scan(&userID); err != nil {
		t.Fatal("read isolated user ID")
	}
	r := NewRepository()
	mk := func(pub, hash string) authentication.NewSession {
		return authentication.NewSession{PublicID: pub, UserID: userID, FamilyID: family, TokenHash: hash, ExpiresAt: time.Now().UTC().Add(time.Hour)}
	}
	var firstID uint64
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
		if err := r.Create(ctx, tx, mk(public1, token1)); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT id FROM auth_sessions WHERE public_id = ?", public1).Scan(&firstID)
	}); err != nil {
		t.Fatal("create session")
	}
	// Read operations still receive a caller-owned transaction, like mutations.
	readTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.FindByTokenHash(ctx, readTx, token1)
	_ = readTx.Rollback()
	if err != nil || got.ID != firstID || got.LastUsedAt != nil || got.RevokedAt != nil || got.ReplacedBySessionID != nil {
		t.Fatalf("lookup/null scan failed: %#v %v", got, err)
	}
	missingTx, _ := db.BeginTx(ctx, nil)
	_, err = r.FindByTokenHash(ctx, missingTx, strings.Repeat("f", 64))
	_ = missingTx.Rollback()
	if err != authentication.ErrSessionNotFound {
		t.Fatalf("missing lookup error = %v", err)
	}
	// Unique token/public IDs and user FK are enforced by the actual schema.
	dupTx, _ := db.BeginTx(ctx, nil)
	err = r.Create(ctx, dupTx, mk(uuidFromHex(hex.EncodeToString(append([]byte{4}, randBytes[:15]...))), token1))
	_ = dupTx.Rollback()
	if err == nil {
		t.Fatal("duplicate token hash accepted")
	}
	dupPublicTx, _ := db.BeginTx(ctx, nil)
	err = r.Create(ctx, dupPublicTx, mk(public1, strings.Repeat("9", 62)+"01"))
	_ = dupPublicTx.Rollback()
	if err == nil {
		t.Fatal("duplicate public ID accepted")
	}
	badFK := mk(uuidFromHex(hex.EncodeToString(append([]byte{6}, randBytes[:15]...))), strings.Repeat("d", 62)+"01")
	badFK.UserID = ^uint64(0)
	fkTx, _ := db.BeginTx(ctx, nil)
	err = r.Create(ctx, fkTx, badFK)
	_ = fkTx.Rollback()
	if err == nil {
		t.Fatal("invalid user foreign key accepted")
	}
	// A caller rollback after a successful rotation must undo both writes.
	rollbackOldPublic := uuidFromHex(hex.EncodeToString(append([]byte{7}, randBytes[:15]...)))
	rollbackReplacementPublic := uuidFromHex(hex.EncodeToString(append([]byte{8}, randBytes[:15]...)))
	rollbackOld := mk(rollbackOldPublic, strings.Repeat("e", 62)+"01")
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error { return r.Create(ctx, tx, rollbackOld) }); err != nil {
		t.Fatal("create rollback source", err)
	}
	var rollbackOldID uint64
	if err := db.QueryRowContext(ctx, "SELECT id FROM auth_sessions WHERE public_id = ?", rollbackOldPublic).Scan(&rollbackOldID); err != nil {
		t.Fatal("read rollback source ID")
	}
	rollbackErr := fmt.Errorf("force caller rollback")
	err = database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
		if err := r.Rotate(ctx, tx, rollbackOldID, mk(rollbackReplacementPublic, strings.Repeat("f", 62)+"01"), time.Now().UTC()); err != nil {
			return err
		}
		return rollbackErr
	})
	if err == nil {
		t.Fatal("expected caller rollback")
	}
	var replacements int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_sessions WHERE public_id = ?", rollbackReplacementPublic).Scan(&replacements); err != nil || replacements != 0 {
		t.Fatalf("replacement after rollback count=%d err=%v", replacements, err)
	}
	var rollbackOldRevoked sql.NullTime
	if err := db.QueryRowContext(ctx, "SELECT revoked_at FROM auth_sessions WHERE id = ?", rollbackOldID).Scan(&rollbackOldRevoked); err != nil || rollbackOldRevoked.Valid {
		t.Fatalf("old session state after rollback revoked=%v err=%v", rollbackOldRevoked.Valid, err)
	}
	singlePublic := uuidFromHex(hex.EncodeToString(append([]byte{9}, randBytes[:15]...)))
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
		return r.Create(ctx, tx, mk(singlePublic, strings.Repeat("8", 62)+"01"))
	}); err != nil {
		t.Fatal("create revoke target", err)
	}
	var singleID uint64
	if err := db.QueryRowContext(ctx, "SELECT id FROM auth_sessions WHERE public_id = ?", singlePublic).Scan(&singleID); err != nil {
		t.Fatal("read revoke target ID")
	}
	revokedAt := time.Now().UTC().Truncate(time.Millisecond)
	for _, at := range []time.Time{revokedAt, revokedAt.Add(time.Minute)} {
		if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error { return r.Revoke(ctx, tx, singleID, at) }); err != nil {
			t.Fatal("revoke session", err)
		}
	}
	var storedRevoke time.Time
	if err := db.QueryRowContext(ctx, "SELECT revoked_at FROM auth_sessions WHERE id = ?", singleID).Scan(&storedRevoke); err != nil || !storedRevoke.Equal(revokedAt) {
		t.Fatalf("first revoke timestamp not preserved: %v err=%v", storedRevoke, err)
	}
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error { return r.Revoke(ctx, tx, ^uint64(0), revokedAt) }); err != authentication.ErrSessionNotFound {
		t.Fatalf("missing revoke error = %v", err)
	}
	// Two concurrent rotations of one old row serialize; no more than one commits.
	var wg sync.WaitGroup
	successes := 0
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			pub := public2
			if i == 1 {
				pub = uuidFromHex(hex.EncodeToString(append([]byte{5}, randBytes[:15]...)))
			}
			hash := strings.Repeat("c", 62) + fmt.Sprintf("%02d", i)
			e := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error { return r.Rotate(ctx, tx, firstID, mk(pub, hash), time.Now().UTC()) })
			if e == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			} else if e != authentication.ErrSessionConflict {
				t.Errorf("concurrent rotate: %v", e)
			}
		}(i)
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("successful concurrent rotations = %d, want 1", successes)
	}
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error { return r.RevokeFamily(ctx, tx, family, time.Now().UTC()) }); err != nil {
		t.Fatal("revoke family", err)
	}
	rows, err := db.QueryContext(ctx, "SELECT COUNT(*), SUM(revoked_at IS NOT NULL) FROM auth_sessions WHERE family_id = ?", family)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("family count missing")
	}
	var total, revoked int
	if err := rows.Scan(&total, &revoked); err != nil {
		t.Fatal(err)
	}
	if total != 4 || revoked != 4 {
		t.Fatalf("family total/revoked = %d/%d", total, revoked)
	}
	// Repeating family revoke is idempotent and preserves the first timestamp.
	var before time.Time
	if err := db.QueryRowContext(ctx, "SELECT revoked_at FROM auth_sessions WHERE id = ?", firstID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error { return r.RevokeFamily(ctx, tx, family, time.Now().UTC().Add(time.Minute)) }); err != nil {
		t.Fatal(err)
	}
	var after time.Time
	if err := db.QueryRowContext(ctx, "SELECT revoked_at FROM auth_sessions WHERE id = ?", firstID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !before.Equal(after) {
		t.Fatal("family revoke changed first revocation time")
	}
}

func uuidFromHex(s string) string {
	return s[:8] + "-" + s[8:12] + "-4" + s[13:16] + "-8" + s[17:20] + "-" + s[20:]
}
