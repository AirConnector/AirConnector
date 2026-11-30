package handler

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"airconnector/internal/auth"
	"airconnector/internal/middleware"
	"airconnector/internal/model"
)

type AuthHandler struct {
	DB  *sql.DB
	JWT *auth.JWTManager
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请输入用户名和密码")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" || req.Password == "" {
		writeError(c, http.StatusBadRequest, "请输入用户名和密码")
		return
	}

	var user model.User
	var disabled int
	err := h.DB.QueryRow(`
		SELECT id, username, password_hash, role, disabled, created_at, updated_at
		FROM users WHERE username = ?`, req.Username,
	).Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Role, &disabled, &user.CreatedAt, &user.UpdatedAt)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
		writeError(c, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	if disabled != 0 {
		writeError(c, http.StatusForbidden, "该账号已被禁用")
		return
	}
	user.Disabled = false

	token, expiresAt, err := h.JWT.Issue(user)
	if err != nil {
		writeInternalError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":      token,
		"expires_at": expiresAt,
		"user": gin.H{
			"id":       user.ID,
			"username": user.Username,
			"role":     user.Role,
		},
	})
}

func (h *AuthHandler) Me(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "请先登录")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"id":         user.ID,
		"username":   user.Username,
		"role":       user.Role,
		"created_at": user.CreatedAt,
	})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	user := currentUser(c)
	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if req.CurrentPassword == "" || req.NewPassword == "" {
		writeError(c, http.StatusBadRequest, "当前密码和新密码不能为空")
		return
	}
	if len(req.NewPassword) < 6 {
		writeError(c, http.StatusBadRequest, "新密码至少需要 6 个字符")
		return
	}
	if req.CurrentPassword == req.NewPassword {
		writeError(c, http.StatusBadRequest, "新密码不能与当前密码相同")
		return
	}

	var hash string
	if err := h.DB.QueryRow("SELECT password_hash FROM users WHERE id = ?", user.ID).Scan(&hash); err != nil {
		writeInternalError(c, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.CurrentPassword)) != nil {
		writeError(c, http.StatusBadRequest, "当前密码不正确")
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if _, err := h.DB.Exec(
		"UPDATE users SET password_hash = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		string(newHash), user.ID,
	); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "密码已更新"})
}
