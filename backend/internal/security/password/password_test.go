package password

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
)

func TestHashAndVerifyPassword(t *testing.T) {
	const value = "correct horse battery staple"
	encoded, err := Hash(value)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Fatalf("hash does not encode the expected algorithm and baseline parameters: %q", encoded)
	}
	match, rehash, err := Verify(value, encoded)
	if err != nil || !match || rehash {
		t.Fatalf("Verify() = (%v, %v, %v), want (true, false, nil)", match, rehash, err)
	}
}

func TestVerifyRejectsWrongPassword(t *testing.T) {
	encoded, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	match, rehash, err := Verify("incorrect horse battery staple", encoded)
	if err != nil || match || rehash {
		t.Fatalf("Verify() = (%v, %v, %v), want (false, false, nil)", match, rehash, err)
	}
}

func TestHashUsesUniqueRandomSalts(t *testing.T) {
	first, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("same password unexpectedly produced the same encoded hash")
	}
}

func TestVerifyMalformedHashesSafely(t *testing.T) {
	for _, hash := range []string{
		"", "plaintext", "$argon2i$v=19$m=65536,t=3,p=1$abc$def",
		"$argon2id$v=18$m=65536,t=3,p=1$abc$def",
		"$argon2id$v=19$m=999999999,t=3,p=1$YWJj$ZGVm",
		"$argon2id$v=19$m=65536,t=3,p=1$%%%$ZGVm",
	} {
		t.Run(hash, func(t *testing.T) {
			match, rehash, err := Verify("correct horse battery staple", hash)
			if err == nil || match || rehash {
				t.Fatalf("Verify() = (%v, %v, %v), want safe malformed-hash error", match, rehash, err)
			}
		})
	}
}

func TestVerifyRejectsOversizedHashesBeforeParsing(t *testing.T) {
	for _, hash := range []string{
		strings.Repeat("x", maxEncodedHashBytes+1),
		strings.Repeat("$", 1024*1024),
	} {
		match, rehash, err := Verify("correct horse battery staple", hash)
		if !errors.Is(err, ErrMalformedHash) || match || rehash {
			t.Fatalf("Verify(oversized hash of %d bytes) = (%v, %v, %v), want malformed-hash error", len(hash), match, rehash, err)
		}
	}
}

func TestDecodeHashRejectsInvalidParameters(t *testing.T) {
	for _, tc := range []struct {
		name   string
		params string
	}{
		{name: "memory zero", params: "m=0,t=1,p=1"},
		{name: "iterations zero", params: "m=8,t=0,p=1"},
		{name: "parallelism zero", params: "m=8,t=1,p=0"},
		{name: "memory below lane minimum", params: "m=7,t=1,p=1"},
		{name: "parallelism above maximum", params: "m=136,t=1,p=17"},
		{name: "iteration above maximum", params: "m=8,t=11,p=1"},
		{name: "memory above maximum", params: "m=262145,t=1,p=1"},
		{name: "numeric overflow", params: "m=4294967296,t=1,p=1"},
		{name: "duplicate parameter", params: "m=8,m=8,t=1,p=1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, _, err := decodeHash(testEncodedHash(tc.params, SaltLength, KeyLength)); !errors.Is(err, ErrMalformedHash) {
				t.Fatalf("decodeHash() error = %v, want malformed-hash error", err)
			}
		})
	}
}

func TestDecodeHashAcceptsMaximumAllowedParameters(t *testing.T) {
	params, salt, key, err := decodeHash(testEncodedHash("m=262144,t=10,p=16", SaltLength, KeyLength))
	if err != nil {
		t.Fatalf("decodeHash(maximum valid parameters) error = %v", err)
	}
	if params != (Parameters{Memory: maxVerifyMemory, Iterations: maxVerifyIterations, Parallelism: maxVerifyParallelism}) {
		t.Fatalf("decoded parameters = %+v, unexpected values", params)
	}
	if len(salt) != SaltLength || len(key) != KeyLength {
		t.Fatalf("decoded salt/key lengths = %d/%d, want %d/%d", len(salt), len(key), SaltLength, KeyLength)
	}
}

