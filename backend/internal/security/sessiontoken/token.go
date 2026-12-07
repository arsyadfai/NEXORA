// Package sessiontoken creates opaque browser session tokens and their storage hashes.
package sessiontoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
)

const TokenBytes = 32

type Generator struct{}

func NewGenerator() Generator { return Generator{} }

// Generate returns a URL-safe 256-bit token and its lowercase SHA-256 hex digest.
func (Generator) Generate() (string, string, error) {
	raw := make([]byte, TokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", errors.New("session token generation failed")
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(digest[:]), nil
}
