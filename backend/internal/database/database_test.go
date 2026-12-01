package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestDSNConfiguration(t *testing.T) {
	dsn, err := buildDSN(Config{Host: "127.0.0.1", Port: 3306, User: "nexora_app", Password: "placeholder", Name: "nexora_dev", MaxOpenConns: 10, MaxIdleConns: 5})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Addr != "127.0.0.1:3306" || parsed.DBName != "nexora_dev" || !parsed.ParseTime || parsed.Loc != time.UTC || !strings.Contains(dsn, "charset=utf8mb4") {
		t.Fatalf("unexpected DSN settings: %+v", parsed)
	}
	if !strings.Contains(dsn, "time_zone=%27%2B00%3A00%27") {
		t.Fatalf("DSN does not contain the encoded UTC session timezone: %s", dsn)
	}
	if got := parsed.Params["time_zone"]; got != "'+00:00'" {
		t.Fatalf("unexpected parsed session timezone %q", got)
	}
}

func TestDSNRejectsInvalidPool(t *testing.T) {
	_, err := buildDSN(Config{Host: "localhost", Port: 3306, User: "app", Password: "placeholder", Name: "db", MaxOpenConns: 2, MaxIdleConns: 3})
	if err == nil {
		t.Fatal("expected invalid pool to fail")
	}
}

func TestDSNRejectsWhitespaceAndExcessivePool(t *testing.T) {
	base := Config{Host: "localhost", Port: 3306, User: "app", Password: "placeholder", Name: "db", MaxOpenConns: 10, MaxIdleConns: 5}
	for _, field := range []string{"host", "user", "password", "name"} {
		c := base
		switch field {
		case "host":
			c.Host = " \t"
		case "user":
			c.User = " \t"
		case "password":
			c.Password = " \t"
		case "name":
			c.Name = " \t"
		}
		if _, err := buildDSN(c); err == nil {
			t.Errorf("expected whitespace %s to fail", field)
		}
	}
	base.MaxOpenConns = 21
	if _, err := buildDSN(base); err == nil {
		t.Fatal("expected excessive pool to fail")
	}
}

func TestSanitizePingErrorContextFailures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause error
		want  string
	}{
		{name: "canceled", cause: context.Canceled, want: "ping canceled"},
		{name: "deadline", cause: context.DeadlineExceeded, want: "ping timed out"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const sensitive = "driver DSN password=secret-placeholder"
			err := sanitizePingError(fmt.Errorf("%s: %w", sensitive, tc.cause))
			if !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), sensitive) {
				t.Fatalf("unexpected sanitized error: %v", err)
			}
			if !errors.Is(err, tc.cause) {
				t.Fatalf("sanitized error should preserve cause %v", tc.cause)
			}
		})
	}
}

func TestSanitizePingErrorDoesNotExposeDriverMessage(t *testing.T) {
	const sensitive = "mysql:tcp(db)/user:secret-placeholder"
	err := sanitizePingError(errors.New(sensitive))
	if strings.Contains(err.Error(), sensitive) {
		t.Fatal("sanitized error exposed driver message")
	}
	if !strings.Contains(err.Error(), "driver ping error") {
		t.Fatalf("missing diagnostic: %v", err)
	}
}
