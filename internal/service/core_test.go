package service

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"airconnector/internal/model"
)

type captureSink struct {
	mu       sync.Mutex
	output   bytes.Buffer
	controls []map[string]any
	closed   bool
	status   int
	reason   string
}

func (s *captureSink) WriteOutput(data []byte, _ uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.output.Write(data)
	return nil
}

func (s *captureSink) WriteControl(value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	converted, _ := value.(map[string]any)
	s.controls = append(s.controls, converted)
	return nil
}

func (s *captureSink) Close(status int, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.status = status
	s.reason = reason
}

func (s *captureSink) controlTypes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]string, 0, len(s.controls))
	for _, control := range s.controls {
		result = append(result, fmt.Sprint(control["type"]))
	}
	return result
}

func TestOffsetRingBufferConcurrentReadWrite(t *testing.T) {
	buffer := NewOffsetRingBuffer(128)
	var wg sync.WaitGroup
	for writer := 0; writer < 8; writer++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				buffer.Write([]byte(fmt.Sprintf("%d:%d,", id, i)))
				buffer.Write(nil)
			}
		}(writer)
	}
	for reader := 0; reader < 8; reader++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				_, _, _ = buffer.ReadSince(uint64(i))
				_, _ = buffer.Offsets()
				_ = buffer.Len()
			}
		}()
	}
	wg.Wait()
	base, current := buffer.Offsets()
	if current < base || current == 0 {
		t.Fatalf("invalid final offsets base=%d current=%d", base, current)
	}
	if buffer.Len() > 128 {
		t.Fatalf("ring exceeded capacity: %d", buffer.Len())
	}
}

func TestOffsetRingBufferExactBoundaries(t *testing.T) {
	buffer := NewOffsetRingBuffer(8)
	if end := buffer.Write([]byte("12345678")); end != 8 {
		t.Fatalf("end=%d", end)
	}
	data, end, truncated := buffer.ReadSince(8)
	if len(data) != 0 || end != 8 || truncated {
		t.Fatalf("read at current offset: %q end=%d truncated=%v", data, end, truncated)
	}
	data, end, truncated = buffer.ReadSince(9)
	if !truncated || end != 8 || string(data) != "12345678" {
		t.Fatalf("future offset should snapshot: %q end=%d truncated=%v", data, end, truncated)
	}
	if _, end, truncated = buffer.ReadSince(0); truncated || end != 8 {
		t.Fatalf("base offset must remain readable: end=%d truncated=%v", end, truncated)
	}
	buffer.Write([]byte("9"))
	if _, _, truncated = buffer.ReadSince(0); !truncated {
		t.Fatal("expired offset must report truncation")
	}
}

func TestAttachReplaysOnlyUnseenBytes(t *testing.T) {
	buffer := NewOffsetRingBuffer(128)
	buffer.Write([]byte("abcdef"))

	sessionCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := &ManagedSession{
		ID: "s-1", UserID: 1, HostID: 2, Mode: SessionModeRaw,
		buffer: buffer, ctx: sessionCtx, cancel: cancel,
		wsState: WSStateDetached, sshState: SSHStateConnected,
		hub: &SessionHub{grace: time.Second},
	}

	sink := &captureSink{}
	if err := session.Attach(sink, 3, 100, 30); err != nil {
		t.Fatal(err)
	}
	if got := sink.output.String(); got != "def" {
		t.Fatalf("unexpected delta replay %q", got)
	}
	for _, kind := range sink.controlTypes() {
		if kind == "buffer_reset" {
			t.Fatal("non-truncated replay must not reset the client buffer")
		}
	}

	// Push the original offset out of the ring, then attach again.
	buffer.Write([]byte(strings.Repeat("x", 200)))
	second := &captureSink{}
	if err := session.Attach(second, 0, 100, 30); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(second.controlTypes(), ","), "buffer_reset") {
		t.Fatalf("truncated replay did not emit buffer_reset: %v", second.controlTypes())
	}
	if got := second.output.String(); !strings.HasSuffix(got, "x") || len(got) != 128 {
		t.Fatalf("snapshot length=%d tail=%q", len(got), got[len(got)-10:])
	}
}

