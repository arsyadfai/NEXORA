// Package password provides password hashing and verification for NEXORA.
package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	Algorithm           = "argon2id"
	Version             = 19
	MinPasswordRunes    = 12
	MaxPasswordBytes    = 128
	maxEncodedHashBytes = 255
	SaltLength          = 16
	KeyLength           = 32
	Memory              = 64 * 1024 // KiB (64 MiB)
	Iterations          = 3
	Parallelism         = 1

	maxVerifyMemory      = 256 * 1024 // KiB; bounds work for parsed stored hashes.
	maxVerifyIterations  = 10
	maxVerifyParallelism = 16
	maxSaltLength        = 64
	maxKeyLength         = 64
)

var (
	ErrEmptyPassword    = errors.New("password must not be empty")
	ErrPasswordTooLong  = errors.New("password exceeds 128 bytes")
	ErrPasswordTooShort = errors.New("password must contain at least 12 Unicode characters")
	ErrInvalidUTF8      = errors.New("password must be valid UTF-8")
	ErrMalformedHash    = errors.New("malformed password hash")
)

// Hash validates a new password and returns a PHC-encoded Argon2id hash.
func Hash(password string) (string, error) {
	if err := validatePassword(password, true); err != nil {
		return "", err
	}

	salt := make([]byte, SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, Iterations, Memory, Parallelism, KeyLength)
	return encodeHash(Parameters{Memory: Memory, Iterations: Iterations, Parallelism: Parallelism}, salt, key), nil
}

// Verify compares a password to an encoded hash. It returns whether it matches
// and, only for a match, whether the hash should be upgraded to current settings.
// Invalid passwords and malformed/unsafe hashes return an error.
func Verify(password, encodedHash string) (match bool, needsRehash bool, err error) {
	if err := validatePassword(password, false); err != nil {
		return false, false, err
	}
	params, salt, expected, err := decodeHash(encodedHash)
	if err != nil {
		return false, false, ErrMalformedHash
	}
	actual := argon2.IDKey([]byte(password), salt, params.Iterations, params.Memory, params.Parallelism, uint32(len(expected)))
	match = subtle.ConstantTimeCompare(expected, actual) == 1
	return match, match && params.belowBaseline(len(expected), len(salt)), nil
}

// Parameters are the Argon2id work factors encoded in a PHC hash.
type Parameters struct {
	Memory      uint32 // KiB
	Iterations  uint32
	Parallelism uint8
}

func (p Parameters) belowBaseline(keyLength, saltLength int) bool {
	return p.Memory < Memory || p.Iterations < Iterations || p.Parallelism < Parallelism ||
		keyLength < KeyLength || saltLength < SaltLength
}

func validatePassword(password string, enforceMinimum bool) error {
	if password == "" {
		return ErrEmptyPassword
	}
	if len(password) > MaxPasswordBytes {
		return ErrPasswordTooLong
	}
	if !utf8.ValidString(password) {
		return ErrInvalidUTF8
	}
	if enforceMinimum && utf8.RuneCountInString(password) < MinPasswordRunes {
		return ErrPasswordTooShort
	}
	return nil
}

func encodeHash(params Parameters, salt, key []byte) string {
	return fmt.Sprintf("$%s$v=%d$m=%d,t=%d,p=%d$%s$%s", Algorithm, Version,
		params.Memory, params.Iterations, params.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

func decodeHash(encoded string) (Parameters, []byte, []byte, error) {
	var params Parameters
	if len(encoded) > maxEncodedHashBytes {
		return params, nil, nil, ErrMalformedHash
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != Algorithm || parts[2] != "v="+strconv.Itoa(Version) {
		return params, nil, nil, ErrMalformedHash
	}
	paramParts := strings.Split(parts[3], ",")
	if len(paramParts) != 3 {
		return params, nil, nil, ErrMalformedHash
	}
	values := make(map[string]uint64, 3)
	for _, part := range paramParts {
		key, value, ok := strings.Cut(part, "=")
		if !ok || (key != "m" && key != "t" && key != "p") {
			return params, nil, nil, ErrMalformedHash
		}
		if _, exists := values[key]; exists {
			return params, nil, nil, ErrMalformedHash
		}
		parsed, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return params, nil, nil, ErrMalformedHash
		}
		values[key] = parsed
	}
	if len(values) != 3 || values["m"] > maxVerifyMemory || values["m"] < 8*values["p"] ||
		values["t"] == 0 || values["t"] > maxVerifyIterations ||
		values["p"] == 0 || values["p"] > maxVerifyParallelism {
		return params, nil, nil, ErrMalformedHash
	}
	params = Parameters{Memory: uint32(values["m"]), Iterations: uint32(values["t"]), Parallelism: uint8(values["p"])}
	salt, saltErr := base64.RawStdEncoding.DecodeString(parts[4])
	key, keyErr := base64.RawStdEncoding.DecodeString(parts[5])
	if saltErr != nil || keyErr != nil || len(salt) < SaltLength || len(salt) > maxSaltLength ||
		len(key) < 16 || len(key) > maxKeyLength {
		return Parameters{}, nil, nil, ErrMalformedHash
	}
	return params, salt, key, nil
}
