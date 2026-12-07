package email

import (
	"errors"
	"strings"
	"testing"
)

func TestCanonicalizeAcceptsLocalPartAtMaximumLength(t *testing.T) {
	local := strings.Repeat("a", 64)
	input := local + "@example.com"

	got, err := Canonicalize(input)
	if err != nil {
		t.Fatalf("Canonicalize() error = %v", err)
	}
	if want := input; got != want {
		t.Fatalf("Canonicalize() = %q, want %q", got, want)
	}
}

func TestCanonicalizeAcceptsAddressAtMaximumLength(t *testing.T) {
	local := strings.Repeat("a", 64)
	domain := strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 61)
	input := local + "@" + domain

	got, err := Canonicalize(input)
	if err != nil {
		t.Fatalf("Canonicalize() error = %v", err)
	}
	if len(got) != 254 {
		t.Fatalf("len(Canonicalize()) = %d, want 254", len(got))
	}
	if got != input {
		t.Fatalf("Canonicalize() = %q, want %q", got, input)
	}
}

func TestCanonicalize(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "trim whitespace", input: "  User@example.com \t", want: "user@example.com"},
		{name: "lowercase local and domain", input: "Support@EXAMPLE.COM", want: "support@example.com"},
		{name: "IDNA domain", input: "User@bücher.example", want: "user@xn--bcher-kva.example"},
		{name: "canonicalization is consistent", input: "  USER@BÜCHER.EXAMPLE ", want: "user@xn--bcher-kva.example"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Canonicalize(tt.input)
			if err != nil {
				t.Fatalf("Canonicalize() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("Canonicalize() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCanonicalizeRejectsInvalidAddresses(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{name: "empty"},
		{name: "whitespace only", input: " \t\n"},
		{name: "non ASCII local part", input: "üser@example.com"},
		{name: "missing local part", input: "@example.com"},
		{name: "missing domain", input: "user@"},
		{name: "multiple at signs", input: "user@@example.com"},
		{name: "display name", input: "User Name <user@example.com>"},
		{name: "comment", input: "user(comment)@example.com"},
		{name: "local starts with dot", input: ".user@example.com"},
		{name: "local ends with dot", input: "user.@example.com"},
		{name: "consecutive local dots", input: "first..last@example.com"},
		{name: "local contains whitespace", input: "first last@example.com"},
		{name: "domain has empty label", input: "user@example..com"},
		{name: "domain label starts with hyphen", input: "user@-example.com"},
		{name: "domain label ends with hyphen", input: "user@example-.com"},
		{name: "single label domain", input: "user@localhost"},
		{name: "trailing domain dot", input: "user@example.com."},
		{name: "domain contains underscore", input: "user@exa_mple.com"},
		{name: "local part too long", input: strings.Repeat("a", 65) + "@example.com"},
		{name: "domain label too long", input: "user@" + strings.Repeat("a", 64) + ".com"},
		{name: "address exceeds database limit", input: strings.Repeat("a", 64) + "@" + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 60) + ".com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Canonicalize(tt.input)
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("Canonicalize() error = %v, want ErrInvalid", err)
			}
			if got != "" {
				t.Fatalf("Canonicalize() = %q, want empty result", got)
			}
		})
	}
}

func TestCanonicalizeErrorDoesNotContainInput(t *testing.T) {
	input := "private-address-value"
	_, err := Canonicalize(input)
	if err == nil || strings.Contains(err.Error(), input) {
		t.Fatalf("Canonicalize() error = %v, must be generic and not contain input", err)
	}
}
