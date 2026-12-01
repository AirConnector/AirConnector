package handler

import (
	"context"
	"encoding/json"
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

func (h *SFTPHandler) Tail(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	target, err := cleanRemoteAbsolute(c.Query("path"), "path")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	lines := clamp(parseQueryInt(c, "lines", 200), 10, 2000)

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

	go func() {
		for {
			if _, _, readErr := conn.Read(ctx); readErr != nil {
				cancel()
				return
			}
		}
	}()

	_, sshClient, release, err := h.Pool.GetSSH(ctx, userID, host)
	if err != nil {
		_ = writeText(map[string]any{"type": "tail_error", "message": err.Error()})
		_ = conn.Close(websocket.StatusInternalError, "tail connection failed")
		return
	}
	defer release()

	session, err := sshClient.NewSession()
	if err != nil {
		_ = writeText(map[string]any{"type": "tail_error", "message": "创建 tail 会话失败: " + err.Error()})
		_ = conn.Close(websocket.StatusInternalError, "tail session failed")
		return
	}
	defer session.Close()

	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = writeText(map[string]any{"type": "tail_error", "message": "打开 tail 输出失败"})
		_ = conn.Close(websocket.StatusInternalError, "tail stdout failed")
		return
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		stderr = nil
	}
	command := "tail -n " + strconv.Itoa(lines) + " -F " + service.ShellQuote(target)
	if err := session.Start(command); err != nil {
		_ = writeText(map[string]any{"type": "tail_error", "message": "启动 tail 失败: " + err.Error()})
		_ = conn.Close(websocket.StatusInternalError, "tail start failed")
		return
	}

	var readWG sync.WaitGroup
	readWG.Add(1)
	go func() {
		defer readWG.Done()
		copyTailOutput(ctx, cancel, stdout, writeBytes)
	}()
	if stderr != nil {
		readWG.Add(1)
		go func() {
			defer readWG.Done()
			copyTailOutput(ctx, cancel, stderr, writeBytes)
		}()
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- session.Wait()
	}()

	select {
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGTERM)
		_ = session.Close()
		<-waitCh
	case waitErr := <-waitCh:
		message := "日志追踪已结束"
		if waitErr != nil && waitErr != io.EOF {
			message = "日志追踪已结束: " + waitErr.Error()
		}
		_ = writeText(map[string]any{"type": "tail_end", "message": message})
		_ = conn.Close(websocket.StatusNormalClosure, "tail ended")
	}

	// Closing the channel sends SIGHUP to the remote process group; Signal
	// above provides an additional explicit termination when supported.
	_ = session.Signal(ssh.SIGTERM)
	_ = session.Close()
	readWG.Wait()
}

func copyTailOutput(ctx context.Context, cancel context.CancelFunc, reader io.Reader, write func([]byte) error) {
	buffer := make([]byte, 16*1024)
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := reader.Read(buffer)
		if n > 0 {
			if writeErr := write(buffer[:n]); writeErr != nil {
				cancel()
				return
			}
		}
		if err != nil {
			return
		}
	}
}
