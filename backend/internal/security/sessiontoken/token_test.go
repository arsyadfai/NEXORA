package sessiontoken

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func TestGeneratorProducesSecureTokenAndMatchingHash(t *testing.T) {
	generator := NewGenerator()
	token, tokenHash, err := generator.Generate()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != TokenBytes {
		t.Fatalf("generated token does not decode to %d random bytes: %v", TokenBytes, err)
	}
	if len(token) != base64.RawURLEncoding.EncodedLen(TokenBytes) || base64.RawURLEncoding.EncodeToString(raw) != token {
		t.Fatalf("generated token is not canonical unpadded Base64 URL: %q", token)
	}
	digest := sha256.Sum256([]byte(token))
	if got := hex.EncodeToString(digest[:]); got != tokenHash {
		t.Fatalf("token hash mismatch: got %s", got)
	}
	second, _, err := generator.Generate()
	if err != nil || second == token {
		t.Fatalf("token was not unique: err=%v", err)
	}
}
