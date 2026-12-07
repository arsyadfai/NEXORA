package main

import "testing"

func TestCanonicalizeBootstrapEmail(t *testing.T) {
	got, err := canonicalizeBootstrapEmail("  Admin@BÜCHER.example ")
	if err != nil {
		t.Fatalf("canonicalizeBootstrapEmail() error = %v", err)
	}
	if want := "admin@xn--bcher-kva.example"; got != want {
		t.Fatalf("canonicalizeBootstrapEmail() = %q, want %q", got, want)
	}
}

func TestCanonicalizeBootstrapEmailRejectsInvalidInput(t *testing.T) {
	got, err := canonicalizeBootstrapEmail("invalid-private-input")
	if err == nil {
		t.Fatal("canonicalizeBootstrapEmail() error = nil, want an error")
	}
	if got != "" {
		t.Fatalf("canonicalizeBootstrapEmail() = %q, want empty result", got)
	}
	if want := "format email tidak valid"; err.Error() != want {
		t.Fatalf("canonicalizeBootstrapEmail() error = %q, want generic error %q", err, want)
	}
}
