package handler

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"airconnector/internal/service"
)

var chmodModePattern = regexp.MustCompile(`^0?[0-7]{3}$`)

type archiveDownloadRequest struct {
	BaseDir string   `json:"base_dir"`
	Paths   []string `json:"paths"`
}

// ArchiveDownload streams a tar.gz produced on the target host directly to the
// browser. No temporary archive is written on the client or target machine.
func (h *SFTPHandler) ArchiveDownload(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	var req archiveDownloadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	baseDir, err := cleanRemoteAbsolute(req.BaseDir, "base_dir")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Paths) == 0 {
		writeError(c, http.StatusBadRequest, "请选择至少一个文件或目录")
		return
	}
	if len(req.Paths) > 1000 {
		writeError(c, http.StatusBadRequest, "单次最多打包 1000 项")
		return
	}
	items := make([]string, 0, len(req.Paths))
	for _, item := range req.Paths {
		item = strings.TrimSpace(item)
		if err := validateArchiveItem(item); err != nil {
			writeError(c, http.StatusBadRequest, err.Error())
			return
		}
		items = append(items, item)
	}

	_, sshClient, release, err := h.Pool.GetSSH(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	session, err := sshClient.NewSession()
	if err != nil {
		writeError(c, http.StatusBadGateway, "创建打包会话失败: "+err.Error())
		return
	}
	defer session.Close()

	stdout, err := session.StdoutPipe()
	if err != nil {
		writeError(c, http.StatusBadGateway, "打开打包输出流失败")
		return
	}
	var stderr bytes.Buffer
	session.Stderr = &stderr

	args := []string{"tar", "-czf", "-", "-C", service.ShellQuote(baseDir)}
	for _, item := range items {
		args = append(args, service.ShellQuote(item))
	}
	command := strings.Join(args, " ")
	if err := session.Start(command); err != nil {
		writeError(c, http.StatusBadGateway, "启动远程 tar 失败: "+err.Error())
		return
	}

	// Read the first chunk before committing response headers so an immediate
	// tar failure can still produce a JSON error instead of a corrupt download.
	// The read is bounded: a hung remote tar must not wedge the handler.
	firstChunk := make([]byte, 32*1024)
	type readResult struct {
		n   int
		err error
	}
	readCh := make(chan readResult, 1)
	go func() {
		n, err := stdout.Read(firstChunk)
		readCh <- readResult{n: n, err: err}
	}()
	var n int
	var readErr error
	select {
	case got := <-readCh:
		n, readErr = got.n, got.err
	case <-time.After(60 * time.Second):
		_ = session.Close()
		writeError(c, http.StatusGatewayTimeout, "远程打包超时（60 秒无数据）")
		return
	case <-c.Request.Context().Done():
		_ = session.Close()
		return
	}
	if n == 0 {
		waitErr := session.Wait()
		message := strings.TrimSpace(stderr.String())
		if message == "" && waitErr != nil {
			message = waitErr.Error()
		}
		if message == "" {
			message = "远程打包没有返回数据"
		}
		writeError(c, http.StatusBadGateway, message)
		return
	}

	filename := fmt.Sprintf("airconnector-archive-%s.tar.gz", time.Now().Format("20060102-150405"))
	c.Header("Content-Type", "application/gzip")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Status(http.StatusOK)
	if _, err := c.Writer.Write(firstChunk[:n]); err != nil {
		return
	}
	if readErr == nil {
		if _, err := io.Copy(c.Writer, stdout); err != nil {
			log.Printf("archive stream interrupted: %v", err)
			return
		}
	}
	if waitErr := session.Wait(); waitErr != nil {
		log.Printf("remote tar failed after stream start: %v (%s)", waitErr, strings.TrimSpace(stderr.String()))
	}
}

type extractRequest struct {
	Path      string `json:"path"`
	TargetDir string `json:"target_dir"`
}

