package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	appauth "airconnector/internal/auth"
	"airconnector/internal/db"
)

func TestLoginCooldownAfterThreeFailures(t *testing.T) {
	gin.SetMode(gin.TestMode)

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	for _, user := range []struct {
		name     string
		password string
		role     string
	}{
		{name: "admin", password: "AdminPass123!", role: "admin"},
		{name: "bob", password: "BobPass123!", role: "user"},
	} {
		hash, err := bcrypt.GenerateFromPassword([]byte(user.password), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := database.Exec(
			"INSERT INTO users (username, password_hash, role) VALUES (?, ?, ?)",
			user.name, string(hash), user.role,
		); err != nil {
			t.Fatal(err)
		}
	}

	handler := &AuthHandler{
		DB:      database,
		JWT:     appauth.NewJWTManager([]byte("test-secret")),
		Limiter: appauth.NewLoginLimiter(),
	}
	router := gin.New()
	router.POST("/login", handler.Login)

	login := func(username, password string) (*httptest.ResponseRecorder, map[string]any) {
		body, _ := json.Marshal(map[string]string{"username": username, "password": password})
		request := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
		request.RemoteAddr = "192.0.2.10:12345"
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)

		payload := map[string]any{}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatalf("invalid JSON response: %s", response.Body.String())
		}
		return response, payload
	}

	for attempt, wantRemaining := range []string{"2", "1"} {
		response, payload := login("admin", "wrong-password")
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status=%d body=%v", attempt+1, response.Code, payload)
		}
		if message, _ := payload["error"].(string); !strings.Contains(message, "还可尝试 "+wantRemaining+" 次") {
			t.Fatalf("attempt %d: unexpected message %q", attempt+1, message)
		}
	}

	response, payload := login("admin", "wrong-password")
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("third failure: status=%d body=%v", response.Code, payload)
	}
	retryAfter, err := strconv.Atoi(response.Header().Get("Retry-After"))
	if err != nil || retryAfter < 599 || retryAfter > 600 {
		t.Fatalf("unexpected Retry-After header %q", response.Header().Get("Retry-After"))
	}
	if seconds, _ := payload["retry_after_seconds"].(float64); seconds < 599 || seconds > 600 {
		t.Fatalf("unexpected retry_after_seconds %v", payload["retry_after_seconds"])
	}

	// A correct password must also be rejected while cooling down.
	response, _ = login("admin", "AdminPass123!")
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("correct password during cooldown: status=%d", response.Code)
	}

	// The cooldown is per user; another account still logs in normally.
	response, payload = login("bob", "BobPass123!")
	if response.Code != http.StatusOK {
		t.Fatalf("unrelated account: status=%d body=%v", response.Code, payload)
	}
	if payload["token"] == "" {
		t.Fatal("expected a JWT for the unrelated account")
	}
}

func TestSuccessfulLoginResetsFailureCounter(t *testing.T) {
	gin.SetMode(gin.TestMode)

	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	hash, _ := bcrypt.GenerateFromPassword([]byte("AlicePass123!"), bcrypt.MinCost)
	if _, err := database.Exec(
		"INSERT INTO users (username, password_hash, role) VALUES ('alice', ?, 'user')",
		string(hash),
	); err != nil {
		t.Fatal(err)
	}

	handler := &AuthHandler{
		DB:      database,
		JWT:     appauth.NewJWTManager([]byte("test-secret")),
		Limiter: appauth.NewLoginLimiter(),
	}
	router := gin.New()
	router.POST("/login", handler.Login)

	login := func(password string) (int, map[string]any) {
		body, _ := json.Marshal(map[string]string{"username": "alice", "password": password})
		request := httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body))
		request.RemoteAddr = "192.0.2.10:12345"
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		payload := map[string]any{}
		_ = json.Unmarshal(response.Body.Bytes(), &payload)
		return response.Code, payload
	}

	if status, _ := login("wrong"); status != http.StatusUnauthorized {
		t.Fatalf("first failure status=%d", status)
	}
	if status, _ := login("wrong"); status != http.StatusUnauthorized {
		t.Fatalf("second failure status=%d", status)
	}
	if status, payload := login("AlicePass123!"); status != http.StatusOK {
		t.Fatalf("successful login status=%d body=%v", status, payload)
	}

	status, payload := login("wrong")
	if status != http.StatusUnauthorized {
		t.Fatalf("post-reset failure status=%d", status)
	}
	if message, _ := payload["error"].(string); !strings.Contains(message, "还可尝试 2 次") {
		t.Fatalf("failure counter was not reset: %q", message)
	}
}
