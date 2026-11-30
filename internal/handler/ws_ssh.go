package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/ssh"

	"airconnector/internal/service"
)

type WSSSHHandler struct {
	DB  *sql.DB
	SSH *service.SSHClient
}

type wsControl struct {
	Type    string `json:"type"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Message string `json:"message,omitempty"`
	Enabled bool   `json:"enabled,omitempty"`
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
	closeWS := func(status websocket.StatusCode, reason string) {
		closeOnce.Do(func() {
			_ = conn.Close(status, reason)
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

	sshClient, err := h.SSH.Dial(ctx, host)
	if err != nil {
		_ = writeText(wsControl{Type: "error", Message: err.Error()})
		closeWS(websocket.StatusInternalError, "ssh connection failed")
		return
	}
	defer sshClient.Close()

	session, err := sshClient.NewSession()
	if err != nil {
		_ = writeText(wsControl{Type: "error", Message: "创建 SSH 会话失败: " + err.Error()})
		closeWS(websocket.StatusInternalError, "ssh session failed")
		return
	}
	defer session.Close()

	if err := session.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		_ = writeText(wsControl{Type: "error", Message: "请求 PTY 失败: " + err.Error()})
		closeWS(websocket.StatusInternalError, "pty request failed")
		return
	}

	stdin, err := session.StdinPipe()
	if err != nil {
		_ = writeText(wsControl{Type: "error", Message: "打开 SSH 输入流失败"})
		closeWS(websocket.StatusInternalError, "stdin failed")
		return
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = writeText(wsControl{Type: "error", Message: "打开 SSH 输出流失败"})
		closeWS(websocket.StatusInternalError, "stdout failed")
		return
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		stderr = nil
	}

	_ = session.Setenv("LANG", "C.UTF-8")
	if err := session.Shell(); err != nil {
		_ = writeText(wsControl{Type: "error", Message: "启动远程 Shell 失败: " + err.Error()})
		closeWS(websocket.StatusInternalError, "shell failed")
		return
	}

	var pumpWG sync.WaitGroup
	pump := func(reader io.Reader) {
		defer pumpWG.Done()
		buffer := make([]byte, 32*1024)
		for {
			n, readErr := reader.Read(buffer)
			if n > 0 {
				if err := writeBytes(buffer[:n]); err != nil {
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	}
	pumpWG.Add(1)
	go pump(stdout)
	if stderr != nil {
		pumpWG.Add(1)
		go pump(stderr)
	}

	metricsToggle := make(chan bool, 4)
	go runSSHKeepalive(ctx, cancel, sshClient, writeText, closeWS)
	go runSSHMetrics(ctx, sshClient, metricsToggle, writeText)

	// Probing uses a separate session and is invisible in the interactive PTY.
	go func() {
		info, probeErr := service.ProbeOS(sshClient)
		if probeErr != nil {
			return
		}
		if _, updateErr := h.DB.Exec(
			"UPDATE hosts SET os_name = ?, os_version = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND user_id = ?",
			info.Name, info.Version, host.ID, user.ID,
		); updateErr != nil {
			return
		}
		_ = writeText(gin.H{
			"type":        "os_info",
			"os_name":     info.Name,
			"os_version":  info.Version,
			"pretty_name": info.PrettyName,
		})
	}()

	go func() {
		waitErr := session.Wait()
		message := "远程会话已结束"
		if waitErr != nil && !errors.Is(waitErr, io.EOF) {
			message = "远程会话已结束: " + waitErr.Error()
		}
		_ = writeText(gin.H{"type": "exit", "message": message})
		closeWS(websocket.StatusNormalClosure, "ssh session ended")
	}()

	for {
		messageType, payload, readErr := conn.Read(ctx)
		if readErr != nil {
			break
		}
		switch messageType {
		case websocket.MessageBinary:
			if len(payload) > 0 {
				if _, err := stdin.Write(payload); err != nil {
					cancel()
					closeWS(websocket.StatusAbnormalClosure, "stdin write failed")
					goto done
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
				_ = session.WindowChange(newRows, newCols)
			case "ping":
				_ = writeText(wsControl{Type: "pong"})
			case "metrics_toggle":
				select {
				case metricsToggle <- control.Enabled:
				default:
				}
			}
		}
	}

done:
	cancel()
	_ = session.Close()
	_ = sshClient.Close()
	pumpWG.Wait()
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

func runSSHKeepalive(
	ctx context.Context,
	cancel context.CancelFunc,
	client *ssh.Client,
	writeText func(any) error,
	closeWS func(websocket.StatusCode, string),
) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := service.SendKeepalive(client, 10*time.Second); err != nil {
				failures++
				if failures >= 3 {
					_ = writeText(wsControl{Type: "error", Message: "SSH 连接已断开"})
					cancel()
					closeWS(websocket.StatusAbnormalClosure, "ssh keepalive failed")
					_ = client.Close()
					return
				}
				continue
			}
			failures = 0
		}
	}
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
