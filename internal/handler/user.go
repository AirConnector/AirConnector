package handler

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

type UserHandler struct {
	DB   *sql.DB
	Hub  UserSessionTearer
	Pool UserPoolInvalidator
}

// UserSessionTearer is satisfied by *service.SessionHub.
type UserSessionTearer interface {
	CloseByUser(userID int64) int
}

// UserPoolInvalidator is satisfied by *service.SFTPPool.
type UserPoolInvalidator interface {
	InvalidateUser(userID int64)
}

// revokeRuntimeAccess tears down live SSH sessions and pooled SFTP
// connections after an account is disabled or deleted.
func (h *UserHandler) revokeRuntimeAccess(userID int64) {
	if h.Hub != nil {
		h.Hub.CloseByUser(userID)
	}
	if h.Pool != nil {
		h.Pool.InvalidateUser(userID)
	}
}

type userResponse struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	Disabled  bool      `json:"disabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (h *UserHandler) List(c *gin.Context) {
	rows, err := h.DB.Query(`
		SELECT id, username, role, disabled, created_at, updated_at
		FROM users ORDER BY id ASC`)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer rows.Close()

	users := make([]userResponse, 0)
	for rows.Next() {
		var u userResponse
		var disabled int
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &disabled, &u.CreatedAt, &u.UpdatedAt); err != nil {
			writeInternalError(c, err)
			return
		}
		u.Disabled = disabled != 0
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, users)
}

type createUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

func (h *UserHandler) Create(c *gin.Context) {
	var req createUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if len(req.Username) < 3 || len(req.Username) > 64 {
		writeError(c, http.StatusBadRequest, "用户名长度需为 3-64 个字符")
		return
	}
	if len(req.Password) < 6 {
		writeError(c, http.StatusBadRequest, "密码至少需要 6 个字符")
		return
	}
	if req.Role == "" {
		req.Role = "user"
	}
	if req.Role != "admin" && req.Role != "user" {
		writeError(c, http.StatusBadRequest, "无效的角色")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	result, err := h.DB.Exec(
		"INSERT INTO users (username, password_hash, role) VALUES (?, ?, ?)",
		req.Username, string(hash), req.Role,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			writeError(c, http.StatusConflict, "用户名已存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	id, _ := result.LastInsertId()
	c.JSON(http.StatusCreated, gin.H{"id": id, "message": "用户已创建"})
}

type updateUserRequest struct {
	Role     string `json:"role"`
	Disabled *bool  `json:"disabled"`
}

func (h *UserHandler) Update(c *gin.Context) {
	targetID, ok := pathID(c)
	if !ok {
		return
	}
	me := currentUser(c)

	var req updateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if req.Role != "" && req.Role != "admin" && req.Role != "user" {
		writeError(c, http.StatusBadRequest, "无效的角色")
		return
	}
	if targetID == me.ID && req.Disabled != nil && *req.Disabled {
		writeError(c, http.StatusBadRequest, "不能禁用当前登录账号")
		return
	}

	var targetRole string
	var targetDisabled int
	if err := h.DB.QueryRow("SELECT role, disabled FROM users WHERE id = ?", targetID).Scan(&targetRole, &targetDisabled); err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "用户不存在")
			return
		}
		writeInternalError(c, err)
		return
	}

	newRole := targetRole
	if req.Role != "" {
		newRole = req.Role
	}
	newDisabled := targetDisabled != 0
	if req.Disabled != nil {
		newDisabled = *req.Disabled
	}

	// Never remove the final usable administrator.
	if targetRole == "admin" && (newRole != "admin" || newDisabled) {
		var adminCount int
		if err := h.DB.QueryRow(
			"SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0 AND id <> ?", targetID,
		).Scan(&adminCount); err != nil {
			writeInternalError(c, err)
			return
		}
		if adminCount == 0 {
			writeError(c, http.StatusBadRequest, "至少需要保留一个可用的管理员")
			return
		}
	}

	disabledInt := 0
	if newDisabled {
		disabledInt = 1
	}
	if _, err := h.DB.Exec(
		"UPDATE users SET role = ?, disabled = ?, token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		newRole, disabledInt, targetID,
	); err != nil {
		writeInternalError(c, err)
		return
	}
	if newDisabled {
		h.revokeRuntimeAccess(targetID)
	}
	c.JSON(http.StatusOK, gin.H{"message": "用户已更新"})
}

type resetPasswordRequest struct {
	NewPassword string `json:"new_password"`
}

func (h *UserHandler) ResetPassword(c *gin.Context) {
	targetID, ok := pathID(c)
	if !ok {
		return
	}
	var req resetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if len(req.NewPassword) < 6 {
		writeError(c, http.StatusBadRequest, "密码至少需要 6 个字符")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	result, err := h.DB.Exec(
		"UPDATE users SET password_hash = ?, token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		string(hash), targetID,
	)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(c, http.StatusNotFound, "用户不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "密码已重置，该用户已登录的会话将强制下线"})
}

func (h *UserHandler) Delete(c *gin.Context) {
	targetID, ok := pathID(c)
	if !ok {
		return
	}
	me := currentUser(c)
	if targetID == me.ID {
		writeError(c, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}

	var role string
	var disabled int
	if err := h.DB.QueryRow("SELECT role, disabled FROM users WHERE id = ?", targetID).Scan(&role, &disabled); err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "用户不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	if role == "admin" && disabled == 0 {
		var adminCount int
		if err := h.DB.QueryRow(
			"SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0 AND id <> ?", targetID,
		).Scan(&adminCount); err != nil {
			writeInternalError(c, err)
			return
		}
		if adminCount == 0 {
			writeError(c, http.StatusBadRequest, "至少需要保留一个可用的管理员")
			return
		}
	}

	if _, err := h.DB.Exec("DELETE FROM users WHERE id = ?", targetID); err != nil {
		writeInternalError(c, err)
		return
	}
	h.revokeRuntimeAccess(targetID)
	c.JSON(http.StatusOK, gin.H{"message": "用户已删除"})
}
