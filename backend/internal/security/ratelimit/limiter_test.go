package ratelimit

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

var testNow = time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

func newTestLimiter(t *testing.T) *Limiter {
	t.Helper()
	l, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestAllowUnderLimits(t *testing.T) {
	l := newTestLimiter(t)
	for i := 0; i < AccountLimit; i++ {
		if err := l.Allow("user@example.test", "192.0.2.1", testNow); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
}

func TestAccountLimit(t *testing.T) {
	l := newTestLimiter(t)
	for i := 0; i < AccountLimit; i++ {
		if err := l.Allow("acct", "192.0.2.1", testNow); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Allow("acct", "192.0.2.2", testNow); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("got %v", err)
	}
}

func TestIPLimit(t *testing.T) {
	l := newTestLimiter(t)
	for i := 0; i < IPLimit; i++ {
		if err := l.Allow(fmt.Sprintf("acct-%d", i), "192.0.2.1", testNow); err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	if err := l.Allow("another", "192.0.2.1", testNow); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("got %v", err)
	}
}

func TestAtomicRejectionDoesNotChangeOtherCounter(t *testing.T) {
	t.Run("account", func(t *testing.T) {
		l := newTestLimiter(t)
		for i := 0; i < AccountLimit; i++ {
			if err := l.Allow("acct", "192.0.2.1", testNow); err != nil {
				t.Fatal(err)
			}
		}
		before := l.ips[netip.MustParseAddr("192.0.2.1")]
		if err := l.Allow("acct", "192.0.2.2", testNow); !errors.Is(err, ErrRateLimited) {
			t.Fatal(err)
		}
		if got := l.ips[netip.MustParseAddr("192.0.2.1")]; got != before {
			t.Fatalf("IP counter changed: %+v => %+v", before, got)
		}
		if _, ok := l.ips[netip.MustParseAddr("192.0.2.2")]; ok {
			t.Fatal("rejected request created IP bucket")
		}
	})
	t.Run("ip", func(t *testing.T) {
		l := newTestLimiter(t)
		for i := 0; i < IPLimit; i++ {
			if err := l.Allow(fmt.Sprintf("acct-%d", i), "192.0.2.1", testNow); err != nil {
				t.Fatal(err)
			}
		}
		before := l.accounts[l.hashAccount("new-account")]
		if err := l.Allow("new-account", "192.0.2.1", testNow); !errors.Is(err, ErrRateLimited) {
			t.Fatal(err)
		}
		if got := l.accounts[l.hashAccount("new-account")]; got != before {
			t.Fatalf("account counter changed: %+v => %+v", before, got)
		}
	})
}

func TestAllowedRequestIncrementsBothExactlyOnce(t *testing.T) {
	l := newTestLimiter(t)
	for i := 0; i < 2; i++ {
		if err := l.Allow("acct", "192.0.2.1", testNow); err != nil {
			t.Fatal(err)
		}
	}
	if got := l.accounts[l.hashAccount("acct")].count; got != 2 {
		t.Fatalf("account count=%d", got)
	}
	if got := l.ips[netip.MustParseAddr("192.0.2.1")].count; got != 2 {
		t.Fatalf("IP count=%d", got)
	}
}

func TestWindowExpiryAndRejectedAttemptDoesNotExtendWindow(t *testing.T) {
	l := newTestLimiter(t)
	for i := 0; i < AccountLimit; i++ {
		if err := l.Allow("acct", "192.0.2.1", testNow); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Allow("acct", "192.0.2.1", testNow.Add(Window-time.Second)); !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
	if err := l.Allow("acct", "192.0.2.1", testNow.Add(Window-time.Nanosecond)); !errors.Is(err, ErrRateLimited) {
		t.Fatal("rejection extended window", err)
	}
	if err := l.Allow("acct", "192.0.2.1", testNow.Add(Window)); err != nil {
		t.Fatalf("window did not expire: %v", err)
	}
}

func TestMappedIPv6NormalizesToIPv4(t *testing.T) {
	l := newTestLimiter(t)
	if err := l.Allow("acct", "192.0.2.1", testNow); err != nil {
		t.Fatal(err)
	}
	if err := l.Allow("other", "::ffff:192.0.2.1", testNow); err != nil {
		t.Fatal(err)
	}
	if got := l.ips[netip.MustParseAddr("192.0.2.1")].count; got != 2 {
		t.Fatalf("normalized IP count=%d", got)
	}
	if len(l.ips) != 1 {
		t.Fatalf("IP buckets=%d", len(l.ips))
	}
}

func TestAccountIdentifierIsNotStoredPlaintext(t *testing.T) {
	l := newTestLimiter(t)
	identifier := "secret.person@example.test"
	if err := l.Allow(identifier, "192.0.2.1", testNow); err != nil {
		t.Fatal(err)
	}
	for key := range l.accounts {
		if strings.Contains(key, identifier) {
			t.Fatal("plaintext account identifier stored")
		}
	}
	if l.hashAccount(identifier) == fmt.Sprintf("%x", sha256Sum([]byte(identifier))) {
		t.Fatal("account uses plain SHA-256")
	}
}

func sha256Sum(b []byte) [32]byte { return sha256.Sum256(b) }

func TestCapacityBoundedAndExpiredEntriesReused(t *testing.T) {
	l := newTestLimiter(t)
	for i := 0; i < MaxAccountBuckets; i++ {
		key := fmt.Sprintf("acct-%d", i)
		l.accounts[l.hashAccount(key)] = bucket{started: testNow, count: 1}
	}
	// Existing account can use a request, but a new account is rejected without touching IP state.
	if err := l.Allow("new", "192.0.2.1", testNow); !errors.Is(err, ErrCapacityFull) {
		t.Fatalf("got %v", err)
	}
	if len(l.accounts) != MaxAccountBuckets || len(l.ips) != 0 {
		t.Fatal("capacity rejection changed state")
	}
	// Expired buckets are reclaimed before admission.
	if err := l.Allow("new", "192.0.2.1", testNow.Add(Window)); err != nil {
		t.Fatalf("expired capacity not reused: %v", err)
	}
	if len(l.accounts) != 1 || len(l.ips) != 1 {
		t.Fatal("expired entries were not cleaned")
	}
}

func TestAccountIdentifierLengthValidation(t *testing.T) {
	t.Run("254 bytes accepted", func(t *testing.T) {
		l := newTestLimiter(t)
		if err := l.Allow(strings.Repeat("a", MaxAccountIDBytes), "192.0.2.1", testNow); err != nil {
			t.Fatalf("254-byte identifier rejected: %v", err)
		}
	})
	t.Run("255 bytes rejected without mutation", func(t *testing.T) {
		l := newTestLimiter(t)
		identifier := strings.Repeat("a", MaxAccountIDBytes+1)
		if err := l.Allow(identifier, "192.0.2.1", testNow); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("got %v, want ErrInvalidInput", err)
		}
		if len(l.accounts) != 0 || len(l.ips) != 0 {
			t.Fatal("invalid identifier mutated account or IP buckets")
		}
	})
}

func TestCapacityFullRejectsNewPairedBucketsWithoutMutation(t *testing.T) {
	t.Run("IP capacity", func(t *testing.T) {
		l := newTestLimiter(t)
		for i := 0; i < MaxIPBuckets; i++ {
			l.ips[netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})] = bucket{started: testNow, count: 1}
		}
		before := make(map[netip.Addr]bucket, len(l.ips))
		for key, value := range l.ips {
			before[key] = value
		}
		if err := l.Allow("new-account", "192.0.2.1", testNow); !errors.Is(err, ErrCapacityFull) {
			t.Fatalf("got %v, want ErrCapacityFull", err)
		}
		if len(l.accounts) != 0 || len(l.ips) != MaxIPBuckets {
			t.Fatal("capacity rejection changed bucket counts")
		}
		for key, value := range before {
			if got, ok := l.ips[key]; !ok || got != value {
				t.Fatalf("active IP bucket %v changed or disappeared", key)
			}
		}
	})
	t.Run("account capacity", func(t *testing.T) {
		l := newTestLimiter(t)
		for i := 0; i < MaxAccountBuckets; i++ {
			l.accounts[l.hashAccount(fmt.Sprintf("active-%d", i))] = bucket{started: testNow, count: 1}
		}
		before := make(map[string]bucket, len(l.accounts))
		for key, value := range l.accounts {
			before[key] = value
		}
		if err := l.Allow("new-account", "192.0.2.1", testNow); !errors.Is(err, ErrCapacityFull) {
			t.Fatalf("got %v, want ErrCapacityFull", err)
		}
		if len(l.ips) != 0 || len(l.accounts) != MaxAccountBuckets {
			t.Fatal("capacity rejection changed bucket counts")
		}
		for key, value := range before {
			if got, ok := l.accounts[key]; !ok || got != value {
				t.Fatal("active account bucket changed or disappeared")
			}
		}
	})
}

