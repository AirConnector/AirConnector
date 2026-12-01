package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	PTYRingBufferSize = 128 * 1024
	ptyKeepaliveEvery = 30 * time.Second
	ptyKeepaliveWait  = 10 * time.Second
)

var ErrPTYSessionNotFound = errors.New("PTY 会话不存在或已过期")

// PTYSink is the WebSocket-facing side of a managed PTY. The manager keeps the
// SSH session alive independently from the sink so a browser refresh can
// reattach inside the grace window.
type PTYSink interface {
	WriteOutput([]byte) error
	WriteControl(any) error
	Close(status int, reason string)
}

// RingBuffer keeps the most recent PTY output for replay after reattachment.
type RingBuffer struct {
	mu       sync.Mutex
	data     []byte
	start    int
	size     int
	capacity int
}

func NewRingBuffer(capacity int) *RingBuffer {
	if capacity <= 0 {
		capacity = PTYRingBufferSize
	}
	return &RingBuffer{data: make([]byte, capacity), capacity: capacity}
}

func (r *RingBuffer) Write(payload []byte) {
	if len(payload) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(payload) >= r.capacity {
		copy(r.data, payload[len(payload)-r.capacity:])
		r.start = 0
		r.size = r.capacity
		return
	}
	end := (r.start + r.size) % r.capacity
	copied := copy(r.data[end:], payload)
	if copied < len(payload) {
		copy(r.data, payload[copied:])
	}
	r.size += len(payload)
	if r.size > r.capacity {
		overflow := r.size - r.capacity
		r.start = (r.start + overflow) % r.capacity
		r.size = r.capacity
	}
}

func (r *RingBuffer) Snapshot() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([]byte, r.size)
	if r.size == 0 {
		return result
	}
	first := copy(result, r.data[r.start:])
	if first < r.size {
		copy(result[first:], r.data[:r.size-first])
	}
	return result
}

func (r *RingBuffer) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.size
}

type ptySessionState struct {
	sink        PTYSink
	detachTimer *time.Timer
	closed      bool
	osInfo      *OSInfo
}

// PTYSession owns an SSH client, an interactive PTY and its recent output.
type PTYSession struct {
	ID     string
	UserID int64
	HostID int64
	Client *ssh.Client

	manager   *PTYManager
	session   *ssh.Session
	stdin     io.WriteCloser
	buffer    *RingBuffer
	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once

	outputMu sync.Mutex
	mu       sync.Mutex
	state    ptySessionState
}

// PTYManager bounds the detached PTY lifetime and owns all interactive PTYs.
type PTYManager struct {
	grace time.Duration

	mu       sync.Mutex
	sessions map[string]*PTYSession
}

func NewPTYManager(grace time.Duration) *PTYManager {
	return &PTYManager{
		grace:    grace,
		sessions: make(map[string]*PTYSession),
	}
}

func newPTYSessionID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	buf[6] = (buf[6] & 0x0f) | 0x40
	buf[8] = (buf[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(buf)
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[0:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:32]), nil
}

func (m *PTYManager) Create(
	ctx context.Context,
	userID, hostID int64,
	client *ssh.Client,
	cols, rows int,
) (*PTYSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	closeOnError := func(cause error) (*PTYSession, error) {
		_ = session.Close()
		return nil, cause
	}
	if err := session.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		return closeOnError(fmt.Errorf("请求 PTY 失败: %w", err))
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return closeOnError(fmt.Errorf("打开 SSH 输入流失败: %w", err))
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		return closeOnError(fmt.Errorf("打开 SSH 输出流失败: %w", err))
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		stderr = nil
	}
	_ = session.Setenv("LANG", "C.UTF-8")
	if err := session.Shell(); err != nil {
		return closeOnError(fmt.Errorf("启动远程 Shell 失败: %w", err))
	}
	id, err := newPTYSessionID()
	if err != nil {
		return closeOnError(fmt.Errorf("生成 PTY 会话 ID 失败: %w", err))
	}
	sessionCtx, cancel := context.WithCancel(context.Background())
	pty := &PTYSession{
		ID:      id,
		UserID:  userID,
		HostID:  hostID,
		Client:  client,
		manager: m,
		session: session,
		stdin:   stdin,
		buffer:  NewRingBuffer(PTYRingBufferSize),
		ctx:     sessionCtx,
		cancel:  cancel,
	}
	m.mu.Lock()
	m.sessions[id] = pty
	m.mu.Unlock()

	go pty.pump(stdout)
	if stderr != nil {
		go pty.pump(stderr)
	}
	go m.waitForExit(pty)
	go m.keepalive(pty)
	return pty, nil
}