func TestDetachGraceExpiresAndClosesSession(t *testing.T) {
	sessionCtx, cancel := context.WithCancel(context.Background())
	hub := &SessionHub{grace: 40 * time.Millisecond, sessions: make(map[string]*ManagedSession)}
	session := &ManagedSession{
		ID: "s-2", UserID: 1, HostID: 2, Mode: SessionModeRaw,
		buffer: NewOffsetRingBuffer(32), ctx: sessionCtx, cancel: cancel,
		wsState: WSStateAttached, sshState: SSHStateConnected, hub: hub,
	}
	hub.sessions[session.ID] = session
	sink := &captureSink{}
	if err := session.Attach(sink, 0, 80, 24); err != nil {
		t.Fatal(err)
	}
	session.Detach(sink)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.Len() == 0 {
			if !session.closed {
				t.Fatal("reaped session was not marked closed")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("grace timer did not reap session: len=%d", hub.Len())
}

func TestParseOSReleaseMatrix(t *testing.T) {
	cases := []struct {
		name, raw, wantName, wantVersion string
	}{
		{"ubuntu", "NAME=\"Ubuntu\"\nID=ubuntu\nVERSION_ID=\"22.04\"\nPRETTY_NAME=\"Ubuntu 22.04.4 LTS\"\n", "ubuntu", "22.04"},
		{"debian", "ID=debian\nVERSION_ID=\"12\"\nPRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\n", "debian", "12"},
		{"rocky", "ID=\"rocky\"\nVERSION_ID=\"9.3\"\nPRETTY_NAME=\"Rocky Linux 9.3 (Blue Onyx)\"\n", "rocky", "9.3"},
		{"alpine", "ID=alpine\nVERSION_ID=3.20.3\nPRETTY_NAME=\"Alpine Linux v3.20\"\n", "alpine", "3.20"},
		{"centos7", "CentOS Linux release 7.9.2009 (Core)\n", "centos", "7.9"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			info, err := ParseOSRelease(test.raw)
			if err != nil {
				t.Fatal(err)
			}
			if info.Name != test.wantName || info.Version != test.wantVersion {
				t.Fatalf("got %s %s, want %s %s", info.Name, info.Version, test.wantName, test.wantVersion)
			}
		})
	}
	if _, err := ParseOSRelease("not an os release"); err == nil {
		t.Fatal("expected unparseable content to fail")
	}
}

func TestParseSSHConfigAdvanced(t *testing.T) {
	content := `
# leading comment
Host prod web-prod
    HostName 10.0.0.10
    Port 2222
    User deploy

Host *.internal
    HostName ignored

Host staging
  HostName=staging.example.com
  User="ubuntu"
  Port=2200

Host broken
    Port 99999
`
	hosts := ParseSSHConfig(content)
	if len(hosts) != 3 {
		t.Fatalf("got %d hosts: %+v", len(hosts), hosts)
	}
	if hosts[0].Name != "prod" || hosts[0].Host != "10.0.0.10" || hosts[0].Port != 2222 || hosts[0].Username != "deploy" {
		t.Fatalf("unexpected first host: %+v", hosts[0])
	}
	if hosts[1].Name != "staging" || hosts[1].Host != "staging.example.com" || hosts[1].Port != 2200 || hosts[1].Username != "ubuntu" {
		t.Fatalf("unexpected second host: %+v", hosts[1])
	}
	if hosts[2].Name != "broken" || hosts[2].Port != 22 {
		t.Fatalf("invalid port should fall back to 22: %+v", hosts[2])
	}
}

func TestShellQuotePreventsCommandInjection(t *testing.T) {
	dir := t.TempDir()
	payloads := []string{
		"simple",
		"with space",
		"quote' ; touch " + filepath.Join(dir, "pwn1") + " ; echo '",
		"$(touch " + filepath.Join(dir, "pwn2") + ")",
		"`touch " + filepath.Join(dir, "pwn3") + "`",
		"line\nbreak; touch " + filepath.Join(dir, "pwn4"),
	}
	for index, payload := range payloads {
		command := "printf '%s' " + ShellQuote(payload)
		output, err := exec.Command("sh", "-c", command).Output()
		if err != nil {
			t.Fatalf("payload %d failed: %v", index, err)
		}
		if string(output) != payload {
			t.Fatalf("payload %d roundtrip mismatch: %q", index, output)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("command injection created files: %v", entries)
	}
}

func TestAttachClosesReplacedSink(t *testing.T) {
	buffer := NewOffsetRingBuffer(64)
	buffer.Write([]byte("hello"))

	sessionCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	session := &ManagedSession{
		ID: "s-replace", UserID: 1, HostID: 2, Mode: SessionModeRaw,
		buffer: buffer, ctx: sessionCtx, cancel: cancel,
		wsState: WSStateDetached, sshState: SSHStateConnected,
		hub: &SessionHub{grace: time.Minute},
	}

	first := &captureSink{}
	if err := session.Attach(first, 0, 100, 30); err != nil {
		t.Fatal(err)
	}
	second := &captureSink{}
	if err := session.Attach(second, 0, 100, 30); err != nil {
		t.Fatal(err)
	}
	if !first.closed {
		t.Fatal("superseded sink was not closed on attach replacement")
	}
	if first.status != 1000 {
		t.Fatalf("unexpected close status: %d", first.status)
	}
	if second.closed {
		t.Fatal("the active sink must not be closed")
	}
}

func TestSessionHubCreatePerUserLimit(t *testing.T) {
	hub := &SessionHub{grace: time.Minute, bufferBytes: 256, sessions: make(map[string]*ManagedSession)}
	seed := func(i int) {
		session := &ManagedSession{
			ID: fmt.Sprintf("seed-%d", i), UserID: 7, HostID: 100 + int64(i),
			buffer: NewOffsetRingBuffer(64),
		}
		hub.sessions[session.ID] = session
	}
	for i := 0; i < maxSessionsPerUser; i++ {
		seed(i)
	}
	// The limit is consulted through Create; sessionsPerUser is what gates it.
	if got := hub.sessionsPerUser(7); got != maxSessionsPerUser {
		t.Fatalf("counted %d sessions, want %d", got, maxSessionsPerUser)
	}
	_, err := hub.Create(context.Background(), 7, model.Host{ID: 1, UserID: 7}, nil, 80, 24, "")
	if err == nil || !strings.Contains(err.Error(), "最多同时保持") {
		t.Fatalf("expected per-user session limit error, got %v", err)
	}
	// Another user is unaffected.
	if got := hub.sessionsPerUser(8); got != 0 {
		t.Fatalf("other user counted %d sessions", got)
	}
}

func TestSamePhysicalHostGuard(t *testing.T) {
	a := model.Host{ID: 1, Host: "srv1.example", Port: 22, Username: "root"}
	b := model.Host{ID: 2, Host: "srv1.example", Port: 22, Username: "root"}
	if !samePhysicalHost(a, b) {
		t.Fatal("identical endpoints must be recognized as the same physical host")
	}
	for _, other := range []model.Host{
		{ID: 6, Host: "SRV1.example", Port: 22, Username: "root"},
	} {
		if !samePhysicalHost(a, other) {
			t.Fatalf("%+v should compare equal (case-insensitive host)", other)
		}
	}
	for _, other := range []model.Host{
		{ID: 3, Host: "srv1.example", Port: 2222, Username: "root"},
		{ID: 4, Host: "srv1.example", Port: 22, Username: "deploy"},
		{ID: 5, Host: "srv2.example", Port: 22, Username: "root"},
	} {
		if samePhysicalHost(a, other) {
			t.Fatalf("%+v must not compare equal", other)
		}
	}
	if samePhysicalHost(a, model.Host{ID: 7, Host: "srv2.example", Port: 2222, Username: "deploy"}) {
		t.Fatal("different endpoints must not compare equal")
	}
}
