// Package email provides canonical email address handling for identity flows.
package email

import (
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

var ErrInvalid = errors.New("invalid email address")

// Canonicalize trims surrounding whitespace, lowercases the address, and converts
// internationalized domains to their ASCII IDNA form. It accepts only dot-atom
// ASCII local-parts and fully qualified domains.
func Canonicalize(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || !utf8.ValidString(value) {
		return "", ErrInvalid
	}

	if strings.Count(value, "@") != 1 {
		return "", ErrInvalid
	}
	local, domain, _ := strings.Cut(value, "@")
	if !validLocalPart(local) {
		return "", ErrInvalid
	}

	domainASCII, err := idna.Lookup.ToASCII(domain)
	if err != nil {
		return "", ErrInvalid
	}
	domainASCII = strings.ToLower(domainASCII)
	if !validDomain(domainASCII) {
		return "", ErrInvalid
	}

	canonical := strings.ToLower(local) + "@" + domainASCII
	if len(canonical) > 254 {
		return "", ErrInvalid
	}
	return canonical, nil
}

func validLocalPart(local string) bool {
	if len(local) == 0 || len(local) > 64 || local[0] == '.' || local[len(local)-1] == '.' {
		return false
	}
	previousDot := false
	for i := 0; i < len(local); i++ {
		c := local[i]
		if c == '.' {
			if previousDot {
				return false
			}
			previousDot = true
			continue
		}
		previousDot = false
		if isASCIIAlphaNumeric(c) || strings.ContainsRune("!#$%&'*+/=?^_`{|}~-", rune(c)) {
			continue
		}
		return false
	}
	return true
}

func validDomain(domain string) bool {
	if len(domain) == 0 || len(domain) > 253 || strings.HasSuffix(domain, ".") {
		return false
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || !isASCIIAlphaNumeric(label[0]) || !isASCIIAlphaNumeric(label[len(label)-1]) {
			return false
		}
		for i := 1; i < len(label)-1; i++ {
			if !isASCIIAlphaNumeric(label[i]) && label[i] != '-' {
				return false
			}
		}
	}
	return true
}

func isASCIIAlphaNumeric(value byte) bool {
	return value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z' || value >= '0' && value <= '9'
}
