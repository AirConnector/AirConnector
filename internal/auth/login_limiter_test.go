package auth

import (
	"testing"
	"time"
)

func TestLoginLimiterLocksAfterThreeFailures(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	limiter := newLoginLimiter(3, 3, 10*time.Minute, 10*time.Minute, 100, func() time.Time { return now })

	for _, test := range []struct {
		attempt       int
		wantRemaining int
	}{
		{1, 2},
		{2, 1},
	} {
		locked, _, remaining := limiter.RecordFailure("alice", "")
		if locked {
			t.Fatalf("attempt %d should not be locked", test.attempt)
		}
		if remaining != test.wantRemaining {
			t.Fatalf("attempt %d: remaining=%d, want %d", test.attempt, remaining, test.wantRemaining)
		}
	}

	locked, retryAfter, remaining := limiter.RecordFailure("alice", "")
	if !locked {
		t.Fatal("third attempt should lock the account")
	}
	if remaining != 0 {
		t.Fatalf("locked attempt should have no remaining attempts, got %d", remaining)
	}
	if retryAfter != 10*time.Minute {
		t.Fatalf("retryAfter=%s, want 10m", retryAfter)
	}

	locked, retryAfter = limiter.Check("alice", "")
	if !locked || retryAfter != 10*time.Minute {
		t.Fatalf("expected alice to be locked for 10m, got locked=%v retryAfter=%s", locked, retryAfter)
	}

	// Another username is unaffected.
	if locked, _ := limiter.Check("bob", ""); locked {
		t.Fatal("unrelated username should not be locked")
	}

	now = now.Add(9 * time.Minute)
	locked, retryAfter = limiter.Check("alice", "")
	if !locked || retryAfter != time.Minute {
		t.Fatalf("expected 1m remaining, got locked=%v retryAfter=%s", locked, retryAfter)
	}

	now = now.Add(time.Minute)
	if locked, _ := limiter.Check("alice", ""); locked {
		t.Fatal("cooldown should expire after ten minutes")
	}
}

func TestLoginLimiterSuccessResetsFailures(t *testing.T) {
	now := time.Now()
	limiter := newLoginLimiter(3, 3, 10*time.Minute, 10*time.Minute, 100, func() time.Time { return now })

	limiter.RecordFailure("alice", "")
	limiter.RecordFailure("alice", "")
	limiter.Reset("alice", "")

	locked, _, remaining := limiter.RecordFailure("alice", "")
	if locked || remaining != 2 {
		t.Fatalf("expected a fresh failure window, got locked=%v remaining=%d", locked, remaining)
	}
}

func TestLoginLimiterAttemptWindowExpires(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	limiter := newLoginLimiter(3, 3, 10*time.Minute, 10*time.Minute, 100, func() time.Time { return now })

	limiter.RecordFailure("alice", "")
	now = now.Add(11 * time.Minute)
	locked, _, remaining := limiter.RecordFailure("alice", "")
	if locked || remaining != 2 {
		t.Fatalf("stale failures should reset, got locked=%v remaining=%d", locked, remaining)
	}
}

func TestLoginLimiterCooldownDoesNotExtend(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	limiter := newLoginLimiter(3, 3, 10*time.Minute, 10*time.Minute, 100, func() time.Time { return now })

	limiter.RecordFailure("alice", "")
	limiter.RecordFailure("alice", "")
	locked, _, _ := limiter.RecordFailure("alice", "")
	if !locked {
		t.Fatal("expected lock")
	}

	now = now.Add(time.Minute)
	locked, retryAfter, _ := limiter.RecordFailure("alice", "")
	if !locked || retryAfter != 9*time.Minute {
		t.Fatalf("cooldown should not be extended, got locked=%v retryAfter=%s", locked, retryAfter)
	}
}

func TestLoginLimiterBoundsMemoryForRandomUsernames(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	limiter := newLoginLimiter(3, 3, 10*time.Minute, 10*time.Minute, 2, func() time.Time { return now })

	for _, username := range []string{"a", "b", "c", "d"} {
		limiter.RecordFailure(username, "")
		now = now.Add(time.Second)
	}
	if len(limiter.attempts) > 2 {
		t.Fatalf("limiter tracked %d entries, want at most 2", len(limiter.attempts))
	}
}

func TestLoginLimiterLocksClientIPAcrossUsernames(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	limiter := newLoginLimiter(3, 3, 10*time.Minute, 10*time.Minute, 100, func() time.Time { return now })
	clientIP := "203.0.113.42"

	limiter.RecordFailure("alice", clientIP)
	limiter.RecordFailure("bob", clientIP)
	if locked, _ := limiter.Check("charlie", clientIP); locked {
		t.Fatal("IP should not be locked after two failures")
	}
	locked, _, _ := limiter.RecordFailure("charlie", clientIP)
	if !locked {
		t.Fatal("third failure from the same IP should lock the IP bucket")
	}
	if locked, _ := limiter.Check("dave", clientIP); !locked {
		t.Fatal("other usernames from the locked IP should be blocked")
	}
	if locked, _ := limiter.Check("dave", "198.51.100.7"); locked {
		t.Fatal("a different source IP should remain usable")
	}
}

func TestLoginLimiterEmptyIPOnlyTracksUsername(t *testing.T) {
	now := time.Now()
	limiter := newLoginLimiter(3, 3, 10*time.Minute, 10*time.Minute, 100, func() time.Time { return now })
	limiter.RecordFailure("alice", "")
	limiter.RecordFailure("bob", "")
	if locked, _, _ := limiter.RecordFailure("alice", ""); locked {
		t.Fatal("username lock should occur only on the third alice failure")
	}
}
