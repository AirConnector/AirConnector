package middleware

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"airconnector/internal/auth"
	"airconnector/internal/model"
)

const (
	ContextUserKey    = "auth_user"
	ContextTicketAuth = "auth_ticket"
)

type Auth struct {
	DB      *sql.DB
	JWT     *auth.JWTManager
	Tickets *auth.TicketManager
}

func (a *Auth) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if token := bearerToken(c.GetHeader("Authorization")); token != "" {
			if !a.authorizeBearer(c, token) {
				return
			}
			c.Next()
			return
		}

		// Browser APIs (WebSocket, <a download>) cannot set headers. On exactly
		// those routes a single-use, 2-minute ticket replaces the long-lived
		// JWT in the URL, so a leaked URL never leaks the account session.
		if allowsQueryTicket(c.Request.URL.Path) {
			ticket := strings.TrimSpace(c.Query("ticket"))
			if ticket == "" {
				abortJSON(c, http.StatusUnauthorized, "请先登录")
				return
			}
			user, _ := strconv.ParseInt(c.Query("uid"), 10, 64)
			if user <= 0 {
				abortJSON(c, http.StatusUnauthorized, "一次性凭据无效，请刷新页面重试")
				return
			}
			if err := a.Tickets.Consume(user, ticket); err != nil {
				abortJSON(c, http.StatusUnauthorized, "一次性凭据无效或已使用，请刷新页面重试")
				return
			}
			// A ticket only authenticates one request; the user identity is
			// re-resolved (and re-checked for disablement) from the database.
			if !a.authorizeUserID(c, user) {
				return
			}
			c.Set(ContextTicketAuth, true)
			c.Next()
			return
		}

		abortJSON(c, http.StatusUnauthorized, "请先登录")
	}
}

func (a *Auth) authorizeBearer(c *gin.Context, token string) bool {
	claims, err := a.JWT.Parse(token)
	if err != nil {
		abortJSON(c, http.StatusUnauthorized, "登录状态已失效，请重新登录")
		return false
	}
	return a.authorizeUser(c, claims.UserID, claims.Ver)
}

func (a *Auth) authorizeUserID(c *gin.Context, userID int64) bool {
	return a.authorizeUser(c, userID, -1)
}

func (a *Auth) authorizeUser(c *gin.Context, userID, tokenVersion int64) bool {
	var user model.User
	var disabled int
	var storedVersion int64
	err := a.DB.QueryRow(`
		SELECT id, username, password_hash, role, disabled, token_version, created_at, updated_at
		FROM users WHERE id = ?`, userID,
	).Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Role, &disabled, &storedVersion, &user.CreatedAt, &user.UpdatedAt)
	if err == sql.ErrNoRows {
		abortJSON(c, http.StatusUnauthorized, "用户不存在")
		return false
	}
	if err != nil {
		abortJSON(c, http.StatusInternalServerError, "读取用户失败")
		return false
	}
	if disabled != 0 {
		abortJSON(c, http.StatusForbidden, "账号已被禁用")
		return false
	}
	if tokenVersion >= 0 && tokenVersion != storedVersion {
		// The password (or an admin) rotated the token version; every JWT
		// issued before that moment is now revoked.
		abortJSON(c, http.StatusUnauthorized, "登录状态已失效，请重新登录")
		return false
	}
	user.Disabled = disabled != 0

	c.Set(ContextUserKey, user)
	return true
}

func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, ok := CurrentUser(c)
		if !ok {
			abortJSON(c, http.StatusUnauthorized, "请先登录")
			return
		}
		if user.Role != "admin" {
			abortJSON(c, http.StatusForbidden, "需要管理员权限")
			return
		}
		c.Next()
	}
}

func CurrentUser(c *gin.Context) (model.User, bool) {
	value, exists := c.Get(ContextUserKey)
	if !exists {
		return model.User{}, false
	}
	user, ok := value.(model.User)
	return user, ok
}

func bearerToken(header string) string {
	parts := strings.Fields(header)
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return ""
}

// allowsQueryTicket permits the single-use ticket fallback only on the exact
// routes where browser APIs cannot set an Authorization header: the SSH/tail
// WebSockets and SFTP file downloads. A broad suffix match would silently
// extend the exposure to any future route ending in /download.
func allowsQueryTicket(path string) bool {
	if strings.HasPrefix(path, "/api/ws/") {
		return true
	}
	// /api/sftp/<hostId>/download
	rest := strings.TrimPrefix(path, "/api/sftp/")
	segments := strings.Split(rest, "/")
	if len(segments) != 2 {
		return false
	}
	if _, err := strconv.Atoi(segments[0]); err != nil {
		return false
	}
	return segments[1] == "download"
}

func abortJSON(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": message})
}

// SecurityHeaders applies conservative defaults to both API and embedded UI
// responses. The UI needs no third-party frame or object embedding.
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "same-origin")
		c.Header("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		c.Header("Content-Security-Policy", "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; worker-src 'self' blob:; form-action 'self'")
		c.Next()
	}
}