func (m *PTYManager) Get(id string, userID, hostID int64) (*PTYSession, error) {
	m.mu.Lock()
	session := m.sessions[id]
	m.mu.Unlock()
	if session == nil || session.UserID != userID || session.HostID != hostID {
		return nil, ErrPTYSessionNotFound
	}
	session.mu.Lock()
	closed := session.state.closed
	session.mu.Unlock()
	if closed {
		return nil, ErrPTYSessionNotFound
	}
	return session, nil
}

func (s *PTYSession) pump(reader io.Reader) {
	buffer := make([]byte, 32*1024)
	for {
		n, err := reader.Read(buffer)
		if n > 0 {
			s.emit(buffer[:n])
		}
		if err != nil {
			return
		}
	}
}

func (s *PTYSession) emit(payload []byte) {
	// Hold outputMu while appending and forwarding. Attach takes the same lock
	// when it snapshots the buffer, so a chunk can never be both replayed and
	// forwarded live during reattachment.
	s.outputMu.Lock()
	s.buffer.Write(payload)
	s.mu.Lock()
	sink := s.state.sink
	closed := s.state.closed
	s.mu.Unlock()
	var writeErr error
	if !closed && sink != nil {
		writeErr = sink.WriteOutput(payload)
	}
	s.outputMu.Unlock()
	if writeErr != nil {
		s.Detach(sink)
	}
}

func (s *PTYSession) WriteInput(payload []byte) error {
	if len(payload) == 0 {
		return nil
	}
	_, err := s.stdin.Write(payload)
	return err
}

func (s *PTYSession) Resize(cols, rows int) error {
	return s.session.WindowChange(rows, cols)
}

func (s *PTYSession) Attach(
	sink PTYSink,
	cols, rows int,
	onAttach func(snapshot []byte, info *OSInfo) error,
) error {
	s.outputMu.Lock()
	defer s.outputMu.Unlock()

	s.mu.Lock()
	if s.state.closed {
		s.mu.Unlock()
		return ErrPTYSessionNotFound
	}
	if s.state.detachTimer != nil {
		s.state.detachTimer.Stop()
		s.state.detachTimer = nil
	}
	previous := s.state.sink
	s.state.sink = sink
	snapshot := s.buffer.Snapshot()
	var info *OSInfo
	if s.state.osInfo != nil {
		copied := *s.state.osInfo
		info = &copied
	}
	s.mu.Unlock()

	if previous != nil && previous != sink {
		go previous.Close(1001, "replaced by a new PTY connection")
	}
	if err := s.session.WindowChange(rows, cols); err != nil {
		// A resize failure is non-fatal for reattachment; the client may still
		// attach and send a resize control once connected.
	}
	if onAttach != nil {
		if err := onAttach(snapshot, info); err != nil {
			// The sink never became usable. Keep the PTY for a possible
			// refresh-driven reattach and start the normal grace countdown.
			s.Detach(sink)
			return err
		}
	}
	return nil
}