func TestWithArgon2SlotBoundsConcurrencyAndReleasesAfterSuccess(t *testing.T) {
	semaphore := &argon2Semaphore{slots: make(chan struct{}, argon2Concurrency)}
	firstStarted := make(chan struct{})
	secondStarted := make(chan struct{})
	thirdStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	releaseSecond := make(chan struct{})
	firstDone := make(chan error, 1)
	secondDone := make(chan error, 1)

	go func() {
		firstDone <- withArgon2Slot(context.Background(), semaphore, func() error {
			close(firstStarted)
			<-releaseFirst
			return nil
		})
	}()
	<-firstStarted
	go func() {
		secondDone <- withArgon2Slot(context.Background(), semaphore, func() error {
			close(secondStarted)
			<-releaseSecond
			return nil
		})
	}()
	<-secondStarted

	thirdDone := make(chan error, 1)
	go func() {
		thirdDone <- withArgon2Slot(context.Background(), semaphore, func() error {
			close(thirdStarted)
			return nil
		})
	}()

	awaitWaiters(t, &semaphore.waiters, 1)
	select {
	case <-thirdStarted:
		t.Fatal("third operation started while both slots were occupied")
	default:
	}
	close(releaseFirst)
	<-thirdStarted
	if err := <-thirdDone; err != nil {
		t.Fatalf("third operation error = %v", err)
	}
	close(releaseSecond)
	if err := <-firstDone; err != nil {
		t.Fatalf("first operation error = %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second operation error = %v", err)
	}
	if len(semaphore.slots) != 0 {
		t.Fatalf("remaining occupied slots = %d, want 0", len(semaphore.slots))
	}
}

func TestWithArgon2SlotCancellationWhileWaitingDoesNotRunOperation(t *testing.T) {
	semaphore := &argon2Semaphore{slots: make(chan struct{}, argon2Concurrency)}
	release := make(chan struct{})
	holdersDone := make(chan struct{}, argon2Concurrency)
	holdersStarted := make(chan struct{}, argon2Concurrency)
	for range argon2Concurrency {
		go func() {
			_ = withArgon2Slot(context.Background(), semaphore, func() error { holdersStarted <- struct{}{}; <-release; return nil })
			holdersDone <- struct{}{}
		}()
	}
	for range argon2Concurrency {
		<-holdersStarted
	}
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		close(started)
		result <- withArgon2Slot(ctx, semaphore, func() error {
			t.Error("operation ran despite cancellation while waiting")
			return nil
		})
	}()
	<-started
	awaitWaiters(t, &semaphore.waiters, 1)
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting call error = %v, want context.Canceled", err)
	}
	if len(semaphore.slots) != argon2Concurrency {
		t.Fatalf("cancellation changed occupied slots to %d, want %d", len(semaphore.slots), argon2Concurrency)
	}
	close(release)
	<-holdersDone
	<-holdersDone
}

func TestWithArgon2SlotReleasesAfterOperationError(t *testing.T) {
	semaphore := &argon2Semaphore{slots: make(chan struct{}, 1)}
	wantErr := errors.New("operation failed")
	if err := withArgon2Slot(context.Background(), semaphore, func() error { return wantErr }); !errors.Is(err, wantErr) {
		t.Fatalf("operation error = %v, want %v", err, wantErr)
	}
	if len(semaphore.slots) != 0 {
		t.Fatal("slot remained occupied after operation error")
	}
}

func TestContextAPIsUseSharedArgon2Slots(t *testing.T) {
	for _, call := range []struct {
		name string
		fn   func(context.Context) error
	}{
		{name: "hash", fn: func(ctx context.Context) error {
			_, err := HashContext(ctx, "correct horse battery staple")
			return err
		}},
		{name: "verify", fn: func(ctx context.Context) error {
			_, _, err := VerifyContext(ctx, "correct horse battery staple", testEncodedHash("m=65536,t=3,p=1", SaltLength, KeyLength))
			return err
		}},
	} {
		t.Run(call.name, func(t *testing.T) {
			argon2Slots.slots <- struct{}{}
			argon2Slots.slots <- struct{}{}
			ctx, cancel := context.WithCancel(context.Background())
			started := make(chan struct{})
			result := make(chan error, 1)
			go func() { close(started); result <- call.fn(ctx) }()
			<-started
			awaitWaiters(t, &argon2Slots.waiters, 1)
			cancel()
			if err := <-result; !errors.Is(err, context.Canceled) {
				t.Fatalf("API error = %v, want context.Canceled", err)
			}
			<-argon2Slots.slots
			<-argon2Slots.slots
		})
	}
}

