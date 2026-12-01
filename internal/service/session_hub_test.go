package service

import (
	"bytes"
	"strings"
	"testing"
)

func TestOffsetRingBufferOffsetsAndTruncation(t *testing.T) {
	buffer := NewOffsetRingBuffer(10)
	if end := buffer.Write([]byte("abcdef")); end != 6 {
		t.Fatalf("end offset = %d, want 6", end)
	}
	data, end, truncated := buffer.ReadSince(0)
	if string(data) != "abcdef" || end != 6 || truncated {
		t.Fatalf("unexpected first read: %q end=%d truncated=%v", data, end, truncated)
	}
	data, end, truncated = buffer.ReadSince(2)
	if string(data) != "cdef" || end != 6 || truncated {
		t.Fatalf("unexpected delta read: %q end=%d truncated=%v", data, end, truncated)
	}
	if end := buffer.Write([]byte("ghijkl")); end != 12 {
		t.Fatalf("end offset = %d, want 12", end)
	}
	data, end, truncated = buffer.ReadSince(2)
	if string(data) != "cdefghijkl" || end != 12 || truncated {
		t.Fatalf("unexpected wrapped read: %q end=%d truncated=%v", data, end, truncated)
	}
	if _, _, truncated = buffer.ReadSince(1); !truncated {
		t.Fatal("expected old offset to require a snapshot")
	}
	full, end, truncated := buffer.ReadSince(1)
	if string(full) != "cdefghijkl" || end != 12 || !truncated {
		t.Fatalf("unexpected snapshot: %q end=%d truncated=%v", full, end, truncated)
	}
	if base, current := buffer.Offsets(); base != 2 || current != 12 {
		t.Fatalf("unexpected offsets base=%d current=%d", base, current)
	}
}

func TestOffsetRingBufferFutureOffsetTruncates(t *testing.T) {
	buffer := NewOffsetRingBuffer(8)
	buffer.Write([]byte("hello"))
	data, end, truncated := buffer.ReadSince(99)
	if !truncated || end != 5 || string(data) != "hello" {
		t.Fatalf("unexpected future-offset read: %q end=%d truncated=%v", data, end, truncated)
	}
}

func TestOffsetRingBufferLargeWriteKeepsTail(t *testing.T) {
	buffer := NewOffsetRingBuffer(5)
	if end := buffer.Write([]byte("0123456789")); end != 10 {
		t.Fatalf("end = %d", end)
	}
	data, end, truncated := buffer.ReadSince(0)
	if !truncated || end != 10 || string(data) != "56789" {
		t.Fatalf("unexpected read: %q end=%d truncated=%v", data, end, truncated)
	}
	if base, _ := buffer.Offsets(); base != 5 {
		t.Fatalf("base = %d, want 5", base)
	}
}

func TestOffsetRingBufferRoundTripAllBoundaries(t *testing.T) {
	buffer := NewOffsetRingBuffer(7)
	var expected bytes.Buffer
	for _, chunk := range []string{"ab", "cd", "efg", "h", "ij", "klm"} {
		buffer.Write([]byte(chunk))
		expected.WriteString(chunk)
		want := expected.String()
		if len(want) > 7 {
			want = want[len(want)-7:]
		}
		data, _, truncated := buffer.ReadSince(0)
		if !truncated && len(expected.String()) > 7 {
			t.Fatal("expected truncation after overflow")
		}
		if truncated && string(data) != want {
			t.Fatalf("after %q got %q want %q", chunk, data, want)
		}
	}
}

func TestSessionIDAndShortID(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 32; i++ {
		id, err := newSessionID()
		if err != nil {
			t.Fatal(err)
		}
		if len(id) != 36 || strings.Count(id, "-") != 4 || id[14] != '4' {
			t.Fatalf("not a v4 UUID: %q", id)
		}
		short := shortIDFor(id)
		if len(short) != 8 || strings.Contains(short, "-") {
			t.Fatalf("bad short id %q from %q", short, id)
		}
		if seen[id] {
			t.Fatalf("duplicate session id %q", id)
		}
		seen[id] = true
	}
}

func TestMultiplexerCommands(t *testing.T) {
	tmux := tmuxLaunchCommand("ac_deadbeef")
	for _, part := range []string{
		"tmux -L airconn",
		"-f /dev/null",
		"new-session -A -s 'ac_deadbeef'",
		"set-option -g status off",
		"set-option -g mouse off",
		"set-option -g history-limit 10000",
	} {
		if !strings.Contains(tmux, part) {
			t.Fatalf("tmux command missing %q: %s", part, tmux)
		}
	}
	if got := screenLaunchCommand("ac_deadbeef"); got != "screen -D -R 'ac_deadbeef'" {
		t.Fatalf("unexpected screen command: %s", got)
	}
	if !TmuxSessionNamePattern.MatchString("ac_deadbeef") {
		t.Fatal("valid tmux name rejected")
	}
	for _, name := range []string{"deadbeef", "ac_XYZ", "ac_1234", "ac_deadbeef;nc"} {
		if TmuxSessionNamePattern.MatchString(name) {
			t.Fatalf("invalid tmux name accepted: %s", name)
		}
	}
}

func TestOffsetRingBufferEmptyWriteIsRaceFree(t *testing.T) {
	buffer := NewOffsetRingBuffer(64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 10_000; i++ {
			buffer.Write([]byte("payload"))
		}
	}()
	for i := 0; i < 10_000; i++ {
		buffer.Write(nil)
	}
	<-done
}
