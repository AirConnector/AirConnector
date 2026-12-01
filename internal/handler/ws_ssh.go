package handler

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"airconnector/internal/model"
	"airconnector/internal/service"
)

const outputOffsetPrefix = 8

type WSSSHHandler struct {
	DB  *sql.DB
	SSH *service.SSHClient
	Hub *service.SessionHub
}

type wsControl struct {
	Type    string `json:"type"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Message string `json:"message,omitempty"`
	Enabled bool   `json:"enabled,omitempty"`
}

type wsSessionSink struct {
	writeBytes func([]byte, uint64) error
	writeText  func(any) error
	close      func(status int, reason string)
}

func (s *wsSessionSink) WriteOutput(data []byte, endOffset uint64) error {
	return s.writeBytes(data, endOffset)
}
func (s *wsSessionSink) WriteControl(value any) error    { return s.writeText(value) }
func (s *wsSessionSink) Close(status int, reason string) { s.close(status, reason) }

// requireSameOrigin rejects cross-site WebSocket handshakes (CSWSH). The
// browser WS API cannot set headers, so auth uses a URL token and origin
// checking is the only cross-site barrier.
func requireSameOrigin(c *gin.Context) bool {
	origin := c.Request.Header.Get("Origin")
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, c.Request.Host)
}

func (h *WSSSHHandler) Connect(c *gin.Context) {
	hostID, err := strconv.ParseInt(c.Param("hostId"), 10, 64)
	if err != nil || hostID <= 0 {
		writeError(c, http.StatusBadRequest, "无效的主机 ID")
		return
	}
	user := currentUser(c)
	host, err := h.SSH.LoadHost(user.ID, hostID)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}

	cols := clamp(parseQueryInt(c, "cols", 120), 20, 500)
	rows := clamp(parseQueryInt(c, "rows", 36), 5, 200)
	requestedID := strings.TrimSpace(c.Query("session_id"))
	lastOffset := parseOffset(c.Query("last_offset"))
	attachTmux := strings.TrimSpace(c.Query("attach_tmux"))

	if !requireSameOrigin(c) {
		writeError(c, http.StatusForbidden, "非法的 Origin")
		return
	}

	conn, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // origin is validated explicitly above
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(64 * 1024)

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	var writeMu sync.Mutex
	closeOnce := sync.Once{}
	closeWS := func(status int, reason string) {
		closeOnce.Do(func() {
			_ = conn.Close(websocket.StatusCode(status), reason)
		})
	}
	writeText := func(value any) error {
		payload, err := json.Marshal(value)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		writeCtx, writeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer writeCancel()
		return conn.Write(writeCtx, websocket.MessageText, payload)
	}
	writeOutput := func(data []byte, endOffset uint64) error {
		frame := make([]byte, outputOffsetPrefix+len(data))
		binary.BigEndian.PutUint64(frame[:outputOffsetPrefix], endOffset)
		copy(frame[outputOffsetPrefix:], data)
		writeMu.Lock()
		defer writeMu.Unlock()
		writeCtx, writeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer writeCancel()
		return conn.Write(writeCtx, websocket.MessageBinary, frame)
	}
	sink := &wsSessionSink{writeBytes: writeOutput, writeText: writeText, close: closeWS}

	managed, getErr := h.Hub.Get(requestedID, user.ID, host.ID)
	created := false
	if getErr != nil {
		sshClient, dialErr := h.SSH.Dial(ctx, host)
		if dialErr != nil {
			var mismatch *service.HostKeyMismatchError
			if errors.As(dialErr, &mismatch) {
				_ = writeText(gin.H{
					"type":     "host_key_mismatch",
					"expected": mismatch.Expected,
					"actual":   mismatch.Actual,
				})
				closeWS(int(websocket.StatusPolicyViolation), "host key mismatch")
				return
			}
			_ = writeText(wsControl{Type: "error", Message: dialErr.Error()})
			closeWS(4003, "ssh connection failed")
			return
		}
		managed, err = h.Hub.Create(ctx, user.ID, host, sshClient, cols, rows, attachTmux)
		if err != nil {
			_ = sshClient.Close()
			_ = writeText(wsControl{Type: "error", Message: err.Error()})
			closeWS(4003, "session creation failed")
			return
		}
		created = true
	}

	if err := managed.Attach(sink, lastOffset, cols, rows); err != nil {
		_ = writeText(wsControl{Type: "error", Message: "恢复会话失败: " + err.Error()})
		closeWS(4003, "session attach failed")
		return
	}
	if created {
		go h.probeAndPublish(user, host, managed)
	}
	defer managed.Detach(sink)

	for {
		messageType, payload, readErr := conn.Read(ctx)
		if readErr != nil {
			break
		}
		switch messageType {
		case websocket.MessageBinary:
			if len(payload) > 0 {
				if err := managed.WriteInput(payload); err != nil {
					if errors.Is(err, service.ErrSessionNotFound) {
						cancel()
						closeWS(4003, "session expired")
						return
					}
					// SSH link B may be reconnecting; A remains attached.
				}
			}
		case websocket.MessageText:
			var control wsControl
			if err := json.Unmarshal(payload, &control); err != nil {
				continue
			}
			switch control.Type {
			case "resize":
				managed.Resize(clamp(control.Cols, 20, 500), clamp(control.Rows, 5, 200))
			case "ping":
				_ = writeText(wsControl{Type: "pong"})
			case "metrics_toggle":
				managed.SetMetrics(control.Enabled)
			case "retry_ssh":
				managed.RetrySSH()
			case "close":
				h.Hub.Close(managed, sink)
				cancel()
				return
			case "detach":
				h.Hub.DetachRemote(managed, sink)
				cancel()
				return
			}
		}
	}
}

func (h *WSSSHHandler) probeAndPublish(user model.User, host model.Host, session *service.ManagedSession) {
	client := session.ClientSnapshot()
	if client == nil {
		return
	}
	info, err := service.ProbeOS(client)
	if err != nil {
		return
	}
	if _, err := h.DB.Exec(
		"UPDATE hosts SET os_name = ?, os_version = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND user_id = ?",
		info.Name, info.Version, host.ID, user.ID,
	); err != nil {
		return
	}
	session.SetOSInfo(info)
}

func parseOffset(raw string) uint64 {
	value, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0
	}
	return value
}

func clamp(value, minimum, maximum int) int {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}
