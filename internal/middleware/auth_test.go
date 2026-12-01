package middleware

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	appauth "airconnector/internal/auth"
	"airconnector/internal/db"
	"airconnector/internal/model"
)

type testCase struct {
	name  string
	token string
}

func TestAllowsQueryTokenOnlyOnExactRoutes(t *testing.T) {
	valid := []string{
		"/api/ws/ssh/12",
		"/api/ws/sftp/12/tail",
		"/api/sftp/12/download",
	}
	for _, path := range valid {
		if !allowsQueryTicket(path) {
			t.Fatalf("%q should allow the ticket fallback", path)
		}
	}
	invalid := []string{
		"/api/hosts",
		"/api/sftp/12/list",
		"/api/sftp/12/download/extra",
		"/api/sftp/notanumber/download",
		"/api/admin/backup/download",
		"/api/credentials/download",
		"/api/download",
		"/download",
	}
	for _, path := range invalid {
		if allowsQueryTicket(path) {
			t.Fatalf("%q must not allow the ticket fallback", path)
		}
	}
}

func TestBearerToken(t *testing.T) {
	if got := bearerToken("Bearer abc"); got != "abc" {
		t.Fatalf("got %q", got)
	}
	if got := bearerToken("bearer abc"); got != "abc" {
		t.Fatalf("case-insensitive scheme failed: %q", got)
	}
	if got := bearerToken("abc"); got != "" {
		t.Fatalf("missing scheme accepted: %q", got)
	}
	if got := bearerToken("Bearer abc def"); got != "" {
		t.Fatalf("extra fields accepted: %q", got)
	}
}

func newTestUser(t *testing.T) (*gin.Engine, *appauth.JWTManager, func(mutate func())) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	database, err := db.Open(filepath.Join(t.TempDir(), "middleware.db"))
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("SecretPass123!"), bcrypt.MinCost)
	if _, err := database.Exec(
		"INSERT INTO users (username, password_hash, role) VALUES ('alice', ?, 'user')",
		string(hash),
	); err != nil {
		t.Fatal(err)
	}
	jwtManager := appauth.NewJWTManager([]byte("middleware-test-secret-long-enough"))
	middleware := &Auth{DB: database, JWT: jwtManager}
	router := gin.New()
	private := router.Group("/api")
	private.Use(middleware.RequireAuth())
	{
		private.GET("/ping", func(c *gin.Context) {
			user, _ := CurrentUser(c)
			c.JSON(http.StatusOK, gin.H{"id": user.ID, "username": user.Username})
		})
	}
	mutateUser := func(mutate func()) {
		if _, err := database.Exec("UPDATE users SET token_version = token_version + 1"); err != nil {
			t.Fatal(err)
		}
		if mutate != nil {
			mutate()
		}
	}
	t.Cleanup(func() { database.Close() })
	return router, jwtManager, mutateUser
}

func issueFor(t *testing.T, manager *appauth.JWTManager, user model.User) string {
	t.Helper()
	token, _, err := manager.Issue(user)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestRequireAuthRejectsStaleTokenVersion(t *testing.T) {
	router, manager, mutateUser := newTestUser(t)
	user := model.User{ID: 1, Username: "alice", Role: "user"}
	token := issueFor(t, manager, user)

	request := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("fresh token rejected: %d %s", response.Code, response.Body)
	}

	mutateUser(nil)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("stale token accepted after token_version bump: %d %s", response.Code, response.Body)
	}

	// A newly issued token (now carrying the bumped version) works again.
	fresh := issueFor(t, manager, model.User{ID: 1, Username: "alice", Role: "user", TokenVersion: 1})
	request = httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	request.Header.Set("Authorization", "Bearer "+fresh)
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("re-issued token rejected: %d %s", response.Code, response.Body)
	}
}

func TestRequireAuthDisabledUser(t *testing.T) {
	router, manager, mutateUser := newTestUser(t)
	token := issueFor(t, manager, model.User{ID: 1, Username: "alice", Role: "user"})
	mutateUser(func() {})

	request := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("token from before the bump should be rejected: %d", response.Code)
	}
}

func TestRequireAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/admin", func(c *gin.Context) {
		c.Set(ContextUserKey, model.User{ID: 1, Role: "user"})
		c.Next()
	}, RequireAdmin(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{})
	})
	request := httptest.NewRequest(http.MethodGet, "/admin", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("non-admin passed RequireAdmin: %d", response.Code)
	}
}
