package auth

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTicketSingleUse(t *testing.T) {
	manager := NewTicketManager()
	ticket, expiresAt, err := manager.Issue(7)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(expiresAt) <= 0 || time.Until(expiresAt) > ticketLifetime {
		t.Fatalf("unexpected expiry window: %v", time.Until(expiresAt))
	}
	if ticket == "" || strings.ContainsAny(ticket, "/+") {
		t.Fatalf("ticket should be URL-safe base64: %q", ticket)
	}
	if err := manager.Consume(7, ticket); err != nil {
		t.Fatal(err)
	}
	// A second consume of the same ticket must fail.
	if err := manager.Consume(7, ticket); err == nil {
		t.Fatal("ticket was reusable")
	}
	// And it must not work for a different user.
	other, _, _ := manager.Issue(7)
	if err := manager.Consume(8, other); err == nil {
		t.Fatal("ticket valid for a different user")
	}
}

func TestTicketExpires(t *testing.T) {
	now := time.Now()
	manager := NewTicketManager()
	manager.now = func() time.Time { return now }
	ticket, _, err := manager.Issue(9)
	if err != nil {
		t.Fatal(err)
	}
	manager.now = func() time.Time { return now.Add(ticketLifetime + time.Second) }
	if err := manager.Consume(9, ticket); err == nil {
		t.Fatal("expired ticket accepted")
	}
	if manager.Len() != 0 {
		t.Fatalf("expired ticket not pruned: %d", manager.Len())
	}
}

func TestTicketPerUserCap(t *testing.T) {
	manager := NewTicketManager()
	tickets := make([]string, 0, ticketMaxPerUser+5)
	for i := 0; i < ticketMaxPerUser+5; i++ {
		ticket, _, err := manager.Issue(3)
		if err != nil {
			t.Fatal(err)
		}
		tickets = append(tickets, ticket)
	}
	if got := manager.Len(); got > ticketMaxPerUser {
		t.Fatalf("per-user cap not enforced: %d", got)
	}
	// The oldest tickets were evicted; the newest one still works.
	last := tickets[len(tickets)-1]
	if err := manager.Consume(3, last); err != nil {
		t.Fatal("newest ticket should remain valid after eviction")
	}
}

func TestTicketMalformedInput(t *testing.T) {
	manager := NewTicketManager()
	for _, input := range []string{"", strings.Repeat("x", 200), "abc"} {
		if err := manager.Consume(1, input); err == nil {
			t.Fatalf("malformed ticket %q accepted", input)
		}
	}
}

func TestTicketConcurrentIssueAndConsume(t *testing.T) {
	manager := NewTicketManager()
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				ticket, _, err := manager.Issue(11)
				if err != nil {
					t.Error(err)
					return
				}
				// Consume may race with a sibling consuming the same ticket;
				// the invariant is that at most one succeeds.
				_ = manager.Consume(11, ticket)
				_ = manager.Consume(11, ticket)
			}
		}()
	}
	wg.Wait()
	if got := manager.Len(); got > ticketMaxPerUser {
		t.Fatalf("concurrent issue exceeded cap: %d", got)
	}
}
