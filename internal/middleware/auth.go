package middleware

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"airconnector/internal/auth"
	"airconnector/internal/model"
)

const (
	ContextUserKey = "auth_user"
)

type Auth struct {
	DB  *sql.DB
	JWT *auth.JWTManager
}

func (a *Auth) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearerToken(c.GetHeader("Authorization"))
		if token == "" && allowsQueryToken(c.Request.URL.Path) {
			token = strings.TrimSpace(c.Query("token"))
		}
		if token == "" {
			abortJSON(c, http.StatusUnauthorized, "请先登录")
			return
		}

		claims, err := a.JWT.Parse(token)
		if err != nil {
			abortJSON(c, http.StatusUnauthorized, "登录状态已失效，请重新登录")
			return
		}

		var user model.User
		var disabled int
		err = a.DB.QueryRow(`
			SELECT id, username, password_hash, role, disabled, created_at, updated_at
			FROM users WHERE id = ?`, claims.UserID,
		).Scan(&user.ID, &user.Username, &user.PasswordHash, &user.Role, &disabled, &user.CreatedAt, &user.UpdatedAt)
		if err == sql.ErrNoRows {
			abortJSON(c, http.StatusUnauthorized, "用户不存在")
			return
		}
		if err != nil {
			abortJSON(c, http.StatusInternalServerError, "读取用户失败")
			return
		}
		if disabled != 0 {
			abortJSON(c, http.StatusForbidden, "账号已被禁用")
			return
		}
		user.Disabled = disabled != 0

		c.Set(ContextUserKey, user)
		c.Next()
	}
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

func allowsQueryToken(path string) bool {
	return strings.HasPrefix(path, "/api/ws/") || strings.HasSuffix(path, "/download")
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
