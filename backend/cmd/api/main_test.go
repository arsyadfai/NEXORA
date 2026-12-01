package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvironmentFilePath(t *testing.T) {
	executablePath := filepath.Join("deploy", "bin", "nexora-api")
	executableDir := filepath.Dir(executablePath)
	absolute := filepath.Join(t.TempDir(), "custom.env")

	tests := []struct {
		name           string
		configuredPath string
		want           string
	}{
		{name: "default", want: filepath.Join(executableDir, ".env")},
		{name: "empty defaults", configuredPath: "", want: filepath.Join(executableDir, ".env")},
		{name: "whitespace defaults", configuredPath: " \t ", want: filepath.Join(executableDir, ".env")},
		{name: "absolute path", configuredPath: absolute, want: filepath.Clean(absolute)},
		{name: "relative path", configuredPath: filepath.Join("config", "service.env"), want: filepath.Join(executableDir, "config", "service.env")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := environmentFilePath(executablePath, test.configuredPath); got != test.want {
				t.Fatalf("environmentFilePath() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestEnvironmentFilePathIsIndependentOfWorkingDirectory(t *testing.T) {
	workingDir := t.TempDir()
	withWorkingDirectory(t, workingDir)
	executablePath := filepath.Join(t.TempDir(), "bin", "nexora-api")
	got := environmentFilePath(executablePath, filepath.Join("settings", ".env"))
	want := filepath.Join(filepath.Dir(executablePath), "settings", ".env")
	if got != want {
		t.Fatalf("environmentFilePath() = %q, want %q", got, want)
	}
}

func TestLoadEnvironmentMissingFileIsAllowed(t *testing.T) {
	if err := loadEnvironmentFile(filepath.Join(t.TempDir(), ".env")); err != nil {
		t.Fatalf("expected missing .env to be allowed, got %v", err)
	}
}

func TestLoadEnvironmentMalformedFileReturnsSafeError(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	secret := "very-secret-value"
	if err := os.WriteFile(envPath, []byte("UNFINISHED='"+secret), 0600); err != nil {
		t.Fatal(err)
	}
	err := loadEnvironmentFile(envPath)
	if err == nil {
		t.Fatal("expected malformed .env to fail")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), envPath) {
		t.Fatalf("error exposed file contents or path: %v", err)
	}
}

func TestLoadEnvironmentPreservesSystemEnvironmentPrecedence(t *testing.T) {
	envPath := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(envPath, []byte("NEXORA_TEST_ENV=file-value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NEXORA_TEST_ENV", "system-value")
	if err := loadEnvironmentFile(envPath); err != nil {
		t.Fatalf("loadEnvironmentFile() error = %v", err)
	}
	if got := os.Getenv("NEXORA_TEST_ENV"); got != "system-value" {
		t.Fatalf("NEXORA_TEST_ENV = %q, want system-value", got)
	}
}

func withWorkingDirectory(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})
}

func TestShutdownServerClosesAndReturnsShutdownError(t *testing.T) {
	shutdownErr := errors.New("shutdown failed")
	closeCalled := false
	err := shutdownServer(context.Background(), func(context.Context) error {
		return shutdownErr
	}, func() error {
		closeCalled = true
		return nil
	})
	if !closeCalled {
		t.Fatal("expected server.Close to be attempted")
	}
	if !errors.Is(err, shutdownErr) {
		t.Fatalf("expected shutdown error to be returned, got %v", err)
	}
}

func TestShutdownServerReturnsCloseErrorToo(t *testing.T) {
	shutdownErr := errors.New("shutdown failed")
	closeErr := errors.New("close failed")
	err := shutdownServer(context.Background(), func(context.Context) error {
		return shutdownErr
	}, func() error {
		return closeErr
	})
	if !errors.Is(err, shutdownErr) || !errors.Is(err, closeErr) {
		t.Fatalf("expected both shutdown and close errors, got %v", err)
	}
	if !strings.Contains(err.Error(), "HTTP server shutdown failed") {
		t.Fatalf("missing shutdown context: %v", err)
	}
}
