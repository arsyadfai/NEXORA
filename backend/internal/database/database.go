package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

const pingTimeout = 5 * time.Second
const maxPoolConnections = 20
const connMaxLifetime = 3 * time.Minute

// Config holds the settings needed to connect to MariaDB/MySQL.
type Config struct {
	Host         string
	Port         int
	User         string
	Password     string
	Name         string
	MaxOpenConns int
	MaxIdleConns int
}

func (c Config) validate() error {
	if strings.TrimSpace(c.Host) == "" || strings.TrimSpace(c.User) == "" || strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("database host, user, and name must not be empty or whitespace")
	}
	if strings.TrimSpace(c.Password) == "" {
		return fmt.Errorf("database password must not be empty or whitespace")
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("database port must be between 1 and 65535")
	}
	if c.MaxOpenConns < 1 || c.MaxOpenConns > maxPoolConnections || c.MaxIdleConns < 0 || c.MaxIdleConns > c.MaxOpenConns {
		return fmt.Errorf("invalid database connection pool limits")
	}
	return nil
}

// buildDSN builds a credential-bearing driver DSN for internal use only.
func buildDSN(c Config) (string, error) {
	if err := c.validate(); err != nil {
		return "", err
	}
	cfg := mysql.NewConfig()
	cfg.User = c.User
	cfg.Passwd = c.Password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(c.Host, fmt.Sprint(c.Port))
	cfg.DBName = c.Name
	cfg.ParseTime = true
	// Loc controls Go time parsing only; it does not set MariaDB session time_zone.
	cfg.Loc = time.UTC
	cfg.Params = map[string]string{"charset": "utf8mb4"}
	// System-variable DSN parameters are applied by the driver for every new
	// physical connection created by the pool. QueryEscape protects the SQL
	// string value while keeping the DSN's parameter encoding unambiguous.
	dsn := cfg.FormatDSN()
	dsn += "&time_zone=" + url.QueryEscape("'+00:00'")
	return dsn, nil
}

// Open creates and verifies a pooled database connection.
func Open(ctx context.Context, c Config) (*sql.DB, error) {
	dsn, err := buildDSN(c)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database connection: %w", sanitizePingError(err))
	}
	db.SetMaxOpenConns(c.MaxOpenConns)
	db.SetMaxIdleConns(c.MaxIdleConns)
	// A three-minute lifetime avoids overly long-lived connections and lets
	// replacement connections reapply the session configuration.
	db.SetConnMaxLifetime(connMaxLifetime)
	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("database connection check failed: %w", sanitizePingError(err))
	}
	return db, nil
}

// sanitizePingError preserves useful failure classes without exposing driver
// messages, which may contain connection details such as a DSN.
func sanitizePingError(err error) error {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return fmt.Errorf("MariaDB error number %d", mysqlErr.Number)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("ping timed out: %w", context.DeadlineExceeded)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("ping canceled: %w", context.Canceled)
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return fmt.Errorf("network timeout")
		}
		return fmt.Errorf("network connection error")
	}
	return fmt.Errorf("driver ping error")
}
