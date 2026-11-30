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
	lockDuration  time.Duration
	attemptWindow time.Duration
	maxEntries    int
	now           func() time.Time
}

func NewLoginLimiter() *LoginLimiter {
	return newLoginLimiter(
		DefaultMaxLoginAttempts,
		DefaultLoginLockDuration,
		defaultAttemptWindow,
		defaultMaxEntries,
		time.Now,
	)
}

func newLoginLimiter(
	maxAttempts int,
	lockDuration time.Duration,
	attemptWindow time.Duration,
	maxEntries int,
	now func() time.Time,
) *LoginLimiter {
	return &LoginLimiter{
		attempts:      make(map[string]*loginAttempt),
		maxAttempts:   maxAttempts,
		lockDuration:  lockDuration,
		attemptWindow: attemptWindow,
		maxEntries:    maxEntries,
		now:           now,
	}
}

func loginKey(username string) string {
	return strings.TrimSpace(username)
}

// Check reports whether the username is currently in cooldown and, if so, the
// remaining duration. It does not consume an attempt.
func (l *LoginLimiter) Check(username string) (bool, time.Duration) {
	key := loginKey(username)
	if key == "" {
		return false, 0
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	entry, ok := l.attempts[key]
	if !ok {
		return false, 0
	}
	if entry.lockedUntil.After(now) {
		return true, entry.lockedUntil.Sub(now)
	}
	if !entry.lockedUntil.IsZero() || now.Sub(entry.lastAttempt) >= l.attemptWindow {
		delete(l.attempts, key)
	}
	return false, 0
}

// RecordFailure increments the failure count and starts the cooldown when the
// threshold is reached. remaining is the number of attempts left before the
// cooldown; it is zero when the account has just been locked.
func (l *LoginLimiter) RecordFailure(username string) (locked bool, retryAfter time.Duration, remaining int) {
	key := loginKey(username)
	if key == "" {
		return false, 0, l.maxAttempts
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	entry, exists := l.attempts[key]
	if !exists {
		l.evictIfNeededLocked(now)
		entry = &loginAttempt{}
		l.attempts[key] = entry
	} else if !entry.lockedUntil.IsZero() {
		if entry.lockedUntil.After(now) {
			return true, entry.lockedUntil.Sub(now), 0
		}
		// A cooldown elapsed; begin a clean window after it.
		entry.failures = 0
		entry.lockedUntil = time.Time{}
	}

	if now.Sub(entry.lastAttempt) >= l.attemptWindow {
		entry.failures = 0
	}

	entry.failures++
	entry.lastAttempt = now
	if entry.failures >= l.maxAttempts {
		entry.lockedUntil = now.Add(l.lockDuration)
		return true, l.lockDuration, 0
	}
	return false, 0, l.maxAttempts - entry.failures
}

// Reset clears the state for a successful login.
func (l *LoginLimiter) Reset(username string) {
	key := loginKey(username)
	if key == "" {
		return
	}
	l.mu.Lock()
	delete(l.attempts, key)
	l.mu.Unlock()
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
