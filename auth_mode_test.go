package main

// Single-user mode (APP_AUTH_MODE=single, the default) exposes only the
// administrator: the user-management API surface does not exist, while every
// other capability keeps working. Multi-user mode keeps the full surface.

import (
	"bytes"
	"net/http"
	"testing"

	"airconnector/internal/config"
)

// TestSingleUserModeHidesUserManagement: the user API surface is absent
// (404, not 403) and /auth/mode reports "single".
func TestSingleUserModeHidesUserManagement(t *testing.T) {
	env := newAPITestEnv(t, nil)
	server := env.wireMode(config.AuthModeSingle)
	defer server.Close()
	client := &apiClient{
		t: t, base: server.URL,
		token: env.mustLogin("admin", "AdminPass123!"), username: "admin",
	}

	mode := client.do(http.MethodGet, "/api/auth/mode", nil)
	var modePayload struct {
		Mode string `json:"mode"`
	}
	mode.decodeInto(&modePayload)
	if modePayload.Mode != config.AuthModeSingle {
		t.Fatalf("auth mode = %q, want single", modePayload.Mode)
	}

	// Every user-management route must be gone (404), even for the admin.
	for _, request := range []struct{ method, path string }{
		{http.MethodGet, "/api/users"},
		{http.MethodPost, "/api/users"},
		{http.MethodPut, "/api/users/1"},
		{http.MethodDelete, "/api/users/1"},
		{http.MethodPost, "/api/users/1/password"},
	} {
		payload := map[string]any{"username": "x", "password": "whatever", "role": "admin"}
		response := client.do(request.method, request.path, payload)
		if response.status != http.StatusNotFound {
			t.Fatalf("%s %s in single mode: %d %s (want 404)", request.method, request.path, response.status, response.body)
		}
	}

	// Core capabilities keep working: hosts, credentials, backup, commands.
	for _, probe := range []string{"/api/hosts", "/api/credentials", "/api/commands", "/api/admin/version"} {
		if res := client.do(http.MethodGet, probe, nil); res.status != http.StatusOK {
			t.Fatalf("%s broken in single mode: %d %s", probe, res.status, res.body)
		}
	}
	if res := client.do(http.MethodGet, "/api/admin/backup", nil); res.status != http.StatusOK {
		t.Fatalf("backup broken in single mode: %d %s", res.status, res.body)
	}

	// /auth/me carries the mode for the UI.
	me := client.do(http.MethodGet, "/api/auth/me", nil)
	var mePayload struct {
		AuthMode string `json:"auth_mode"`
	}
	me.decodeInto(&mePayload)
	if mePayload.AuthMode != config.AuthModeSingle {
		t.Fatalf("me.auth_mode = %q, want single", mePayload.AuthMode)
	}
}

// TestMultiUserModeKeepsUserManagement: explicit APP_AUTH_MODE=multi keeps
// the full admin surface.
func TestMultiUserModeKeepsUserManagement(t *testing.T) {
	env := newAPITestEnv(t, nil)
	server := env.wireMode(config.AuthModeMulti)
	defer server.Close()
	client := &apiClient{
		t: t, base: server.URL,
		token: env.mustLogin("admin", "AdminPass123!"), username: "admin",
	}

	mode := client.do(http.MethodGet, "/api/auth/mode", nil)
	var modePayload struct {
		Mode string `json:"mode"`
	}
	mode.decodeInto(&modePayload)
	if modePayload.Mode != config.AuthModeMulti {
		t.Fatalf("auth mode = %q, want multi", modePayload.Mode)
	}
	if res := client.do(http.MethodGet, "/api/users", nil); res.status != http.StatusOK {
		t.Fatalf("user list must exist in multi mode: %d %s", res.status, res.body)
	}
	created := client.do(http.MethodPost, "/api/users", map[string]any{
		"username": "modecheck", "password": "ModePass123!", "role": "user",
	})
	if created.status != http.StatusCreated && !bytes.Contains(created.body, []byte("已存在")) {
		t.Fatalf("user creation broken in multi mode: %d %s", created.status, created.body)
	}
}

// TestConfigRejectsInvalidAuthMode guards the env parsing.
func TestConfigRejectsInvalidAuthMode(t *testing.T) {
	t.Setenv("APP_MASTER_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	t.Setenv("APP_AUTH_MODE", "multiuser")
	if _, err := config.Load(); err == nil {
		t.Fatal("invalid APP_AUTH_MODE must fail fast")
	}
}
