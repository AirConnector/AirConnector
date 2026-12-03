package handler

import (
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"airconnector/internal/auth"
	"airconnector/internal/config"
	"airconnector/internal/middleware"
	"airconnector/internal/model"
)

type AuthHandler struct {
	DB      *sql.DB
	JWT     *auth.JWTManager
	Limiter *auth.LoginLimiter
	Tickets *auth.TicketManager
	// AuthMode is the configured authentication mode ("single" or "multi").
	// It is surfaced through /api/auth/mode so the UI can hide multi-user
	// features without probing admin-only endpoints.
	AuthMode string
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

	clientIP := c.ClientIP()
	if locked, retryAfter := h.Limiter.Check(req.Username, clientIP); locked {
		writeLoginCooldown(c, retryAfter)
		return
	}

	var user model.User
	var disabled int
	err := h.DB.QueryRow(`
		SELECT id, username, password_hash, role, disabled, token_version, created_at, updated_at
		FROM users WHERE username = ?`, req.Username,
	).Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Role, &disabled, &user.TokenVersion, &user.CreatedAt, &user.UpdatedAt)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
		locked, retryAfter, remaining := h.Limiter.RecordFailure(req.Username, clientIP)
		if locked {
			writeLoginCooldown(c, retryAfter)
			return
		}
		message := "用户名或密码错误"
		if remaining > 0 {
			message = fmt.Sprintf("%s，还可尝试 %d 次", message, remaining)
		}
		writeError(c, http.StatusUnauthorized, message)
		return
	}

	h.Limiter.Reset(req.Username, clientIP)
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
		"auth_mode":  h.effectiveMode(),
	})
}

func (h *AuthHandler) effectiveMode() string {
	if h.AuthMode == "" {
		return config.AuthModeSingle
	}
	return h.AuthMode
}

// AuthMode reports the configured authentication mode so the UI can hide
// multi-user entry points in single-user deployments.
func (h *AuthHandler) GetAuthMode(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"mode": h.effectiveMode()})
}

// IssueTicket exchanges the bearer JWT for a single-use, short-lived ticket
// that the browser can put in a WebSocket or download URL. The long-lived JWT
// itself never appears in a URL.
func (h *AuthHandler) IssueTicket(c *gin.Context) {
	if h.Tickets == nil {
		writeError(c, http.StatusInternalServerError, "一次性凭据服务不可用")
		return
	}
	user := currentUser(c)
	ticket, expiresAt, err := h.Tickets.Issue(user.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ticket":     ticket,
		"expires_at": expiresAt,
		"uid":        user.ID,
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
		"UPDATE users SET password_hash = ?, token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
		string(newHash), user.ID,
	); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "密码已更新，其他已登录会话将强制下线"})
}

func writeLoginCooldown(c *gin.Context, retryAfter time.Duration) {
	seconds := int(retryAfter / time.Second)
	if retryAfter > 0 && retryAfter%time.Second != 0 {
		seconds++
	}
	if seconds < 1 {
		seconds = 1
	}

	c.Header("Retry-After", strconv.Itoa(seconds))
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"error":               "登录尝试次数过多，请在 " + humanizeRetryAfter(seconds) + "后重试",
		"retry_after_seconds": seconds,
	})
}

func humanizeRetryAfter(seconds int) string {
	if seconds < 60 {
		return fmt.Sprintf("%d 秒", seconds)
	}
	minutes := seconds / 60
	remaining := seconds % 60
	if remaining == 0 {
		return fmt.Sprintf("%d 分钟", minutes)
	}
	return fmt.Sprintf("%d 分 %d 秒", minutes, remaining)
}
