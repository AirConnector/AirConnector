package auth

import (
	"strings"
	"sync"
	"time"
)

const (
	// DefaultMaxLoginAttempts is the number of consecutive failures that
	// triggers an account login cooldown.
	DefaultMaxLoginAttempts = 3
	// DefaultLoginLockDuration is the cooldown period after the threshold.
	DefaultLoginLockDuration = 10 * time.Minute
	// DefaultIPMaxLoginAttempts allows a shared NAT to recover from a few
	// individual typos while still throttling distributed username attacks.
	DefaultIPMaxLoginAttempts = 10

	defaultAttemptWindow = 10 * time.Minute
	defaultMaxEntries    = 10_000
)

type loginAttempt struct {
	failures    int
	lockedUntil time.Time
	lastAttempt time.Time
}

// LoginLimiter tracks failed login attempts by username. All state is held in
// memory only and is intentionally reset when the process restarts.
type LoginLimiter struct {
	mu sync.Mutex

	attempts      map[string]*loginAttempt
	maxAttempts   int
	ipMaxAttempts int
	lockDuration  time.Duration
	attemptWindow time.Duration
	maxEntries    int
	now           func() time.Time
}

func NewLoginLimiter() *LoginLimiter {
	return newLoginLimiter(
		DefaultMaxLoginAttempts,
		DefaultIPMaxLoginAttempts,
		DefaultLoginLockDuration,
		defaultAttemptWindow,
		defaultMaxEntries,
		time.Now,
	)
}

func newLoginLimiter(
	maxAttempts int,
	ipMaxAttempts int,
	lockDuration time.Duration,
	attemptWindow time.Duration,
	maxEntries int,
	now func() time.Time,
) *LoginLimiter {
	return &LoginLimiter{
		attempts:      make(map[string]*loginAttempt),
		maxAttempts:   maxAttempts,
		ipMaxAttempts: ipMaxAttempts,
		lockDuration:  lockDuration,
		attemptWindow: attemptWindow,
		maxEntries:    maxEntries,
		now:           now,
	}
}

func usernameKey(username string) string {
	return "user:" + strings.TrimSpace(username)
}

func clientIPKey(clientIP string) string {
	ip := strings.TrimSpace(clientIP)
	if ip == "" {
		return ""
	}
	return "ip:" + ip
}

// Check reports whether the username or client IP is currently in cooldown. It
// does not consume an attempt. Both scopes are checked because the limiter
// protects individual accounts and source networks.
func (l *LoginLimiter) Check(username, clientIP string) (bool, time.Duration) {
	keys := []string{usernameKey(username), clientIPKey(clientIP)}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	var maxRetry time.Duration
	locked := false
	for _, key := range keys {
		if key == "" {
			continue
		}
		entry, ok := l.attempts[key]
		if !ok {
			continue
		}
		if entry.lockedUntil.After(now) {
			locked = true
			remaining := entry.lockedUntil.Sub(now)
			if remaining > maxRetry {
				maxRetry = remaining
			}
			continue
		}
		if !entry.lockedUntil.IsZero() || now.Sub(entry.lastAttempt) >= l.attemptWindow {
			delete(l.attempts, key)
		}
	}
	return locked, maxRetry
}

// RecordFailure increments both the username and client-IP failure buckets and
// starts a cooldown when either threshold is reached. remaining is the lower
// number of attempts left in either bucket; it is zero when just locked.
func (l *LoginLimiter) RecordFailure(username, clientIP string) (locked bool, retryAfter time.Duration, remaining int) {
	keys := []string{usernameKey(username), clientIPKey(clientIP)}
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	remaining = l.maxAttempts
	locked = false
	for _, key := range keys {
		if key == "" {
			continue
		}
		keyLocked, keyRetry, left := l.recordFailureForKeyLocked(key, now, l.maxAttemptsForKey(key))
		if keyLocked {
			locked = true
			if keyRetry > retryAfter {
				retryAfter = keyRetry
			}
			continue
		}
		if !keyLocked && left < remaining {
			remaining = left
		}
	}
	if locked {
		return true, retryAfter, 0
	}
	return false, 0, remaining
}

func (l *LoginLimiter) maxAttemptsForKey(key string) int {
	if strings.HasPrefix(key, "ip:") {
		return l.ipMaxAttempts
	}
	return l.maxAttempts
}

func (l *LoginLimiter) recordFailureForKeyLocked(key string, now time.Time, maxAttempts int) (bool, time.Duration, int) {
	entry, exists := l.attempts[key]
	if !exists {
		l.evictIfNeededLocked(now)
		entry = &loginAttempt{}
		l.attempts[key] = entry
	} else if !entry.lockedUntil.IsZero() {
		if entry.lockedUntil.After(now) {
			return true, entry.lockedUntil.Sub(now), 0
		}
		entry.failures = 0
		entry.lockedUntil = time.Time{}
	}

	if now.Sub(entry.lastAttempt) >= l.attemptWindow {
		entry.failures = 0
	}
	entry.failures++
	entry.lastAttempt = now
	if entry.failures >= maxAttempts {
		entry.lockedUntil = now.Add(l.lockDuration)
		return true, l.lockDuration, 0
	}
	return false, 0, maxAttempts - entry.failures
}

// Reset clears both buckets after a successful login.
func (l *LoginLimiter) Reset(username, clientIP string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range []string{usernameKey(username), clientIPKey(clientIP)} {
		if key != "" {
			delete(l.attempts, key)
		}
	}
}

// evictIfNeededLocked bounds memory when attackers submit many random
// usernames. Expired entries are removed first; otherwise the least recently
// active entry is evicted.
func (l *LoginLimiter) evictIfNeededLocked(now time.Time) {
	if len(l.attempts) < l.maxEntries {
		return
	}

	var oldestKey string
	var oldestTime time.Time
	for key, entry := range l.attempts {
		if !entry.lockedUntil.IsZero() && !entry.lockedUntil.After(now) {
			delete(l.attempts, key)
			continue
		}
		if now.Sub(entry.lastAttempt) >= l.attemptWindow {
			delete(l.attempts, key)
			continue
		}
		if oldestKey == "" || entry.lastAttempt.Before(oldestTime) {
			oldestKey = key
			oldestTime = entry.lastAttempt
		}
	}

	if len(l.attempts) >= l.maxEntries && oldestKey != "" {
		delete(l.attempts, oldestKey)
	}
}
