package handler

import (
	"context"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"airconnector/internal/service"
)

const (
	maxPreviewFileSize = 10 * 1024 * 1024
	maxSearchResults   = 200
	maxSearchQuery     = 256
)

type remoteSearchRequest struct {
	BaseDir    string `json:"base_dir"`
	Query      string `json:"query"`
	Mode       string `json:"mode"`
	MaxResults int    `json:"max_results"`
}

type remoteSearchResult struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Preview string `json:"preview"`
	IsDir   bool   `json:"is_dir"`
}

func (h *SFTPHandler) Search(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	var req remoteSearchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	baseDir, err := cleanRemoteAbsolute(req.BaseDir, "base_dir")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		writeError(c, http.StatusBadRequest, "检索关键词不能为空")
		return
	}
	if len([]rune(query)) > maxSearchQuery || strings.ContainsAny(query, "\x00\r\n") {
		writeError(c, http.StatusBadRequest, "检索关键词过长或包含非法字符")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "filename" && mode != "content" {
		writeError(c, http.StatusBadRequest, "mode 必须为 filename 或 content")
		return
	}
	maxResults := req.MaxResults
	if maxResults <= 0 {
		maxResults = 100
	}
	if maxResults > maxSearchResults {
		maxResults = maxSearchResults
	}

	_, sshClient, release, err := h.Pool.GetSSH(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	var command string
	switch mode {
	case "filename":
		pattern := "*" + escapeFindPattern(query) + "*"
		command = "find " + service.ShellQuote(baseDir) +
			" -maxdepth 5 -iname " + service.ShellQuote(pattern) +
			" -printf '%y\\t%p\\n' 2>/dev/null | head -n " + strconv.Itoa(maxResults)
	case "content":
		command = "grep -rnI --max-count=5 -F -- " + service.ShellQuote(query) + " " +
			service.ShellQuote(baseDir) + " 2>/dev/null | head -n " + strconv.Itoa(maxResults)
	}

	execCtx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	output, execErr := service.ExecSSH(execCtx, sshClient, command, 10*time.Second)
	if execCtx.Err() == context.DeadlineExceeded {
		writeError(c, http.StatusGatewayTimeout, "检索超时（10 秒），请缩小检索范围")
		return
	}
	results := make([]remoteSearchResult, 0)
	if len(output) > 0 {
		for _, line := range strings.Split(strings.TrimRight(string(output), "\n"), "\n") {
			if line == "" {
				continue
			}
			if mode == "filename" {
				parts := strings.SplitN(line, "\t", 2)
				if len(parts) != 2 || parts[1] == "" {
					continue
				}
				results = append(results, remoteSearchResult{
					Path:  parts[1],
					IsDir: parts[0] == "d",
				})
			} else {
				parts := strings.SplitN(line, ":", 3)
				if len(parts) < 2 || parts[0] == "" {
					continue
				}
				lineNumber, _ := strconv.Atoi(parts[1])
				preview := ""
				if len(parts) == 3 {
					preview = truncateRunes(strings.TrimSpace(parts[2]), 300)
				}
				results = append(results, remoteSearchResult{
					Path:    parts[0],
					Line:    lineNumber,
					Preview: preview,
				})
			}
			if len(results) >= maxResults {
				break
			}
		}
	}
	// grep exits with status 1 when there are simply no matches; the empty
	// result array is the correct user-facing response in that case.
	_ = execErr
	c.JSON(http.StatusOK, results)
}

func (h *SFTPHandler) Raw(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	target, err := cleanRemoteAbsolute(c.Query("path"), "path")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	client, release, err := h.Pool.Get(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	info, err := client.Stat(target)
	if err != nil {
		writeSFTPError(c, err)
		return
	}
	if info.IsDir() {
		writeError(c, http.StatusBadRequest, "目录不能预览")
		return
	}
	if info.Size() > maxPreviewFileSize {
		writeError(c, http.StatusRequestEntityTooLarge, "文件超过 10 MB，请下载后查看")
		return
	}
	file, err := client.Open(target)
	if err != nil {
		writeSFTPError(c, err)
		return
	}
	defer file.Close()

	name := path.Base(target)
	contentType := previewContentType(name)
	c.Header("Content-Type", contentType)
	c.Header("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Length", strconv.FormatInt(info.Size(), 10))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Status(http.StatusOK)
	if _, err := io.Copy(c.Writer, file); err != nil {
		// Headers are already committed; the client will see a truncated body.
		return
	}
}

// previewContentType only returns inline-safe content types. Unknown or
// active-content extensions (html, svg) intentionally fall back to a
// downloadable octet-stream so remote-host-controlled files can never be
// rendered as active content on this origin.
func previewContentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".md", ".markdown":
		return "text/markdown; charset=utf-8"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".txt", ".log", ".conf", ".ini", ".yaml", ".yml", ".json", ".xml":
		return "text/plain; charset=utf-8"
	}
	return "application/octet-stream"
}

func escapeFindPattern(value string) string {
	var builder strings.Builder
	for _, char := range value {
		switch char {
		case '\\', '*', '?', '[':
			builder.WriteByte('\\')
		}
		builder.WriteRune(char)
	}
	return builder.String()
}

func truncateRunes(value string, maximum int) string {
	runes := []rune(value)
	if len(runes) <= maximum {
		return value
	}
	return string(runes[:maximum]) + "…"
}
