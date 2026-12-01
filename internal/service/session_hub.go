package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"airconnector/internal/model"
)

const (
	SessionModeTmux   = "tmux"
	SessionModeScreen = "screen"
	SessionModeRaw    = "raw"

	WSStateAttached = "attached"
	WSStateDetached = "detached"

	SSHStateConnected    = "connected"
	SSHStateReconnecting = "reconnecting"
	SSHStateFailed       = "failed"

	sshKeepaliveEvery = 10 * time.Second
	sshKeepaliveWait  = 5 * time.Second

	// maxSessionsPerUser bounds memory and goroutines per authenticated user.
	maxSessionsPerUser = 20
)

var (
	// ErrSessionNotFound indicates a missing, expired or foreign session.
	ErrSessionNotFound = errors.New("会话不存在或已过期")
	// ErrSSHUnavailable indicates that link B is currently being re-established.
	ErrSSHUnavailable = errors.New("SSH 链路暂不可用")

	TmuxSessionNamePattern = regexp.MustCompile(`^ac_[a-f0-9]{8}$`)
)

// SessionSink is the browser-facing side of a managed session.
type SessionSink interface {
	WriteOutput(data []byte, endOffset uint64) error
	WriteControl(any) error
	Close(status int, reason string)
}

// OffsetRingBuffer stores the most recent PTY bytes while exposing monotonic
// byte offsets so an attached browser can request only bytes it has not seen.
type OffsetRingBuffer struct {
	mu            sync.Mutex
	data          []byte
	start         int
	size          int
	capacity      int
	currentOffset uint64
	baseOffset    uint64
}

func NewOffsetRingBuffer(capacity int) *OffsetRingBuffer {
	if capacity <= 0 {
		capacity = 512 * 1024
	}
	return &OffsetRingBuffer{data: make([]byte, capacity), capacity: capacity}
}

func (r *OffsetRingBuffer) Write(payload []byte) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(payload) == 0 {
		return r.currentOffset
	}
	if len(payload) >= r.capacity {
		copy(r.data, payload[len(payload)-r.capacity:])
		r.start = 0
		r.size = r.capacity
		r.currentOffset += uint64(len(payload))
		r.baseOffset = r.currentOffset - uint64(r.size)
		return r.currentOffset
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
	r.currentOffset += uint64(len(payload))
	r.baseOffset = r.currentOffset - uint64(r.size)
	return r.currentOffset
}

// ReadSince returns bytes after lastOffset. truncated means the requested
// offset has already fallen out of the ring or belongs to a newer session.
func (r *OffsetRingBuffer) ReadSince(lastOffset uint64) (data []byte, endOffset uint64, truncated bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if lastOffset > r.currentOffset || lastOffset < r.baseOffset {
		full := r.snapshotLocked()
		return full, r.currentOffset, true
	}
	skip := int(lastOffset - r.baseOffset)
	if skip >= r.size {
		return nil, r.currentOffset, false
	}
	length := r.size - skip
	result := make([]byte, length)
	index := (r.start + skip) % r.capacity
	first := copy(result, r.data[index:])
	if first < length {
		copy(result[first:], r.data[:length-first])
	}
	return result, r.currentOffset, false
}

func (r *OffsetRingBuffer) Snapshot() ([]byte, uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.snapshotLocked(), r.currentOffset
}

func (r *OffsetRingBuffer) snapshotLocked() []byte {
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

func (r *OffsetRingBuffer) Offsets() (baseOffset, currentOffset uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.baseOffset, r.currentOffset
}

func (r *OffsetRingBuffer) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.size
}

// SessionHub owns all managed sessions and keeps link A and link B independent.
type SessionHub struct {
	dialer           *SSHClient
	grace            time.Duration
	bufferBytes      int
	reconnectTimeout time.Duration

	mu       sync.Mutex
	sessions map[string]*ManagedSession
}

