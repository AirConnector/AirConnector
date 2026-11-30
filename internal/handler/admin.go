package handler

import (
	"database/sql"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

type VersionInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"build_time"`
}

type AdminHandler struct {
	DB   *sql.DB
	Info VersionInfo
}

func (h *AdminHandler) Version(c *gin.Context) {
	c.JSON(http.StatusOK, h.Info)
}

// Backup creates a transactionally consistent SQLite snapshot with VACUUM INTO
// and streams it to the browser. The temporary snapshot is removed afterwards.
func (h *AdminHandler) Backup(c *gin.Context) {
	tempDir, err := os.MkdirTemp("", "airconnector-backup-*")
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer os.RemoveAll(tempDir)

	snapshotPath := filepath.Join(tempDir, "snapshot.db")
	quoted := "'" + strings.ReplaceAll(snapshotPath, "'", "''") + "'"
	if _, err := h.DB.Exec("VACUUM INTO " + quoted); err != nil {
		writeInternalError(c, fmt.Errorf("create sqlite snapshot: %w", err))
		return
	}

	file, err := os.Open(snapshotPath)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeInternalError(c, err)
		return
	}

	filename := fmt.Sprintf("airconnector-backup-%s.db", time.Now().Format("20060102-150405"))
	c.Header("Content-Type", "application/vnd.sqlite3")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, filename, info.ModTime(), file)
}
