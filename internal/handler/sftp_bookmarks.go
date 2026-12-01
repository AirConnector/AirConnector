package handler

import (
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"airconnector/internal/model"
)

type bookmarkRequest struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (h *SFTPHandler) ListBookmarks(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	rows, err := h.DB.Query(`
		SELECT id, user_id, host_id, name, path, created_at
		FROM sftp_bookmarks WHERE user_id = ? AND host_id = ?
		ORDER BY name ASC, id ASC`, userID, host.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer rows.Close()

	bookmarks := make([]model.SFTPBookmark, 0)
	for rows.Next() {
		var bookmark model.SFTPBookmark
		if err := rows.Scan(&bookmark.ID, &bookmark.UserID, &bookmark.HostID, &bookmark.Name, &bookmark.Path, &bookmark.CreatedAt); err != nil {
			writeInternalError(c, err)
			return
		}
		bookmarks = append(bookmarks, bookmark)
	}
	if err := rows.Err(); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, bookmarks)
}

func (h *SFTPHandler) CreateBookmark(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	var req bookmarkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	bookmarkPath, err := cleanRemoteAbsolute(req.Path, "path")
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	if len(bookmarkPath) > 4096 {
		writeError(c, http.StatusBadRequest, "书签路径过长")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = path.Base(bookmarkPath)
		if name == "/" || name == "." {
			name = "根目录"
		}
	}
	if len([]rune(name)) > 120 || strings.ContainsAny(name, "\x00\r\n") {
		writeError(c, http.StatusBadRequest, "书签名称格式不正确")
		return
	}
	result, err := h.DB.Exec(`
		INSERT INTO sftp_bookmarks (user_id, host_id, name, path)
		VALUES (?, ?, ?, ?)`, userID, host.ID, name, bookmarkPath)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique constraint") {
			writeError(c, http.StatusConflict, "该目录已收藏")
			return
		}
		writeInternalError(c, err)
		return
	}
	id, _ := result.LastInsertId()
	var bookmark model.SFTPBookmark
	if err := h.DB.QueryRow(`
		SELECT id, user_id, host_id, name, path, created_at
		FROM sftp_bookmarks WHERE id = ? AND user_id = ?`, id, userID,
	).Scan(&bookmark.ID, &bookmark.UserID, &bookmark.HostID, &bookmark.Name, &bookmark.Path, &bookmark.CreatedAt); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusCreated, bookmark)
}

func (h *SFTPHandler) DeleteBookmark(c *gin.Context) {
	host, userID, ok := h.ownedHost(c)
	if !ok {
		return
	}
	bookmarkID, err := strconv.ParseInt(c.Param("bookmarkId"), 10, 64)
	if err != nil || bookmarkID <= 0 {
		writeError(c, http.StatusBadRequest, "无效的书签 ID")
		return
	}
	result, err := h.DB.Exec(`
		DELETE FROM sftp_bookmarks WHERE id = ? AND user_id = ? AND host_id = ?`,
		bookmarkID, userID, host.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(c, http.StatusNotFound, "书签不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "书签已删除"})
}