func NewSessionHub(dialer *SSHClient, grace time.Duration, bufferBytes int, reconnectTimeout time.Duration) *SessionHub {
	if bufferBytes <= 0 {
		bufferBytes = 512 * 1024
	}
	if reconnectTimeout <= 0 {
		reconnectTimeout = 5 * time.Minute
	}
	return &SessionHub{
		dialer:           dialer,
		grace:            grace,
		bufferBytes:      bufferBytes,
		reconnectTimeout: reconnectTimeout,
		sessions:         make(map[string]*ManagedSession),
	}
}

type ManagedSession struct {
	ID       string
	ShortID  string
	UserID   int64
	HostID   int64
	Mode     string
	TmuxName string

	hub    *SessionHub
	host   model.Host
	buffer *OffsetRingBuffer
	ctx    context.Context
	cancel context.CancelFunc

	outputMu sync.Mutex
	mu       sync.Mutex

	sink           SessionSink
	wsState        string
	detachTimer    *time.Timer
	sshState       string
	attempt        int
	sshMessage     string
	client         *ssh.Client
	session        *ssh.Session
	stdin          io.WriteCloser
	sshGen         uint64
	cols           int
	rows           int
	osInfo         *OSInfo
	metricsEnabled bool
	closed         bool
	closeOnce      sync.Once
}

func newSessionID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	buf[6] = (buf[6] & 0x0f) | 0x40
	buf[8] = (buf[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(buf)
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[0:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:32]), nil
}

func shortIDFor(sessionID string) string {
	compact := strings.ReplaceAll(sessionID, "-", "")
	if len(compact) < 8 {
		return compact
	}
	return compact[:8]
}

// DetectMultiplexer performs the silent capability probe on an existing SSH
// connection. Errors intentionally degrade to raw mode.
func DetectMultiplexer(ctx context.Context, client *ssh.Client) string {
	command := "command -v tmux >/dev/null 2>&1 && echo tmux || (command -v screen >/dev/null 2>&1 && echo screen || echo raw)"
	output, err := ExecSSH(ctx, client, command, 3*time.Second)
	if err != nil {
		return SessionModeRaw
	}
	switch strings.TrimSpace(string(output)) {
	case SessionModeTmux:
		return SessionModeTmux
	case SessionModeScreen:
		return SessionModeScreen
	default:
		return SessionModeRaw
	}
}

func tmuxLaunchCommand(name string) string {
	return "tmux -L airconn -f /dev/null new-session -A -s " + ShellQuote(name) +
		" \\; set-option -g status off" +
		" \\; set-option -g mouse off" +
		" \\; set-option -g history-limit 10000"
}

func screenLaunchCommand(name string) string {
	return "screen -D -R " + ShellQuote(name)
}

func tmuxKillCommand(name string) string {
	return "tmux -L airconn kill-session -t " + ShellQuote(name)
}

func screenKillCommand(name string) string {
	return "screen -S " + ShellQuote(name) + " -X quit"
}

func (h *SessionHub) Create(
	ctx context.Context,
	userID int64,
	host model.Host,
	client *ssh.Client,
	cols, rows int,
	attachTmux string,
) (*ManagedSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if h.sessionsPerUser(userID) >= maxSessionsPerUser {
		return nil, fmt.Errorf("每用户最多同时保持 %d 个会话，请先关闭部分会话", maxSessionsPerUser)
	}
	attachTmux = strings.TrimSpace(attachTmux)
	if attachTmux != "" && !TmuxSessionNamePattern.MatchString(attachTmux) {
		return nil, errors.New("挂起会话名称不合法")
	}
	mode := SessionModeRaw
	if attachTmux != "" {
		mode = SessionModeTmux
	} else if host.PersistSession {
		mode = DetectMultiplexer(ctx, client)
	}
	sessionID, err := newSessionID()
	if err != nil {
		return nil, fmt.Errorf("生成会话 ID 失败: %w", err)
	}
	shortID := shortIDFor(sessionID)
	tmuxName := ""
	if mode == SessionModeTmux {
		if attachTmux != "" {
			tmuxName = attachTmux
		} else {
			tmuxName = "ac_" + shortID
		}
	} else if mode == SessionModeScreen {
		tmuxName = "ac_" + shortID
	}
	sessionCtx, cancel := context.WithCancel(context.Background())
	s := &ManagedSession{
		ID:       sessionID,
		ShortID:  shortID,
		UserID:   userID,
		HostID:   host.ID,
		Mode:     mode,
		TmuxName: tmuxName,
		hub:      h,
		host:     host,
		buffer:   NewOffsetRingBuffer(h.bufferBytes),
		ctx:      sessionCtx,
		cancel:   cancel,
		wsState:  WSStateDetached,
		sshState: SSHStateReconnecting,
		cols:     cols,
		rows:     rows,
	}
	if err := s.startSSHPTY(client, false); err != nil {
		cancel()
		return nil, err
	}
	h.mu.Lock()
	h.sessions[sessionID] = s
	h.mu.Unlock()
	go s.metricsLoop()
	return s, nil
}

