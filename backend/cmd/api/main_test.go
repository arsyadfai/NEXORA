package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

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