// Detach removes the current sink and schedules automatic cleanup after grace.
func (s *PTYSession) Detach(sink PTYSink) {
	s.mu.Lock()
	if s.state.closed || s.state.sink != sink {
		s.mu.Unlock()
		return
	}
	s.state.sink = nil
	if s.state.detachTimer != nil {
		s.state.detachTimer.Stop()
	}
	grace := s.manager.grace
	if grace <= 0 {
		s.mu.Unlock()
		go s.manager.close(s, nil, 1000, "detached")
		return
	}
	s.state.detachTimer = time.AfterFunc(grace, func() {
		s.manager.close(s, nil, 1000, "pty grace expired")
	})
	s.mu.Unlock()
}

func (s *PTYSession) OSInfo() *OSInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.osInfo == nil {
		return nil
	}
	copied := *s.state.osInfo
	return &copied
}

func (s *PTYSession) SetOSInfo(info OSInfo) {
	s.mu.Lock()
	copied := info
	s.state.osInfo = &copied
	s.mu.Unlock()
	s.outputMu.Lock()
	s.mu.Lock()
	sink := s.state.sink
	closed := s.state.closed
	s.mu.Unlock()
	if sink != nil && !closed {
		_ = sink.WriteControl(map[string]any{
			"type":        "os_info",
			"os_name":     info.Name,
			"os_version":  info.Version,
			"pretty_name": info.PrettyName,
		})
	}
	s.outputMu.Unlock()
}

func (m *PTYManager) waitForExit(session *PTYSession) {
	err := session.session.Wait()
	message := "远程会话已结束"
	if err != nil && !errors.Is(err, io.EOF) {
		message = "远程会话已结束: " + err.Error()
	}
	m.close(session, map[string]any{"type": "exit", "message": message}, 1000, "ssh session ended")
}

func (m *PTYManager) keepalive(session *PTYSession) {
	ticker := time.NewTicker(ptyKeepaliveEvery)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-session.ctx.Done():
			return
		case <-ticker.C:
			if err := SendKeepalive(session.Client, ptyKeepaliveWait); err != nil {
				failures++
				if failures >= 3 {
					m.close(session,
						map[string]any{"type": "error", "message": "SSH 连接已断开"},
						1011,
						"ssh keepalive failed",
					)
					_ = session.Client.Close()
					return
				}
				continue
			}
			failures = 0
		}
	}
}

func (m *PTYManager) Close(session *PTYSession, status int, reason string) {
	m.close(session, nil, status, reason)
}

func (m *PTYManager) close(session *PTYSession, frame any, status int, reason string) {
	session.closeOnce.Do(func() {
		session.cancel()
		session.mu.Lock()
		session.state.closed = true
		if session.state.detachTimer != nil {
			session.state.detachTimer.Stop()
			session.state.detachTimer = nil
		}
		sink := session.state.sink
		session.state.sink = nil
		session.mu.Unlock()

		m.mu.Lock()
		if m.sessions[session.ID] == session {
			delete(m.sessions, session.ID)
		}
		m.mu.Unlock()

		if sink != nil && frame != nil {
			_ = sink.WriteControl(frame)
		}
		_ = session.session.Close()
		_ = session.Client.Close()
		if sink != nil {
			sink.Close(status, reason)
		}
	})
}

// CloseByHost closes all PTYs for a user's host, used after a host key is
// explicitly re-trusted.
func (m *PTYManager) CloseByHost(userID, hostID int64) {
	m.mu.Lock()
	sessions := make([]*PTYSession, 0)
	for _, session := range m.sessions {
		if session.UserID == userID && session.HostID == hostID {
			sessions = append(sessions, session)
		}
	}
	m.mu.Unlock()
	for _, session := range sessions {
		m.close(session, nil, 1000, "host key updated")
	}
}

func (m *PTYManager) CloseAll() {
	m.mu.Lock()
	sessions := make([]*PTYSession, 0, len(m.sessions))
	for _, session := range m.sessions {
		sessions = append(sessions, session)
	}
	m.mu.Unlock()
	for _, session := range sessions {
		m.close(session, nil, 1000, "server shutdown")
	}
}

// Len reports the number of live managed PTYs and is useful for tests/ops.
func (m *PTYManager) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}
