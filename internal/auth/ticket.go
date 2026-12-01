package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

const (
	// ticketLifetime is deliberately short: a ticket only bridges the gap
	// between an authenticated POST and the follow-up WebSocket/download
	// request that cannot carry an Authorization header.
	ticketLifetime = 2 * time.Minute
	// ticketMaxPerUser bounds memory usage for the in-memory ticket store.
	ticketMaxPerUser = 64
)

var ErrTicketInvalid = errors.New("一次性凭据无效或已使用")

type ticketEntry struct {
	hash      [32]byte
	expiresAt time.Time
}

// TicketManager issues and consumes single-use, short-lived tickets that are
// exchanged for WebSocket/download access. Tickets are random 192-bit values;
// only their SHA-256 hashes are kept in memory. A ticket is consumed exactly
// once and vanishes with the process, so a leaked URL (browser history,
// proxy logs) grants at most nothing after first use — and at most 2 minutes
// if leaked before use.
type TicketManager struct {
	mu      sync.Mutex
	perUser map[int64][]ticketEntry
	now     func() time.Time
}

func NewTicketManager() *TicketManager {
	return &TicketManager{perUser: make(map[int64][]ticketEntry), now: time.Now}
}

// Issue creates a fresh ticket bound to one user. The plaintext ticket is
// returned once and never stored.
func (m *TicketManager) Issue(userID int64) (string, time.Time, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	ticket := base64.RawURLEncoding.EncodeToString(raw)
	expiresAt := m.now().Add(ticketLifetime)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(userID)
	entries := m.perUser[userID]
	if len(entries) >= ticketMaxPerUser {
		// Drop the oldest ticket when the per-user cap is reached; the client
		// can always request a replacement.
		entries = entries[1:]
	}
	m.perUser[userID] = append(entries, ticketEntry{
		hash:      sha256.Sum256([]byte(ticket)),
		expiresAt: expiresAt,
	})
	return ticket, expiresAt, nil
}

// Consume validates and burns a ticket. It only succeeds once, and only for
// the user the ticket was issued to.
func (m *TicketManager) Consume(userID int64, ticket string) error {
	if len(ticket) == 0 || len(ticket) > 128 {
		return ErrTicketInvalid
	}
	digest := sha256.Sum256([]byte(ticket))

	m.mu.Lock()
	defer m.mu.Unlock()
	entries := m.perUser[userID]
	now := m.now()
	for i, entry := range entries {
		if now.After(entry.expiresAt) {
			continue
		}
		if subtle.ConstantTimeCompare(entry.hash[:], digest[:]) == 1 {
			m.perUser[userID] = append(entries[:i], entries[i+1:]...)
			return nil
		}
	}
	m.pruneLocked(userID)
	return ErrTicketInvalid
}

func (m *TicketManager) pruneLocked(userID int64) {
	entries := m.perUser[userID]
	now := m.now()
	live := entries[:0]
	for _, entry := range entries {
		if now.Before(entry.expiresAt) {
			live = append(live, entry)
		}
	}
	if len(live) == 0 {
		delete(m.perUser, userID)
	} else {
		m.perUser[userID] = live
	}
}

// Len reports the number of outstanding tickets (for tests/monitoring).
func (m *TicketManager) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, entries := range m.perUser {
		count += len(entries)
	}
	return count
}
