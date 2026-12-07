// Package ratelimit provides a bounded, in-memory login attempt limiter.
// Its state is lost when the process restarts, so it is intended for one
// application instance and is not suitable for coordinated multi-instance use.
// Fixed windows can permit bursts around a window boundary.
package ratelimit

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	Window            = 15 * time.Minute
	AccountLimit      = 5
	IPLimit           = 20
	MaxAccountIDBytes = 254
	MaxAccountBuckets = 10_000
	MaxIPBuckets      = 10_000
)

var (
	ErrInvalidInput = errors.New("rate limiter: invalid input")
	ErrRateLimited  = errors.New("rate limiter: rate limit exceeded")
	ErrCapacityFull = errors.New("rate limiter: capacity temporarily full")
)

type bucket struct {
	started time.Time
	count   int
}

// Limiter atomically evaluates account and IP limits under one mutex.
type Limiter struct {
	mu       sync.Mutex
	key      [32]byte
	accounts map[string]bucket
	ips      map[netip.Addr]bucket
}

// New creates a limiter with a cryptographically random, process-specific HMAC key.
func New() (*Limiter, error) {
	l := &Limiter{accounts: make(map[string]bucket), ips: make(map[netip.Addr]bucket)}
	if _, err := rand.Read(l.key[:]); err != nil {
		return nil, errors.New("rate limiter: unable to initialize")
	}
	return l, nil
}

// Allow records one login attempt if both account and IP buckets have capacity.
// accountID must be canonicalized by the caller before it is passed here.
// NEXORA email identifiers must use the shared canonicalizer in
// internal/identity/email; this package does not canonicalize email addresses.
// TrimSpace is applied as additional input protection, not as a substitute for
// canonicalization. The trimmed identifier must be at most 254 bytes and is
// HMAC-SHA256 hashed before storage. ip must be the caller-verified client
// address; this package does not inspect forwarding headers. now must be
// non-zero, which makes decisions deterministic for callers and tests.
func (l *Limiter) Allow(accountID, ip string, now time.Time) error {
	accountID = strings.TrimSpace(accountID)
	if l == nil || now.IsZero() || accountID == "" || len(accountID) > MaxAccountIDBytes {
		return ErrInvalidInput
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil || !addr.IsValid() {
		return ErrInvalidInput
	}
	addr = addr.Unmap()
	hashedAccount := l.hashAccount(accountID)

	l.mu.Lock()
	defer l.mu.Unlock()
	// Remove expired entries before capacity checks. Active entries are never evicted.
	for key, b := range l.accounts {
		if !now.Before(b.started.Add(Window)) {
			delete(l.accounts, key)
		}
	}
	for key, b := range l.ips {
		if !now.Before(b.started.Add(Window)) {
			delete(l.ips, key)
		}
	}

	ab, accountExists := l.accounts[hashedAccount]
	ib, ipExists := l.ips[addr]
	if (accountExists && ab.count >= AccountLimit) || (ipExists && ib.count >= IPLimit) {
		return ErrRateLimited
	}
	if (!accountExists && len(l.accounts) >= MaxAccountBuckets) || (!ipExists && len(l.ips) >= MaxIPBuckets) {
		return ErrCapacityFull
	}
	if !accountExists {
		ab = bucket{started: now}
	}
	if !ipExists {
		ib = bucket{started: now}
	}
	ab.count++
	ib.count++
	l.accounts[hashedAccount] = ab
	l.ips[addr] = ib
	return nil
}

func (l *Limiter) hashAccount(accountID string) string {
	mac := hmac.New(sha256.New, l.key[:])
	_, _ = mac.Write([]byte(accountID))
	return hex.EncodeToString(mac.Sum(nil))
}
