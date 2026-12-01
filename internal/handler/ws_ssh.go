package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/ssh"

	"airconnector/internal/model"
	"airconnector/internal/service"
)

type WSSSHHandler struct {
	DB  *sql.DB
	SSH *service.SSHClient
	PTY *service.PTYManager
}

type wsControl struct {
	Type    string `json:"type"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Message string `json:"message,omitempty"`
	Enabled bool   `json:"enabled,omitempty"`
}

type wsPTYSink struct {
	writeBytes func([]byte) error
	writeText  func(any) error
	close      func(status int, reason string)
}

func (s *wsPTYSink) WriteOutput(payload []byte) error { return s.writeBytes(payload) }
func (s *wsPTYSink) WriteControl(value any) error     { return s.writeText(value) }
func (s *wsPTYSink) Close(status int, reason string)  { s.close(status, reason) }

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
	requestedID := c.Query("session_id")

	conn, err := websocket.Accept(c.Writer, c.Request, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // JWT is carried explicitly in the query string
		CompressionMode:    websocket.CompressionDisabled,
	})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(8 << 20)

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
	writeBytes := func(payload []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		writeCtx, writeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer writeCancel()
		return conn.Write(writeCtx, websocket.MessageBinary, payload)
	}
	sink := &wsPTYSink{writeBytes: writeBytes, writeText: writeText, close: closeWS}

	pty, err := h.PTY.Get(requestedID, user.ID, host.ID)
	if err != nil {
		pty = nil
	}
	created := false
	if pty == nil {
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
			closeWS(int(websocket.StatusInternalError), "ssh connection failed")
			return
		}
		pty, err = h.PTY.Create(ctx, user.ID, host.ID, sshClient, cols, rows)
		if err != nil {
			_ = sshClient.Close()
			_ = writeText(wsControl{Type: "error", Message: err.Error()})
			closeWS(int(websocket.StatusInternalError), "pty creation failed")
			return
		}
		created = true
	}

	emitOSInfo := func(info *service.OSInfo) error {
		if info == nil {
			return nil
		}
		return writeText(gin.H{
			"type":        "os_info",
			"os_name":     info.Name,
			"os_version":  info.Version,
			"pretty_name": info.PrettyName,
		})
	}
	attachErr := pty.Attach(sink, cols, rows, func(snapshot []byte, info *service.OSInfo) error {
		if err := writeText(gin.H{"type": "session", "session_id": pty.ID}); err != nil {
			return err
		}
		if err := emitOSInfo(info); err != nil {
			return err
		}
		if len(snapshot) > 0 {
			return writeBytes(snapshot)
		}
		return nil
	})
	if attachErr != nil {
		_ = writeText(wsControl{Type: "error", Message: "恢复 PTY 会话失败: " + attachErr.Error()})
		closeWS(int(websocket.StatusInternalError), "pty attach failed")
		return
	}
	if created {
		go h.probeAndPublish(user, host, pty)
	}
	defer pty.Detach(sink)

	metricsCtx, stopMetrics := context.WithCancel(ctx)
	defer stopMetrics()
	metricsToggle := make(chan bool, 4)
	go runSSHMetrics(metricsCtx, pty.Client, metricsToggle, writeText)

	for {
		messageType, payload, readErr := conn.Read(ctx)
		if readErr != nil {
			break
		}
		switch messageType {
		case websocket.MessageBinary:
			if len(payload) > 0 {
				if err := pty.WriteInput(payload); err != nil {
					cancel()
					closeWS(int(websocket.StatusAbnormalClosure), "stdin write failed")
					pty.Detach(sink)
					return
				}
			}
		case websocket.MessageText:
			var control wsControl
			if err := json.Unmarshal(payload, &control); err != nil {
				continue
			}
			switch control.Type {
			case "resize":
				newCols := clamp(control.Cols, 20, 500)
				newRows := clamp(control.Rows, 5, 200)
				_ = pty.Resize(newCols, newRows)
			case "ping":
				_ = writeText(wsControl{Type: "pong"})
			case "metrics_toggle":
				select {
				case metricsToggle <- control.Enabled:
				default:
				}
			case "close":
				h.PTY.Close(pty, 1000, "closed by client")
				cancel()
				return
			}
		}
	}
	pty.Detach(sink)
}

func (h *WSSSHHandler) probeAndPublish(user model.User, host model.Host, pty *service.PTYSession) {
	info, err := service.ProbeOS(pty.Client)
	if err != nil {
		return
	}
	if _, err := h.DB.Exec(
		"UPDATE hosts SET os_name = ?, os_version = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND user_id = ?",
		info.Name, info.Version, host.ID, user.ID,
	); err != nil {
		return
	}
	pty.SetOSInfo(info)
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

func runSSHMetrics(
	ctx context.Context,
	client *ssh.Client,
	toggle <-chan bool,
	writeText func(any) error,
) {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	enabled := false
	collect := func() {
		if !enabled {
			return
		}
		info, err := service.CollectMetrics(ctx, client)
		if err != nil {
			return
		}
		_ = writeText(gin.H{
			"type":         "metrics",
			"load":         info.Load,
			"mem_used_mb":  info.MemUsedMB,
			"mem_total_mb": info.MemTotalMB,
			"disk_percent": info.DiskPercent,
		})
	}
	for {
		select {
		case <-ctx.Done():
			return
		case value := <-toggle:
			enabled = value
			if enabled {
				collect()
			}
		case <-ticker.C:
			collect()
		}
	}
}