func TestLegacyAPIsWaitForSharedSemaphore(t *testing.T) {
	release := make(chan struct{})
	holdersStarted := make(chan struct{}, argon2Concurrency)
	holdersDone := make(chan struct{}, argon2Concurrency)
	for range argon2Concurrency {
		go func() {
			_ = withArgon2Slot(context.Background(), &argon2Slots, func() error {
				holdersStarted <- struct{}{}
				<-release
				return nil
			})
			holdersDone <- struct{}{}
		}()
	}
	for range argon2Concurrency {
		<-holdersStarted
	}
	for _, call := range []struct {
		name string
		fn   func() error
	}{
		{name: "Hash", fn: func() error { _, err := Hash("correct horse battery staple"); return err }},
		{name: "Verify", fn: func() error {
			_, _, err := Verify("correct horse battery staple", testEncodedHash("m=8,t=1,p=1", SaltLength, KeyLength))
			return err
		}},
	} {
		t.Run(call.name, func(t *testing.T) {
			done := make(chan error, 1)
			go func() { done <- call.fn() }()
			awaitWaiters(t, &argon2Slots.waiters, 1)
			select {
			case err := <-done:
				t.Fatalf("legacy API finished before a slot was released: %v", err)
			default:
			}
			close(release)
			for range argon2Concurrency {
				<-holdersDone
			}
			if err := <-done; err != nil {
				t.Fatalf("legacy API error after slot release = %v", err)
			}
		})
		release = make(chan struct{})
		holdersStarted = make(chan struct{}, argon2Concurrency)
		holdersDone = make(chan struct{}, argon2Concurrency)
		if call.name != "Verify" {
			for range argon2Concurrency {
				go func() {
					_ = withArgon2Slot(context.Background(), &argon2Slots, func() error {
						holdersStarted <- struct{}{}
						<-release
						return nil
					})
					holdersDone <- struct{}{}
				}()
			}
			for range argon2Concurrency {
				<-holdersStarted
			}
		}
	}
}

func awaitWaiters(t *testing.T, waiters *atomic.Int32, want int32) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for waiters.Load() != want {
		if time.Now().After(deadline) {
			t.Fatalf("waiter count = %d, want %d", waiters.Load(), want)
		}
		runtime.Gosched()
	}
}

func TestDecodeHashRejectsInvalidKeyLengths(t *testing.T) {
	for _, keyLength := range []int{0, 15, maxKeyLength + 1} {
		if _, _, _, err := decodeHash(testEncodedHash("m=8,t=1,p=1", SaltLength, keyLength)); !errors.Is(err, ErrMalformedHash) {
			t.Errorf("decodeHash(key length %d) error = %v, want malformed-hash error", keyLength, err)
		}
	}
}

func TestHashValidatesPasswordLength(t *testing.T) {
	if _, err := Hash(""); err != ErrEmptyPassword {
		t.Fatalf("Hash(empty) error = %v, want %v", err, ErrEmptyPassword)
	}
	if _, err := Hash("short"); err != ErrPasswordTooShort {
		t.Fatalf("Hash(short) error = %v, want %v", err, ErrPasswordTooShort)
	}
	if _, err := Hash(strings.Repeat("a", MaxPasswordBytes+1)); err != ErrPasswordTooLong {
		t.Fatalf("Hash(too long) error = %v, want %v", err, ErrPasswordTooLong)
	}
	if _, err := Hash(strings.Repeat("a", MaxPasswordBytes)); err != nil {
		t.Fatalf("Hash(exactly 128 bytes) error = %v", err)
	}
	if _, err := Hash(strings.Repeat("é", 65)); err != ErrPasswordTooLong {
		t.Fatalf("Hash(too many UTF-8 bytes) error = %v, want %v", err, ErrPasswordTooLong)
	}
	if _, err := Hash(strings.Repeat("é", MinPasswordRunes)); err != nil {
		t.Fatalf("Hash(12 Unicode characters) error = %v", err)
	}
}

func TestHashRejectsInvalidUTF8(t *testing.T) {
	password := string([]byte{0xff, 0xfe, 0xfd})
	if _, err := Hash(password); err != ErrInvalidUTF8 {
		t.Fatalf("Hash(invalid UTF-8) error = %v, want %v", err, ErrInvalidUTF8)
	}
	if match, rehash, err := Verify(password, "malformed"); err != ErrInvalidUTF8 || match || rehash {
		t.Fatalf("Verify(invalid UTF-8) = (%v, %v, %v), want invalid UTF-8 error", match, rehash, err)
	}
}

func TestHashPreservesWhitespace(t *testing.T) {
	const password = "  correct horse battery staple  "
	encoded, err := Hash(password)
	if err != nil {
		t.Fatal(err)
	}
	if match, _, err := Verify(password, encoded); err != nil || !match {
		t.Fatalf("Verify(password with surrounding spaces) = (%v, %v), want match", match, err)
	}
	if match, _, err := Verify(strings.TrimSpace(password), encoded); err != nil || match {
		t.Fatalf("Verify(trimmed password) = (%v, %v), want non-match", match, err)
	}
}