func (h *SFTPHandler) Extract(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	var req extractRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	archivePath, err := cleanRemoteAbsolute(req.Path, "path")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	targetDir := strings.TrimSpace(req.TargetDir)
	if targetDir == "" {
		targetDir = path.Dir(archivePath)
	}
	targetDir, err = cleanRemoteAbsolute(targetDir, "target_dir")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}

	lower := strings.ToLower(archivePath)
	var command string
	switch {
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		command = "tar -xzf " + service.ShellQuote(archivePath) + " -C " + service.ShellQuote(targetDir)
	case strings.HasSuffix(lower, ".tar"):
		command = "tar -xf " + service.ShellQuote(archivePath) + " -C " + service.ShellQuote(targetDir)
	case strings.HasSuffix(lower, ".zip"):
		command = "unzip -oq " + service.ShellQuote(archivePath) + " -d " + service.ShellQuote(targetDir)
	default:
		writeError(c, http.StatusBadRequest, "仅支持 .tar.gz、.tgz、.tar 和 .zip 文件")
		return
	}

	client, sshClient, release, err := h.Pool.GetSSH(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()
	if err := client.MkdirAll(targetDir); err != nil {
		writeSFTPError(c, err)
		return
	}

	output, err := service.ExecSSH(c.Request.Context(), sshClient, command, 5*time.Minute)
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		writeError(c, http.StatusBadGateway, "解压失败: "+message)
		return
	}
	result := strings.TrimSpace(string(output))
	if len(result) > 4096 {
		result = result[:4096] + "…"
	}
	c.JSON(http.StatusOK, gin.H{
		"message":    "解压完成",
		"target_dir": targetDir,
		"output":     result,
	})
}

type chmodRequest struct {
	Path      string `json:"path"`
	Mode      string `json:"mode"`
	Recursive bool   `json:"recursive"`
}

func (h *SFTPHandler) Chmod(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	var req chmodRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	target, err := cleanRemoteAbsolute(req.Path, "path")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	mode := strings.TrimSpace(req.Mode)
	if !chmodModePattern.MatchString(mode) {
		writeError(c, http.StatusBadRequest, "权限必须为三位八进制数或 0 前缀的四位八进制数，例如 755 或 0755")
		return
	}
	if len(mode) == 4 {
		mode = mode[1:]
	}
	perm, err := strconv.ParseUint(mode, 8, 32)
	if err != nil || perm > 0o777 {
		writeError(c, http.StatusBadRequest, "无效的权限值")
		return
	}

	client, sshClient, release, err := h.Pool.GetSSH(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	if req.Recursive {
		info, err := client.Stat(target)
		if err != nil {
			writeSFTPError(c, err)
			return
		}
		if !info.IsDir() {
			writeError(c, http.StatusBadRequest, "递归修改权限仅适用于目录")
			return
		}
		command := "chmod -R " + mode + " " + service.ShellQuote(target)
		output, err := service.ExecSSH(c.Request.Context(), sshClient, command, 2*time.Minute)
		if err != nil {
			message := strings.TrimSpace(string(output))
			if message == "" {
				message = err.Error()
			}
			writeError(c, http.StatusBadGateway, "递归修改权限失败: "+message)
			return
		}
	} else if err := client.Chmod(target, os.FileMode(perm)); err != nil {
		writeSFTPError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":   "权限已修改",
		"path":      target,
		"mode":      "0" + mode,
		"recursive": req.Recursive,
	})
}

func cleanRemoteAbsolute(raw, field string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%s 不能为空", field)
	}
	if strings.ContainsAny(raw, "\x00\r\n") {
		return "", fmt.Errorf("%s 包含非法字符", field)
	}
	if !path.IsAbs(raw) {
		return "", fmt.Errorf("%s 必须是绝对路径", field)
	}
	return path.Clean(raw), nil
}

func validateArchiveItem(item string) error {
	if item == "" {
		return fmt.Errorf("打包项不能为空")
	}
	if len(item) > 255 || strings.ContainsAny(item, "/\\\x00\r\n") || strings.HasPrefix(item, "-") {
		return fmt.Errorf("非法的打包项: %s", item)
	}
	if item == "." || item == ".." {
		return fmt.Errorf("非法的打包项: %s", item)
	}
	return nil
}
