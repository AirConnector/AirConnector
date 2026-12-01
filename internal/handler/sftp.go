package handler

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"airconnector/internal/model"
	"airconnector/internal/service"
)

const maxEditableFileSize = 5 * 1024 * 1024

type SFTPHandler struct {
	DB        *sql.DB
	SSH       *service.SSHClient
	Pool      *service.SFTPPool
	Transfers *service.ServerTransferManager
}

type fileEntry struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Mode      string    `json:"mode"`
	ModTime   time.Time `json:"mod_time"`
	IsDir     bool      `json:"is_dir"`
	IsSymlink bool      `json:"is_symlink"`
}

func (h *SFTPHandler) List(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	client, release, err := h.Pool.Get(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	dir := strings.TrimSpace(c.Query("path"))
	if dir == "" {
		dir = "."
	}
	resolved, err := client.RealPath(dir)
	if err != nil {
		writeSFTPError(c, err)
		return
	}
	entries, err := client.ReadDir(resolved)
	if err != nil {
		writeSFTPError(c, err)
		return
	}

	showHidden, _ := strconv.ParseBool(c.DefaultQuery("show_hidden", "false"))
	files := make([]fileEntry, 0, len(entries))
	for _, entry := range entries {
		if !showHidden && strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		files = append(files, fileEntry{
			Name:      entry.Name(),
			Path:      path.Join(resolved, entry.Name()),
			Size:      entry.Size(),
			Mode:      fmt.Sprintf("%04o", entry.Mode().Perm()),
			ModTime:   entry.ModTime(),
			IsDir:     entry.IsDir(),
			IsSymlink: entry.Mode()&os.ModeSymlink != 0,
		})
	}

	sortEntries(files, c.DefaultQuery("sort", "name"), c.DefaultQuery("order", "asc"))
	c.JSON(http.StatusOK, gin.H{
		"path":    resolved,
		"entries": files,
	})
}

func (h *SFTPHandler) Mkdir(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	req.Path = strings.TrimSpace(req.Path)
	if req.Path == "" || strings.ContainsRune(req.Path, 0) {
		writeError(c, http.StatusBadRequest, "路径不能为空")
		return
	}

	client, release, err := h.Pool.Get(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	if err := client.MkdirAll(req.Path); err != nil {
		writeSFTPError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "目录已创建", "path": path.Clean(req.Path)})
}

func (h *SFTPHandler) Rename(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	var req struct {
		OldPath string `json:"old_path"`
		NewPath string `json:"new_path"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	req.OldPath = strings.TrimSpace(req.OldPath)
	req.NewPath = strings.TrimSpace(req.NewPath)
	if req.OldPath == "" || req.NewPath == "" {
		writeError(c, http.StatusBadRequest, "原路径和新路径不能为空")
		return
	}
	if path.Clean(req.OldPath) == "/" || path.Clean(req.OldPath) == "." {
		writeError(c, http.StatusBadRequest, "不能重命名该目录")
		return
	}

	client, release, err := h.Pool.Get(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	if err := client.Rename(req.OldPath, req.NewPath); err != nil {
		writeSFTPError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已重命名", "path": path.Clean(req.NewPath)})
}

func (h *SFTPHandler) Remove(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	target := strings.TrimSpace(c.Query("path"))
	if target == "" {
		writeError(c, http.StatusBadRequest, "路径不能为空")
		return
	}
	if path.Clean(target) == "/" || path.Clean(target) == "." {
		writeError(c, http.StatusBadRequest, "不能删除该目录")
		return
	}

	client, release, err := h.Pool.Get(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	if err := client.RemoveAll(target); err != nil {
		writeSFTPError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已删除"})
}

func (h *SFTPHandler) Read(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	target := strings.TrimSpace(c.Query("path"))
	if target == "" {
		writeError(c, http.StatusBadRequest, "路径不能为空")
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
		writeError(c, http.StatusBadRequest, "不能在线编辑目录")
		return
	}
	if info.Size() > maxEditableFileSize {
		writeError(c, http.StatusRequestEntityTooLarge, "文件超过 5 MB，请下载后编辑")
		return
	}

	file, err := client.Open(target)
	if err != nil {
		writeSFTPError(c, err)
		return
	}
	defer file.Close()

	content, err := io.ReadAll(io.LimitReader(file, maxEditableFileSize+1))
	if err != nil {
		writeSFTPError(c, err)
		return
	}
	if len(content) > maxEditableFileSize {
		writeError(c, http.StatusRequestEntityTooLarge, "文件超过 5 MB，请下载后编辑")
		return
	}
	if isBinaryContent(content) {
		writeError(c, http.StatusUnsupportedMediaType, "该文件包含二进制内容，请下载后编辑")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"path":    target,
		"content": string(content),
		"size":    len(content),
		"mode":    fmt.Sprintf("%04o", info.Mode().Perm()),
	})
}

func (h *SFTPHandler) Write(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	req.Path = strings.TrimSpace(req.Path)
	if req.Path == "" {
		writeError(c, http.StatusBadRequest, "路径不能为空")
		return
	}
	if len(req.Content) > maxEditableFileSize {
		writeError(c, http.StatusRequestEntityTooLarge, "内容超过 5 MB，无法在线保存")
		return
	}

	client, release, err := h.Pool.Get(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	info, err := client.Stat(req.Path)
	if err != nil {
		writeSFTPError(c, err)
		return
	}
	if info.IsDir() {
		writeError(c, http.StatusBadRequest, "不能写入目录")
		return
	}

	file, err := client.OpenFile(req.Path, os.O_WRONLY|os.O_TRUNC)
	if err != nil {
		writeSFTPError(c, err)
		return
	}
	_, writeErr := io.WriteString(file, req.Content)
	closeErr := file.Close()
	if writeErr != nil {
		writeSFTPError(c, writeErr)
		return
	}
	if closeErr != nil {
		writeSFTPError(c, closeErr)
		return
	}
	// Truncating normally preserves mode; make it explicit for servers that
	// do not implement that behavior consistently.
	_ = client.Chmod(req.Path, info.Mode().Perm())

	c.JSON(http.StatusOK, gin.H{"message": "已保存", "path": req.Path, "size": len(req.Content)})
}

func (h *SFTPHandler) Upload(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}

	reader, err := c.Request.MultipartReader()
	if err != nil {
		writeError(c, http.StatusBadRequest, "请求必须为 multipart/form-data")
		return
	}

	client, release, err := h.Pool.Get(c.Request.Context(), userID, host)
	if err != nil {
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer release()

	targetDir := strings.TrimSpace(c.Query("target_dir"))
	relativePath := ""
	uploadedPath := ""
	var uploadedSize int64
	foundFile := false

	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeError(c, http.StatusBadRequest, "读取上传数据失败")
			return
		}

		switch part.FormName() {
		case "target_dir":
			value, _ := io.ReadAll(io.LimitReader(part, 16*1024))
			targetDir = strings.TrimSpace(string(value))
		case "relative_path":
			value, _ := io.ReadAll(io.LimitReader(part, 16*1024))
			relativePath = strings.TrimSpace(string(value))
		case "file":
			if foundFile {
				_ = part.Close()
				writeError(c, http.StatusBadRequest, "每次请求只能上传一个文件")
				return
			}
			if targetDir == "" {
				_ = part.Close()
				writeError(c, http.StatusBadRequest, "target_dir 字段必须位于 file 之前")
				return
			}
			safeRelative, err := sanitizeRelativePath(relativePath)
			if err != nil {
				_ = part.Close()
				writeError(c, http.StatusBadRequest, err.Error())
				return
			}
			if safeRelative == "" {
				safeRelative = sanitizeFilename(part.FileName())
			}
			if safeRelative == "" {
				_ = part.Close()
				writeError(c, http.StatusBadRequest, "文件名不能为空")
				return
			}
			if strings.ContainsRune(targetDir, 0) {
				_ = part.Close()
				writeError(c, http.StatusBadRequest, "目标目录格式不正确")
				return
			}

			fullPath := path.Join(path.Clean(targetDir), safeRelative)
			if fullPath == "/" || fullPath == "." {
				_ = part.Close()
				writeError(c, http.StatusBadRequest, "目标路径不合法")
				return
			}
			if err := client.MkdirAll(path.Dir(fullPath)); err != nil {
				_ = part.Close()
				writeSFTPError(c, err)
				return
			}

			// Only brand-new files get the 0644 default: overwriting must not
			// widen permissions of existing remote files such as private keys.
			isNewFile := true
			if existing, statErr := client.Stat(fullPath); statErr == nil && existing != nil {
				isNewFile = false
			}

			file, err := client.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
			if err != nil {
				_ = part.Close()
				writeSFTPError(c, err)
				return
			}
			if isNewFile {
				_ = file.Chmod(0o644)
			}
			written, copyErr := io.Copy(file, part)
			closeErr := file.Close()
			_ = part.Close()
			if copyErr != nil {
				writeSFTPError(c, copyErr)
				return
			}
			if closeErr != nil {
				writeSFTPError(c, closeErr)
				return
			}
			uploadedPath = fullPath
			uploadedSize = written
			foundFile = true
		default:
			_, _ = io.Copy(io.Discard, part)
		}
		_ = part.Close()
	}

	if !foundFile {
		writeError(c, http.StatusBadRequest, "缺少 file 字段")
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"message": "上传完成",
		"path":    uploadedPath,
		"size":    uploadedSize,
	})
}

func (h *SFTPHandler) Download(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	target := strings.TrimSpace(c.Query("path"))
	if target == "" {
		writeError(c, http.StatusBadRequest, "路径不能为空")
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
		writeError(c, http.StatusBadRequest, "暂不支持直接下载目录")
		return
	}
	file, err := client.Open(target)
	if err != nil {
		writeSFTPError(c, err)
		return
	}
	defer file.Close()

	name := path.Base(target)
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), file)
}

func (h *SFTPHandler) ownedHost(c *gin.Context) (model.Host, int64, bool) {
	id, err := strconv.ParseInt(c.Param("hostId"), 10, 64)
	if err != nil || id <= 0 {
		writeError(c, http.StatusBadRequest, "无效的主机 ID")
		return model.Host{}, 0, false
	}
	user := currentUser(c)
	host, err := h.SSH.LoadHost(user.ID, id)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return model.Host{}, 0, false
		}
		writeInternalError(c, err)
		return model.Host{}, 0, false
	}
	return host, user.ID, true
}

func writeSFTPError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, os.ErrNotExist):
		status = http.StatusNotFound
	case errors.Is(err, os.ErrPermission):
		status = http.StatusForbidden
	}
	writeError(c, status, strings.TrimSpace(err.Error()))
}

func isBinaryContent(content []byte) bool {
	limit := len(content)
	if limit > 512 {
		limit = 512
	}
	for _, b := range content[:limit] {
		if b == 0 {
			return true
		}
	}
	return false
}

func sanitizeRelativePath(raw string) (string, error) {
	raw = strings.ReplaceAll(raw, "\\", "/")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("文件名格式不正确")
	}
	segments := make([]string, 0)
	for _, segment := range strings.Split(raw, "/") {
		if segment == "" || segment == "." {
			continue
		}
		if segment == ".." {
			return "", errors.New("上传路径不能包含 ..")
		}
		segments = append(segments, segment)
	}
	return strings.Join(segments, "/"), nil
}

func sanitizeFilename(raw string) string {
	raw = strings.ReplaceAll(raw, "\\", "/")
	raw = path.Base(raw)
	if raw == "." || raw == "/" || raw == "" || strings.ContainsRune(raw, 0) {
		return ""
	}
	if raw == ".." {
		return ""
	}
	return raw
}

func sortEntries(entries []fileEntry, sortBy, order string) {
	desc := order == "desc"
	sort.SliceStable(entries, func(i, j int) bool {
		// Directories stay grouped before files for predictable navigation.
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		cmp := 0
		switch sortBy {
		case "size":
			if entries[i].Size < entries[j].Size {
				cmp = -1
			} else if entries[i].Size > entries[j].Size {
				cmp = 1
			}
		case "mod_time":
			if entries[i].ModTime.Before(entries[j].ModTime) {
				cmp = -1
			} else if entries[i].ModTime.After(entries[j].ModTime) {
				cmp = 1
			}
		default:
			left := strings.ToLower(entries[i].Name)
			right := strings.ToLower(entries[j].Name)
			if left < right {
				cmp = -1
			} else if left > right {
				cmp = 1
			}
		}
		if cmp == 0 {
			return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
}