func TestExistingBucketsRemainUsableAtCapacity(t *testing.T) {
	t.Run("account map full", func(t *testing.T) {
		l := newTestLimiter(t)
		account := "existing-account"
		accountKey := l.hashAccount(account)
		l.accounts[accountKey] = bucket{started: testNow, count: 1}
		for i := 0; len(l.accounts) < MaxAccountBuckets; i++ {
			key := l.hashAccount(fmt.Sprintf("filler-%d", i))
			l.accounts[key] = bucket{started: testNow, count: 1}
		}
		ip := netip.MustParseAddr("192.0.2.1")
		l.ips[ip] = bucket{started: testNow, count: 2}
		if err := l.Allow(account, ip.String(), testNow); err != nil {
			t.Fatalf("existing buckets rejected at capacity: %v", err)
		}
		if got := l.accounts[accountKey].count; got != 2 {
			t.Fatalf("account count=%d, want 2", got)
		}
		if got := l.ips[ip].count; got != 3 {
			t.Fatalf("IP count=%d, want 3", got)
		}
	})
	t.Run("IP map full", func(t *testing.T) {
		l := newTestLimiter(t)
		ip := netip.MustParseAddr("192.0.2.1")
		l.ips[ip] = bucket{started: testNow, count: 2}
		for i := 0; len(l.ips) < MaxIPBuckets; i++ {
			addr := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
			l.ips[addr] = bucket{started: testNow, count: 1}
		}
		accountKey := l.hashAccount("existing-account")
		l.accounts[accountKey] = bucket{started: testNow, count: 1}
		if err := l.Allow("existing-account", ip.String(), testNow); err != nil {
			t.Fatalf("existing buckets rejected at capacity: %v", err)
		}
		if got := l.accounts[accountKey].count; got != 2 {
			t.Fatalf("account count=%d, want 2", got)
		}
		if got := l.ips[ip].count; got != 3 {
			t.Fatalf("IP count=%d, want 3", got)
		}
	})
}