func (h *SessionHub) Get(id string, userID, hostID int64) (*ManagedSession, error) {
	if id == "" {
		return nil, ErrSessionNotFound
	}
	h.mu.Lock()
	session := h.sessions[id]
	h.mu.Unlock()
	if session == nil || session.UserID != userID || session.HostID != hostID {
		return nil, ErrSessionNotFound
	}
	session.mu.Lock()
	closed := session.closed
	session.mu.Unlock()
	if closed {
		return nil, ErrSessionNotFound
	}
	return session, nil
}

func (h *SessionHub) sessionsPerUser(userID int64) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	count := 0
	for _, session := range h.sessions {
		if session.UserID == userID && !session.closed {
			count++
		}
	}
	return count
}

func (s *ManagedSession) startSSHPTY(client *ssh.Client, reconnecting bool) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return ErrSessionNotFound
	}
	cols, rows, mode, name := s.cols, s.rows, s.Mode, s.TmuxName
	s.mu.Unlock()

	session, err := client.NewSession()
	if err != nil {
		return fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	fail := func(cause error) error {
		_ = session.Close()
		return cause
	}
	if err := session.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		return fail(fmt.Errorf("请求 PTY 失败: %w", err))
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		return fail(fmt.Errorf("打开 SSH 输入流失败: %w", err))
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		return fail(fmt.Errorf("打开 SSH 输出流失败: %w", err))
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		stderr = nil
	}
	_ = session.Setenv("LANG", "C.UTF-8")

	switch mode {
	case SessionModeTmux:
		if err := session.Start(tmuxLaunchCommand(name)); err != nil {
			return fail(fmt.Errorf("启动 tmux 托管会话失败: %w", err))
		}
	case SessionModeScreen:
		if err := session.Start(screenLaunchCommand(name)); err != nil {
			return fail(fmt.Errorf("启动 screen 托管会话失败: %w", err))
		}
	default:
		if err := session.Shell(); err != nil {
			return fail(fmt.Errorf("启动远程 Shell 失败: %w", err))
		}
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = session.Close()
		return ErrSessionNotFound
	}
	s.sshGen++
	gen := s.sshGen
	s.client = client
	s.session = session
	s.stdin = stdin
	s.sshState = SSHStateConnected
	s.attempt = 0
	s.sshMessage = ""
	osInfo := s.osInfo
	s.mu.Unlock()

	go s.pump(stdout, gen)
	if stderr != nil {
		go s.pump(stderr, gen)
	}
	go s.waitForB(gen, session)
	go s.keepaliveLoop(gen, client)
	if reconnecting {
		if cols > 20 {
			_ = session.WindowChange(rows, cols-1)
		}
		_ = session.WindowChange(rows, cols)
		s.publishSSHState(SSHStateConnected, 0, "目标服务器连接已恢复")
		if mode == SessionModeRaw {
			s.emit([]byte("\r\n\x1b[90m[AirConnector: 连接已自动恢复，已新建 Shell]\x1b[0m\r\n"), gen)
		}
	} else if osInfo != nil {
		s.publishOSInfo(osInfo)
	}
	return nil
}

