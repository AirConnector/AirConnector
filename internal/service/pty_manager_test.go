package service

import (
	"bytes"
	"strings"
	"testing"
)

func TestRingBufferKeepsLatestBytesInOrder(t *testing.T) {
	buffer := NewRingBuffer(10)
	buffer.Write([]byte("abcdef"))
	if got := string(buffer.Snapshot()); got != "abcdef" {
		t.Fatalf("got %q", got)
	}
	buffer.Write([]byte("ghijkl"))
	if got := string(buffer.Snapshot()); got != "cdefghijkl" {
		t.Fatalf("wrapped snapshot got %q", got)
	}
	buffer.Write([]byte("0123456789ABCDEF"))
	if got := string(buffer.Snapshot()); got != "6789ABCDEF" {
		t.Fatalf("large write got %q", got)
	}
	if buffer.Len() != 10 {
		t.Fatalf("unexpected length %d", buffer.Len())
	}
}

func TestRingBufferRoundTripAllBoundaries(t *testing.T) {
	buffer := NewRingBuffer(7)
	var expected bytes.Buffer
	for _, chunk := range []string{"ab", "cd", "efg", "h", "ij", "klm"} {
		buffer.Write([]byte(chunk))
		expected.WriteString(chunk)
		want := expected.String()
		if len(want) > 7 {
			want = want[len(want)-7:]
		}
		if got := string(buffer.Snapshot()); got != want {
			t.Fatalf("after %q got %q want %q", chunk, got, want)
		}
	}
}

func TestPTYSessionIDIsUUID(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 32; i++ {
		id, err := newPTYSessionID()
		if err != nil {
			t.Fatal(err)
		}
		if len(id) != 36 || strings.Count(id, "-") != 4 || id[14] != '4' {
			t.Fatalf("not a v4 UUID: %q", id)
		}
		if seen[id] {
			t.Fatalf("duplicate session id %q", id)
		}
		seen[id] = true
	}
}
