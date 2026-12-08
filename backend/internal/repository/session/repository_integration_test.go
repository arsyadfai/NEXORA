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
	"nexora/backend/internal/testutil"
)

func TestMariaDBSessionLifecycle(t *testing.T) {
	if os.Getenv("NEXORA_RUN_DB_INTEGRATION") != "true" {
		t.Skip("set NEXORA_RUN_DB_INTEGRATION=true with a dedicated *_test database to opt in")
	}
	cfg, err := testutil.LoadIntegrationDatabaseConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "127.0.0.1" {
		t.Fatal("integration database host must be the approved local host")
	}
	if cfg.Port != 3307 {
		t.Fatal("integration database port must be the approved local port")
	}
	if !strings.EqualFold(cfg.Name, "nexora_test") {
		t.Fatal("integration database name must be the approved test database")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open integration database: %v", err)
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
	tokenHash := func(prefix byte) string { return strings.Repeat(hex.EncodeToString([]byte{prefix}), 16) + suffix }
	randomUUID := func() (string, error) {
		var raw [16]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return "", err
		}
		return uuidFromHex(hex.EncodeToString(raw[:])), nil
	}
	userPublic := uuidFromHex(suffix)
	family := uuidFromHex(hex.EncodeToString(append([]byte{1}, randBytes[:15]...)))
	public1 := uuidFromHex(hex.EncodeToString(append([]byte{2}, randBytes[:15]...)))
	public2 := uuidFromHex(hex.EncodeToString(append([]byte{3}, randBytes[:15]...)))
	token1 := tokenHash('a')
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
		return authentication.NewSession{PublicID: pub, UserID: userID, FamilyID: family, TokenHash: hash, ExpiresAt: time.Now().UTC().Add(12 * time.Hour)}
	}
	firstSession := mk(public1, token1)
	var firstID uint64
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
		if err := r.Create(ctx, tx, firstSession); err != nil {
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
	// Hold transaction A's newer write open while independent transaction B
	// attempts an older write to the same row.
	base := time.Now().UTC().Add(time.Minute).Truncate(time.Millisecond)
	older, newer := base, base.Add(time.Second)
	txA, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal("begin transaction A", err)
	}
	defer txA.Rollback()
	if err := r.UpdateLastUsedAt(ctx, txA, firstID, newer); err != nil {
		t.Fatal("transaction A update", err)
	}
	bCtx, cancelB := context.WithTimeout(ctx, 10*time.Second)
	defer cancelB()
	txB, err := db.BeginTx(bCtx, nil)
	if err != nil {
		t.Fatal("begin independent transaction B", err)
	}
	defer txB.Rollback()
	bStarted := make(chan struct{})
	bDone := make(chan error, 1)
	go func() {
		close(bStarted)
		if err := r.UpdateLastUsedAt(bCtx, txB, firstID, older); err != nil {
			_ = txB.Rollback()
			bDone <- err
			return
		}
		bDone <- txB.Commit()
	}()
	<-bStarted
	var bErr error
	bFinishedEarly := false
	select {
	case bErr = <-bDone:
		bFinishedEarly = true
		// B completed before A released its lock, which violates the intended
		// lock contention for this scenario.
	case <-time.After(100 * time.Millisecond):
		// B remains unfinished while A holds the row lock. This is an indirect
		// check: database/sql exposes no portable signal for a MariaDB lock wait.
	}
	commitAErr := txA.Commit()
	if !bFinishedEarly {
		select {
		case bErr = <-bDone:
		case <-bCtx.Done():
			bErr = bCtx.Err()
			_ = txB.Rollback()
			select {
			case <-bDone:
			case <-time.After(2 * time.Second):
				t.Errorf("transaction B did not finish after cancellation and rollback")
			}
		}
	}
	if bFinishedEarly {
		t.Errorf("transaction B completed while transaction A still held the row lock")
	}
	if commitAErr != nil {
		t.Errorf("commit transaction A: %v", commitAErr)
	}
	if bErr != nil {
		t.Errorf("transaction B older update/commit: %v", bErr)
	}
	var storedLastUsed time.Time
	if err := db.QueryRowContext(ctx, "SELECT last_used_at FROM auth_sessions WHERE id = ?", firstID).Scan(&storedLastUsed); err != nil {
		t.Fatal("read concurrent last-used result", err)
	}
	if !storedLastUsed.Equal(newer) {
		t.Fatalf("concurrent last-used result=%v, want maximum %v", storedLastUsed, newer)
	}
	for _, at := range []time.Time{newer, older} {
		if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
			return r.UpdateLastUsedAt(ctx, tx, firstID, at)
		}); err != nil {
			t.Fatalf("same/older last-used update (%v): %v", at, err)
		}
	}
	if err := db.QueryRowContext(ctx, "SELECT last_used_at FROM auth_sessions WHERE id = ?", firstID).Scan(&storedLastUsed); err != nil {
		t.Fatal("read last-used after same/older updates", err)
	}
	if !storedLastUsed.Equal(newer) {
		t.Fatalf("same/older update lowered last-used to %v, want %v", storedLastUsed, newer)
	}
	// Absolute expiry belongs to the family. Rotations may retain that value,
	// but may not extend it or produce an already-expired replacement.
	expiryFamily, err := randomUUID()
	if err != nil {
		t.Fatal("generate expiry family ID", err)
	}
	defer func() { _, _ = db.ExecContext(ctx, "DELETE FROM auth_sessions WHERE family_id = ?", expiryFamily) }()
	expiryAt := time.Now().UTC().Truncate(time.Millisecond)
	absoluteExpiry := expiryAt.Add(12 * time.Hour)
	makeExpirySession := func(pub, hash string, expires time.Time) authentication.NewSession {
		return authentication.NewSession{PublicID: pub, UserID: userID, FamilyID: expiryFamily, TokenHash: hash, ExpiresAt: expires}
	}
	createExpirySession := func(s authentication.NewSession) (uint64, error) {
		var id uint64
		err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
			if err := r.Create(ctx, tx, s); err != nil {
				return err
			}
			return tx.QueryRowContext(ctx, "SELECT id FROM auth_sessions WHERE public_id = ?", s.PublicID).Scan(&id)
		})
		return id, err
	}
	equalSourcePublic, err := randomUUID()
	if err != nil {
		t.Fatal("generate equal-expiry source ID", err)
	}
	equalSource := makeExpirySession(equalSourcePublic, tokenHash('j'), absoluteExpiry)
	equalSourceID, err := createExpirySession(equalSource)
	if err != nil {
		t.Fatal("create equal-expiry source", err)
	}
	equalReplacementPublic, err := randomUUID()
	if err != nil {
		t.Fatal("generate equal-expiry replacement ID", err)
	}
	equalReplacement := makeExpirySession(equalReplacementPublic, tokenHash('k'), absoluteExpiry)
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
		return r.Rotate(ctx, tx, equalSourceID, equalReplacement, expiryAt)
	}); err != nil {
		t.Fatal("rotation at source absolute expiry should succeed", err)
	}
	var storedReplacementExpiry time.Time
	if err := db.QueryRowContext(ctx, "SELECT expires_at FROM auth_sessions WHERE public_id = ?", equalReplacement.PublicID).Scan(&storedReplacementExpiry); err != nil || !storedReplacementExpiry.Equal(absoluteExpiry) {
		t.Fatalf("equal replacement expiry=%v want %v err=%v", storedReplacementExpiry, absoluteExpiry, err)
	}

	for _, tc := range []struct {
		name              string
		sourceExpiry      time.Time
		replacementExpiry time.Time
		hash              byte
	}{
		{name: "expiry extension", sourceExpiry: absoluteExpiry, replacementExpiry: absoluteExpiry.Add(time.Millisecond), hash: 'l'},
		{name: "expired replacement", sourceExpiry: absoluteExpiry, replacementExpiry: expiryAt, hash: 'm'},
		{name: "expired source", sourceExpiry: expiryAt.Add(-time.Millisecond), replacementExpiry: expiryAt.Add(-time.Millisecond), hash: 'n'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sourcePublic, err := randomUUID()
			if err != nil {
				t.Fatal("generate expiry test source ID", err)
			}
			source := makeExpirySession(sourcePublic, tokenHash(tc.hash), tc.sourceExpiry)
			sourceID, err := createExpirySession(source)
			if err != nil {
				t.Fatal("create expiry test source", err)
			}
			replacementPublic, err := randomUUID()
			if err != nil {
				t.Fatal("generate expiry test replacement ID", err)
			}
			replacement := makeExpirySession(replacementPublic, tokenHash(tc.hash+1), tc.replacementExpiry)
			err = database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
				return r.Rotate(ctx, tx, sourceID, replacement, expiryAt)
			})
			if err != authentication.ErrSessionConflict {
				t.Fatalf("rotation error=%v want %v", err, authentication.ErrSessionConflict)
			}
			var replacements int
			if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM auth_sessions WHERE public_id = ?", replacement.PublicID).Scan(&replacements); err != nil || replacements != 0 {
				t.Fatalf("invalid replacement count=%d err=%v", replacements, err)
			}
		})
	}
	missingTx, _ := db.BeginTx(ctx, nil)
	_, err = r.FindByTokenHash(ctx, missingTx, tokenHash('b'))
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
	err = r.Create(ctx, dupPublicTx, mk(public1, tokenHash('c')))
	_ = dupPublicTx.Rollback()
	if err == nil {
		t.Fatal("duplicate public ID accepted")
	}
	badFK := mk(uuidFromHex(hex.EncodeToString(append([]byte{6}, randBytes[:15]...))), tokenHash('d'))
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
	rollbackOld := mk(rollbackOldPublic, tokenHash('e'))
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error { return r.Create(ctx, tx, rollbackOld) }); err != nil {
		t.Fatal("create rollback source", err)
	}
	var rollbackOldID uint64
	if err := db.QueryRowContext(ctx, "SELECT id FROM auth_sessions WHERE public_id = ?", rollbackOldPublic).Scan(&rollbackOldID); err != nil {
		t.Fatal("read rollback source ID")
	}
	rollbackErr := fmt.Errorf("force caller rollback")
	err = database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
		replacement := mk(rollbackReplacementPublic, tokenHash('f'))
		replacement.ExpiresAt = rollbackOld.ExpiresAt
		if err := r.Rotate(ctx, tx, rollbackOldID, replacement, time.Now().UTC()); err != nil {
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
		return r.Create(ctx, tx, mk(singlePublic, tokenHash('g')))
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
			hash := tokenHash(byte('h' + i))
			replacement := mk(pub, hash)
			replacement.ExpiresAt = firstSession.ExpiresAt
			e := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error { return r.Rotate(ctx, tx, firstID, replacement, time.Now().UTC()) })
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
	// Race rotation against family revocation. The family lock protocol must
	// ensure that either rotation loses to the revocation, or its replacement
	// is included in the committed family revocation.
	raceFamily, err := randomUUID()
	if err != nil {
		t.Fatal("generate race family ID", err)
	}
	defer func() { _, _ = db.ExecContext(ctx, "DELETE FROM auth_sessions WHERE family_id = ?", raceFamily) }()
	raceSourcePublic, err := randomUUID()
	if err != nil {
		t.Fatal("generate race source ID", err)
	}
	raceSource := mk(raceSourcePublic, tokenHash('r'))
	raceSource.FamilyID = raceFamily
	var raceSourceID uint64
	if err := database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
		if err := r.Create(ctx, tx, raceSource); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT id FROM auth_sessions WHERE public_id = ?", raceSourcePublic).Scan(&raceSourceID)
	}); err != nil {
		t.Fatal("create race source", err)
	}
	raceReplacementPublic, err := randomUUID()
	if err != nil {
		t.Fatal("generate race replacement ID", err)
	}
	raceReplacement := mk(raceReplacementPublic, tokenHash('s'))
	raceReplacement.FamilyID = raceFamily
	raceReplacement.ExpiresAt = raceSource.ExpiresAt
	startRace := make(chan struct{})
	rotateDone := make(chan error, 1)
	revokeDone := make(chan error, 1)
	go func() {
		<-startRace
		rotateDone <- database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
			return r.Rotate(ctx, tx, raceSourceID, raceReplacement, time.Now().UTC())
		})
	}()
	go func() {
		<-startRace
		revokeDone <- database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
			return r.RevokeFamily(ctx, tx, raceFamily, time.Now().UTC())
		})
	}()
	close(startRace)
	rotateErr := <-rotateDone
	if rotateErr != nil && rotateErr != authentication.ErrSessionConflict {
		t.Fatalf("rotation/family-revoke race returned unexpected error: %v", rotateErr)
	}
	if err := <-revokeDone; err != nil {
		t.Fatalf("family revoke in rotation race: %v", err)
	}
	var raceCount, raceRevoked int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*), SUM(revoked_at IS NOT NULL)
		FROM auth_sessions WHERE family_id = ?`, raceFamily).Scan(&raceCount, &raceRevoked); err != nil {
		t.Fatal("read rotation/revocation race state", err)
	}
	if raceCount < 1 || raceCount != raceRevoked {
		t.Fatalf("race family total/revoked = %d/%d; expected every committed session revoked", raceCount, raceRevoked)
	}
}

func uuidFromHex(s string) string {
	return s[:8] + "-" + s[8:12] + "-4" + s[13:16] + "-8" + s[17:20] + "-" + s[20:]
}