func (s *ManagedSession) pump(reader io.Reader, gen uint64) {
	buffer := make([]byte, 32*1024)
	for {
		n, err := reader.Read(buffer)
		if n > 0 {
			s.emit(buffer[:n], gen)
		}
		if err != nil {
			return
		}
	}
}

func (s *ManagedSession) emit(payload []byte, gen uint64) {
	s.outputMu.Lock()
	s.mu.Lock()
	if s.closed || gen != s.sshGen {
		s.mu.Unlock()
		s.outputMu.Unlock()
		return
	}
	endOffset := s.buffer.Write(payload)
	sink := s.sink
	s.mu.Unlock()
	var writeErr error
	if sink != nil {
		writeErr = sink.WriteOutput(payload, endOffset)
	}
	s.outputMu.Unlock()
	if writeErr != nil {
		s.Detach(sink)
	}
}

func (s *ManagedSession) waitForB(gen uint64, session *ssh.Session) {
	err := session.Wait()
	s.mu.Lock()
	if s.closed || gen != s.sshGen {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	if err == nil {
		log.Printf("session %s shell ended normally", s.ID)
		s.hub.closeSession(s, false, 1000, "shell ended", map[string]any{"type": "exit", "message": "远程会话已结束"})
		return
	}
	log.Printf("session %s link B ended: %v", s.ID, err)
	s.handleBLoss(gen, err)
}

func (s *ManagedSession) handleBLoss(gen uint64, cause error) {
	s.mu.Lock()
	if s.closed || gen != s.sshGen || s.sshState != SSHStateConnected {
		s.mu.Unlock()
		return
	}
	s.sshGen++
	s.sshState = SSHStateReconnecting
	s.attempt = 0
	s.sshMessage = "目标机连接中断，正在重连…"
	client := s.client
	session := s.session
	s.client = nil
	s.session = nil
	s.stdin = nil
	s.mu.Unlock()

	if session != nil {
		_ = session.Close()
	}
	if client != nil {
		_ = client.Close()
	}
	message := "目标机连接中断，正在重连…"
	if cause != nil {
		message += " (" + cause.Error() + ")"
	}
	log.Printf("session %s link B lost, starting reconnect", s.ID)
	s.publishSSHState(SSHStateReconnecting, 1, message)
	go s.reconnectLoop()
}

func (s *ManagedSession) reconnectLoop() {
	ctx, cancel := context.WithTimeout(s.ctx, s.hub.reconnectTimeout)
	defer cancel()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.sshState = SSHStateReconnecting
	s.attempt = 0
	s.mu.Unlock()

	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			log.Printf("session %s link B reconnect timed out", s.ID)
			s.setSSHFailed("目标服务器重连超时")
			return
		case <-time.After(backoff):
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return
		}
		s.attempt++
		attempt := s.attempt
		s.mu.Unlock()
		s.publishSSHState(SSHStateReconnecting, attempt, fmt.Sprintf("目标机重连中 (第 %d 次)…", attempt))

		// Reload the host on every attempt so the latest TOFU fingerprint and
		// credentials are used instead of the snapshot taken at session start.
		host := s.host
		if loaded, loadErr := s.hub.dialer.LoadHost(s.UserID, s.HostID); loadErr == nil {
			host = loaded
			s.mu.Lock()
			s.host = loaded
			s.mu.Unlock()
		}
		client, err := s.hub.dialer.Dial(ctx, host)
		if err != nil {
			var mismatch *HostKeyMismatchError
			if errors.As(err, &mismatch) {
				s.publishControl(map[string]any{
					"type":     "host_key_mismatch",
					"expected": mismatch.Expected,
					"actual":   mismatch.Actual,
				})
				s.setSSHFailed("SSH 主机指纹已变更，自动重连已停止")
				return
			}
			backoff = minDuration(backoff*2, 15*time.Second)
			continue
		}
		if err := s.startSSHPTY(client, true); err != nil {
			log.Printf("session %s reconnect attempt %d failed: %v", s.ID, attempt, err)
			_ = client.Close()
			backoff = minDuration(backoff*2, 15*time.Second)
			continue
		}
		log.Printf("session %s link B reconnected on attempt %d", s.ID, attempt)
		return
	}
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