func TestHashDoesNotNormalizeUnicode(t *testing.T) {
	composed := strings.Repeat("\u00e9", MinPasswordRunes)
	decomposed := strings.Repeat("e\u0301", MinPasswordRunes)
	encoded, err := Hash(composed)
	if err != nil {
		t.Fatal(err)
	}
	if match, _, err := Verify(composed, encoded); err != nil || !match {
		t.Fatalf("Verify(original Unicode representation) = (%v, %v), want match", match, err)
	}
	if match, _, err := Verify(decomposed, encoded); err != nil || match {
		t.Fatalf("Verify(different Unicode representation) = (%v, %v), want non-match", match, err)
	}
}

func TestVerifyRejectsEmptyAndOversizedPasswords(t *testing.T) {
	if match, rehash, err := Verify("", "anything"); err != ErrEmptyPassword || match || rehash {
		t.Fatalf("Verify(empty) = (%v, %v, %v)", match, rehash, err)
	}
	if match, rehash, err := Verify(strings.Repeat("a", MaxPasswordBytes+1), "anything"); err != ErrPasswordTooLong || match || rehash {
		t.Fatalf("Verify(too long) = (%v, %v, %v)", match, rehash, err)
	}
}

func TestVerifyDetectsRehashForOldParameters(t *testing.T) {
	encoded := makeHashForTest(t, "correct horse battery staple", Parameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1}, SaltLength, KeyLength)
	match, rehash, err := Verify("correct horse battery staple", encoded)
	if err != nil || !match || !rehash {
		t.Fatalf("Verify(old hash) = (%v, %v, %v), want (true, true, nil)", match, rehash, err)
	}
}

func TestVerifyAcceptsBaselineParametersWithoutRehash(t *testing.T) {
	encoded := makeHashForTest(t, "correct horse battery staple", Parameters{Memory: Memory, Iterations: Iterations, Parallelism: Parallelism}, SaltLength, KeyLength)
	match, rehash, err := Verify("correct horse battery staple", encoded)
	if err != nil || !match || rehash {
		t.Fatalf("Verify(baseline hash) = (%v, %v, %v), want (true, false, nil)", match, rehash, err)
	}
}

func TestVerifyAcceptsOlderPasswordBelowCurrentMinimum(t *testing.T) {
	encoded := makeHashForTest(t, "old-pass", Parameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1}, SaltLength, KeyLength)
	match, rehash, err := Verify("old-pass", encoded)
	if err != nil || !match || !rehash {
		t.Fatalf("Verify(legacy short password) = (%v, %v, %v), want (true, true, nil)", match, rehash, err)
	}
}

func TestVerifyRehashesHashWithShortKey(t *testing.T) {
	encoded := makeHashForTest(t, "correct horse battery staple", Parameters{Memory: Memory, Iterations: Iterations, Parallelism: Parallelism}, SaltLength, 16)
	match, rehash, err := Verify("correct horse battery staple", encoded)
	if err != nil || !match || !rehash {
		t.Fatalf("Verify(short-key hash) = (%v, %v, %v), want (true, true, nil)", match, rehash, err)
	}
}

func TestVerifyDoesNotRehashParametersAboveBaseline(t *testing.T) {
	params := Parameters{Memory: Memory + 1024, Iterations: Iterations + 1, Parallelism: Parallelism}
	encoded := makeHashForTest(t, "correct horse battery staple", params, SaltLength, KeyLength)
	match, rehash, err := Verify("correct horse battery staple", encoded)
	if err != nil || !match || rehash {
		t.Fatalf("Verify(above-baseline hash) = (%v, %v, %v), want (true, false, nil)", match, rehash, err)
	}
}

func makeHashForTest(t *testing.T, password string, params Parameters, saltLength, keyLength int) string {
	t.Helper()
	salt := make([]byte, saltLength)
	if _, err := rand.Read(salt); err != nil {
		t.Fatal(err)
	}
	key := argon2.IDKey([]byte(password), salt, params.Iterations, params.Memory, params.Parallelism, uint32(keyLength))
	return encodeHash(params, salt, key)
}

func testEncodedHash(params string, saltLength, keyLength int) string {
	salt := base64.RawStdEncoding.EncodeToString(make([]byte, saltLength))
	key := base64.RawStdEncoding.EncodeToString(make([]byte, keyLength))
	return "$argon2id$v=19$" + params + "$" + salt + "$" + key
}
