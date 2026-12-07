package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"

	"nexora/backend/internal/database"
	"nexora/backend/internal/testutil"
)

type auditInsertFailExecutor struct {
	*sql.Tx
}

func (e auditInsertFailExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(query)), "INSERT INTO AUDIT_LOGS") {
		return nil, fmt.Errorf("forced audit INSERT failure")
	}
	return e.Tx.ExecContext(ctx, query, args...)
}

func TestMariaDBTransactionAtomicity(t *testing.T) {
	if os.Getenv("NEXORA_RUN_DB_INTEGRATION") != "true" {
		t.Skip("set NEXORA_RUN_DB_INTEGRATION=true with a dedicated *_test database to opt in")
	}
	cfg, err := testutil.LoadIntegrationDatabaseConfig()
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open integration database: %v", err)
	}
	defer db.Close()
	if err := db.QueryRow("SELECT 1 FROM audit_logs LIMIT 0").Err(); err != nil {
		t.Fatal("dedicated test database must already have the audit_logs migration")
	}
	var suffixBytes [16]byte
	if _, err := rand.Read(suffixBytes[:]); err != nil {
		t.Fatal("generate test table identifier")
	}
	suffix := hex.EncodeToString(suffixBytes[:])
	publicID := fmt.Sprintf("%s-%s-4%s-8%s-%s", suffix[:8], suffix[8:12], suffix[13:16], suffix[17:20], suffix[20:])
	email := "atomic-" + suffix + "@example.test"
	failedPublicID := "f" + publicID[1:]
	failedEmail := "atomic-failed-" + suffix + "@example.test"
	defer func() {
		_, _ = db.Exec("DELETE FROM users WHERE email IN (?, ?)", email, failedEmail)
	}()
	requestID := "atomic-" + suffix
	if err := database.WithinTransaction(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), `INSERT INTO users (public_id,email,display_name,password_hash,status) VALUES (?,?,?,?,'active')`, publicID, email, "Atomicity Integration", "test-hash"); err != nil {
			return err
		}
		event := validEvent()
		event.RequestID = requestID
		return NewRepository(tx).Insert(context.Background(), event)
	}); err != nil {
		t.Fatalf("commit domain and audit writes: %v", err)
	}
	var domainCount, auditCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE email = ?", email).Scan(&domainCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM audit_logs WHERE request_id = ?", requestID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if domainCount != 1 || auditCount != 1 {
		t.Fatalf("committed domain/audit rows = %d/%d", domainCount, auditCount)
	}

	failedRequest := "atomic-failed-" + suffix
	err = database.WithinTransaction(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), `INSERT INTO users (public_id,email,display_name,password_hash,status) VALUES (?,?,?,?,'active')`, failedPublicID, failedEmail, "Atomicity Integration", "test-hash"); err != nil {
			return err
		}
		event := validEvent()
		event.RequestID = failedRequest
		return NewRepository(auditInsertFailExecutor{Tx: tx}).Insert(context.Background(), event)
	})
	if err == nil || !strings.Contains(err.Error(), "forced audit INSERT failure") {
		t.Fatalf("expected audit INSERT failure to reach transaction callback, got %v", err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM users WHERE email = ?", failedEmail).Scan(&domainCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM audit_logs WHERE request_id = ?", failedRequest).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if domainCount != 0 || auditCount != 0 {
		t.Fatalf("rolled back domain/audit rows = %d/%d", domainCount, auditCount)
	}
}