func TestActiveEntryIsNotEvicted(t *testing.T) {
	l := newTestLimiter(t)
	for i := 0; i < MaxIPBuckets; i++ {
		l.ips[netip.AddrFrom4([4]byte{10, byte(i >> 8), byte(i), 1})] = bucket{started: testNow, count: 1}
	}
	if err := l.Allow("acct", "192.0.2.1", testNow); !errors.Is(err, ErrCapacityFull) {
		t.Fatalf("got %v", err)
	}
	if len(l.ips) != MaxIPBuckets {
		t.Fatal("active IP entry evicted")
	}
	if _, ok := l.ips[netip.MustParseAddr("10.0.0.1")]; !ok {
		t.Fatal("active entry missing")
	}
}

func TestInvalidInputsDoNotMutateState(t *testing.T) {
	tests := []struct {
		account, ip string
		now         time.Time
	}{
		{"", "192.0.2.1", testNow}, {"  \t", "192.0.2.1", testNow}, {"acct", "not-an-ip", testNow}, {"acct", "192.0.2.1", time.Time{}},
	}
	for _, tc := range tests {
		l := newTestLimiter(t)
		if err := l.Allow(tc.account, tc.ip, tc.now); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("got %v", err)
		}
		if len(l.accounts) != 0 || len(l.ips) != 0 {
			t.Fatal("invalid input mutated state")
		}
	}
}

func TestErrorsDoNotContainRawIdentifiers(t *testing.T) {
	l := newTestLimiter(t)
	account, ip := "private@example.test", "not an ip"
	err := l.Allow(account, ip, testNow)
	if strings.Contains(err.Error(), account) || strings.Contains(err.Error(), ip) {
		t.Fatalf("error leaked input: %v", err)
	}
}

func TestConcurrentRequestsCannotExceedQuota(t *testing.T) {
	l := newTestLimiter(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	allowed := 0
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := l.Allow("acct", "192.0.2.1", testNow); err == nil {
				mu.Lock()
				allowed++
				mu.Unlock()
			} else if !errors.Is(err, ErrRateLimited) {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if allowed != AccountLimit {
		t.Fatalf("allowed=%d, want %d", allowed, AccountLimit)
	}
	if l.accounts[l.hashAccount("acct")].count != AccountLimit || l.ips[netip.MustParseAddr("192.0.2.1")].count != AccountLimit {
		t.Fatal("counter mismatch")
	}
}