func (s *ManagedSession) setSSHFailed(message string) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.sshState = SSHStateFailed
	s.sshMessage = message
	s.mu.Unlock()
	s.publishSSHState(SSHStateFailed, 0, message)
}

func (s *ManagedSession) RetrySSH() {
	s.mu.Lock()
	if s.closed || s.sshState != SSHStateFailed {
		s.mu.Unlock()
		return
	}
	s.sshState = SSHStateReconnecting
	s.attempt = 0
	s.sshMessage = "正在重新建立目标机连接…"
	s.mu.Unlock()
	s.publishSSHState(SSHStateReconnecting, 1, "正在重新建立目标机连接…")
	go s.reconnectLoop()
}

func (s *ManagedSession) keepaliveLoop(gen uint64, client *ssh.Client) {
	ticker := time.NewTicker(sshKeepaliveEvery)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			if s.closed || gen != s.sshGen {
				s.mu.Unlock()
				return
			}
			s.mu.Unlock()
			if err := SendKeepalive(client, sshKeepaliveWait); err != nil {
				failures++
				if failures >= 3 {
					s.handleBLoss(gen, err)
					return
				}
				continue
			}
			failures = 0
		}
	}
}

func (s *ManagedSession) metricsLoop() {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			if s.closed || !s.metricsEnabled || s.sink == nil || s.sshState != SSHStateConnected || s.client == nil {
				s.mu.Unlock()
				continue
			}
			client := s.client
			s.mu.Unlock()
			info, err := CollectMetrics(s.ctx, client)
			if err != nil {
				continue
			}
			s.publishControl(map[string]any{
				"type":         "metrics",
				"load":         info.Load,
				"mem_used_mb":  info.MemUsedMB,
				"mem_total_mb": info.MemTotalMB,
				"disk_percent": info.DiskPercent,
			})
		}
	}
}

func (s *ManagedSession) ClientSnapshot() *ssh.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.client
}

func (s *ManagedSession) SetMetrics(enabled bool) {
	s.mu.Lock()
	s.metricsEnabled = enabled
	s.mu.Unlock()
}

func (s *ManagedSession) publishControl(value any) {
	s.outputMu.Lock()
	s.mu.Lock()
	sink := s.sink
	closed := s.closed
	s.mu.Unlock()
	if sink != nil && !closed {
		_ = sink.WriteControl(value)
	}
	s.outputMu.Unlock()
}

func (s *ManagedSession) publishSSHState(state string, attempt int, message string) {
	s.publishControl(map[string]any{
		"type":    "ssh_state",
		"state":   state,
		"attempt": attempt,
		"message": message,
	})
}

func (s *ManagedSession) publishOSInfo(info *OSInfo) {
	if info == nil {
		return
	}
	s.publishControl(map[string]any{
		"type":        "os_info",
		"os_name":     info.Name,
		"os_version":  info.Version,
		"pretty_name": info.PrettyName,
	})
}

func (s *ManagedSession) SetOSInfo(info OSInfo) {
	s.mu.Lock()
	copied := info
	s.osInfo = &copied
	s.mu.Unlock()
	s.publishOSInfo(&copied)
}

func (s *ManagedSession) WriteInput(payload []byte) error {
	if len(payload) == 0 {
		return nil
	}
	s.mu.Lock()
	stdin := s.stdin
	state := s.sshState
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return ErrSessionNotFound
	}
	if state != SSHStateConnected || stdin == nil {
		return ErrSSHUnavailable
	}
	_, err := stdin.Write(payload)
	return err
}

func (s *ManagedSession) Resize(cols, rows int) {
	s.mu.Lock()
	s.cols = cols
	s.rows = rows
	session := s.session
	state := s.sshState
	s.mu.Unlock()
	if session != nil && state == SSHStateConnected {
		_ = session.WindowChange(rows, cols)
	}
}

