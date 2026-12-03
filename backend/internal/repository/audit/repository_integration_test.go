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
	get := func(key string) string { return os.Getenv(key) }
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
	cfg := database.Config{Host: get("NEXORA_TEST_DB_HOST"), Port: port, User: get("NEXORA_TEST_DB_USER"), Password: get("NEXORA_TEST_DB_PASSWORD"), Name: name, MaxOpenConns: 2, MaxIdleConns: 1}
	if cfg.Host == "" || cfg.User == "" || cfg.Password == "" {
		t.Fatal("integration database configuration is incomplete")
	}
	db, err := database.Open(context.Background(), cfg)
	if err != nil {
		t.Fatalf("open integration database: %v", err)
	}
	defer db.Close()
	if err := db.QueryRow("SELECT 1 FROM audit_logs LIMIT 0").Err(); err != nil {
		t.Fatal("dedicated test database must already have the audit_logs migration")
	}
	var suffixBytes [8]byte
	if _, err := rand.Read(suffixBytes[:]); err != nil {
		t.Fatal("generate test table identifier")
	}
	table := "nexora_atomicity_test_" + hex.EncodeToString(suffixBytes[:])
	if _, err := db.Exec("CREATE TABLE `" + table + "` (id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY, value VARCHAR(40) NOT NULL) ENGINE=InnoDB"); err != nil {
		t.Fatal("create isolated test table")
	}
	defer func() { _, _ = db.Exec("DROP TABLE `" + table + "`") }()
	requestID := "atomic-" + hex.EncodeToString(suffixBytes[:])
	if err := database.WithinTransaction(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), "INSERT INTO `"+table+"` (value) VALUES (?)", "committed"); err != nil {
			return err
		}
		event := validEvent()
		event.RequestID = requestID
		return NewRepository(tx).Insert(context.Background(), event)
	}); err != nil {
		t.Fatalf("commit domain and audit writes: %v", err)
	}
	var domainCount, auditCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM `"+table+"` WHERE value = ?", "committed").Scan(&domainCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM audit_logs WHERE request_id = ?", requestID).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if domainCount != 1 || auditCount != 1 {
		t.Fatalf("committed domain/audit rows = %d/%d", domainCount, auditCount)
	}

	failedRequest := "atomic-failed-" + hex.EncodeToString(suffixBytes[:])
	err = database.WithinTransaction(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(context.Background(), "INSERT INTO `"+table+"` (value) VALUES (?)", "rolled-back"); err != nil {
			return err
		}
		event := validEvent()
		event.RequestID = failedRequest
		return NewRepository(auditInsertFailExecutor{Tx: tx}).Insert(context.Background(), event)
	})
	if err == nil || !strings.Contains(err.Error(), "forced audit INSERT failure") {
		t.Fatalf("expected audit INSERT failure to reach transaction callback, got %v", err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM `"+table+"` WHERE value = ?", "rolled-back").Scan(&domainCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM audit_logs WHERE request_id = ?", failedRequest).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if domainCount != 0 || auditCount != 0 {
		t.Fatalf("rolled back domain/audit rows = %d/%d", domainCount, auditCount)
	}
}