// Attach binds link A and replays only bytes after lastOffset, with a full
// snapshot plus buffer_reset when the offset has fallen out of the ring.
func (s *ManagedSession) Attach(sink SessionSink, lastOffset uint64, cols, rows int) error {
	s.outputMu.Lock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		s.outputMu.Unlock()
		return ErrSessionNotFound
	}
	if s.detachTimer != nil {
		s.detachTimer.Stop()
		s.detachTimer = nil
	}
	// Replacing an existing sink must close the superseded WebSocket, or its
	// handler goroutine would linger until the client goes away on its own.
	previous := s.sink
	s.sink = sink
	s.wsState = WSStateAttached
	s.cols = cols
	s.rows = rows
	sessionID := s.ID
	mode := s.Mode
	tmuxName := s.TmuxName
	sshState := s.sshState
	attempt := s.attempt
	message := s.sshMessage
	osInfo := s.osInfo
	data, endOffset, truncated := s.buffer.ReadSince(lastOffset)
	session := s.session
	s.mu.Unlock()

	if previous != nil && previous != sink {
		previous.Close(1000, "replaced by new attachment")
	}

	writeErr := sink.WriteControl(map[string]any{
		"type":       "session_meta",
		"session_id": sessionID,
		"mode":       mode,
		"tmux_name":  tmuxName,
	})
	if writeErr == nil {
		writeErr = sink.WriteControl(map[string]any{
			"type":    "ssh_state",
			"state":   sshState,
			"attempt": attempt,
			"message": message,
		})
	}
	if writeErr == nil && osInfo != nil {
		writeErr = sink.WriteControl(map[string]any{
			"type":        "os_info",
			"os_name":     osInfo.Name,
			"os_version":  osInfo.Version,
			"pretty_name": osInfo.PrettyName,
		})
	}
	if writeErr == nil && truncated {
		writeErr = sink.WriteControl(map[string]any{"type": "buffer_reset"})
	}
	if writeErr == nil && (len(data) > 0 || truncated) {
		writeErr = sink.WriteOutput(data, endOffset)
	}
	if session != nil && sshState == SSHStateConnected {
		_ = session.WindowChange(rows, cols)
		if truncated {
			// Force full-screen applications such as vim/htop to redraw after
			// a snapshot restore.
			if cols > 20 {
				_ = session.WindowChange(rows, cols-1)
			}
			_ = session.WindowChange(rows, cols)
		}
	}
	s.outputMu.Unlock()
	if writeErr != nil {
		s.Detach(sink)
		return writeErr
	}
	return nil
}

// Detach marks link A detached and keeps link B (and the remote task) alive
// until the grace timer expires.
func (s *ManagedSession) Detach(sink SessionSink) {
	s.mu.Lock()
	if s.closed || s.sink != sink {
		s.mu.Unlock()
		return
	}
	s.sink = nil
	s.wsState = WSStateDetached
	if s.detachTimer != nil {
		s.detachTimer.Stop()
	}
	if s.hub.grace <= 0 {
		s.mu.Unlock()
		go s.hub.closeSession(s, false, 1000, "pty grace expired", nil)
		return
	}
	s.detachTimer = time.AfterFunc(s.hub.grace, func() {
		s.hub.closeSession(s, false, 1000, "pty grace expired", nil)
	})
	s.mu.Unlock()
}

// Close is used for an explicit tab close: remote tmux/screen sessions are
// killed before the local hub entry is removed.
func (h *SessionHub) Close(session *ManagedSession, sink SessionSink) {
	session.mu.Lock()
	session.sink = nil
	session.mu.Unlock()
	h.closeSession(session, true, 1000, "closed by client", nil)
}

// DetachRemote detaches the browser and local hub while intentionally leaving
// tmux/screen running on the target host.
func (h *SessionHub) DetachRemote(session *ManagedSession, sink SessionSink) {
	session.mu.Lock()
	session.sink = nil
	session.mu.Unlock()
	h.closeSession(session, false, 1000, "detached to background", nil)
}

func (h *SessionHub) closeSession(session *ManagedSession, killRemote bool, status int, reason string, frame any) {
	session.closeOnce.Do(func() {
		session.cancel()
		session.mu.Lock()
		session.closed = true
		if session.detachTimer != nil {
			session.detachTimer.Stop()
			session.detachTimer = nil
		}
		sink := session.sink
		session.sink = nil
		client := session.client
		sshSession := session.session
		session.client = nil
		session.session = nil
		session.stdin = nil
		session.mu.Unlock()

		h.mu.Lock()
		if h.sessions[session.ID] == session {
			delete(h.sessions, session.ID)
		}
		h.mu.Unlock()

		if killRemote && client != nil {
			killCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			switch session.Mode {
			case SessionModeTmux:
				_, _ = ExecSSH(killCtx, client, tmuxKillCommand(session.TmuxName), 5*time.Second)
			case SessionModeScreen:
				_, _ = ExecSSH(killCtx, client, screenKillCommand(session.TmuxName), 5*time.Second)
			}
			cancel()
		}
		if sshSession != nil {
			_ = sshSession.Close()
		}
		if client != nil {
			_ = client.Close()
		}
		if sink != nil {
			if frame != nil {
				_ = sink.WriteControl(frame)
			}
			sink.Close(status, reason)
		}
	})
}

func (h *SessionHub) CloseByHost(userID, hostID int64) {
	h.mu.Lock()
	sessions := make([]*ManagedSession, 0)
	for _, session := range h.sessions {
		if session.UserID == userID && session.HostID == hostID {
			sessions = append(sessions, session)
		}
	}
	h.mu.Unlock()
	for _, session := range sessions {
		h.closeSession(session, false, 4003, "host session closed", nil)
	}
}

// CloseByUser tears down every live session of one user, e.g. when the account
// is disabled or deleted by an administrator.
func (h *SessionHub) CloseByUser(userID int64) int {
	h.mu.Lock()
	sessions := make([]*ManagedSession, 0)
	for _, session := range h.sessions {
		if session.UserID == userID {
			sessions = append(sessions, session)
		}
	}
	h.mu.Unlock()
	for _, session := range sessions {
		h.closeSession(session, false, 4003, "user session closed", nil)
	}
	return len(sessions)
}

func (h *SessionHub) CloseAll() {
	h.mu.Lock()
	sessions := make([]*ManagedSession, 0, len(h.sessions))
	for _, session := range h.sessions {
		sessions = append(sessions, session)
	}
	h.mu.Unlock()
	for _, session := range sessions {
		h.closeSession(session, false, 1000, "server shutdown", nil)
	}
}

func (h *SessionHub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.sessions)
}

// SeedForTest and SetCtxForTest exist only for external test packages that
// need to place a bare session in the hub without an SSH transport.
func (h *SessionHub) SeedForTest(session *ManagedSession) {
	h.mu.Lock()
	if h.sessions == nil {
		h.sessions = make(map[string]*ManagedSession)
	}
	h.sessions[session.ID] = session
	h.mu.Unlock()
}

func (s *ManagedSession) SetCtxForTest(ctx context.Context, cancel context.CancelFunc) {
	s.ctx = ctx
	s.cancel = cancel
	s.hub = &SessionHub{}
}

// TmuxSessionInfo is returned by the suspended-session discovery API.
type TmuxSessionInfo struct {
	Name     string `json:"name"`
	Created  int64  `json:"created"`
	Attached bool   `json:"attached"`
}

func ListTmuxSessions(ctx context.Context, client *ssh.Client) ([]TmuxSessionInfo, error) {
	command := `tmux -L airconn list-sessions -F "#{session_name}|#{session_created}|#{session_attached}" 2>/dev/null || true`
	output, err := ExecSSH(ctx, client, command, 5*time.Second)
	if err != nil {
		return nil, err
	}
	sessions := make([]TmuxSessionInfo, 0)
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		parts := strings.Split(line, "|")
		if len(parts) < 3 || !TmuxSessionNamePattern.MatchString(parts[0]) {
			continue
		}
		created, _ := strconv.ParseInt(parts[1], 10, 64)
		sessions = append(sessions, TmuxSessionInfo{
			Name:     parts[0],
			Created:  created,
			Attached: parts[2] == "1",
		})
	}
	return sessions, nil
}
