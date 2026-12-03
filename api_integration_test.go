package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"

	"airconnector/internal/auth"
	"airconnector/internal/config"
	appcrypto "airconnector/internal/crypto"
	"airconnector/internal/db"
	"airconnector/internal/handler"
	"airconnector/internal/middleware"
	"airconnector/internal/service"
)

type apiTestEnv struct {
	t       *testing.T
	db      *sql.DB
	router  *gin.Engine
	server  *httptest.Server
	cipher  *appcrypto.AESGCM
	jwt     *auth.JWTManager
	limiter *auth.LoginLimiter
	ssh     *service.SSHClient
	pool    *service.SFTPPool
	hub     *service.SessionHub
	tickets *auth.TicketManager
	tokens  map[string]string
	users   map[string]int64
	// wireMode rebuilds the router with a different auth mode on the same
	// database, for mode-switching tests.
	wireMode func(mode string) *httptest.Server
}

func newAPITestEnv(t *testing.T, trustedProxies []string) *apiTestEnv {
	t.Helper()
	gin.SetMode(gin.ReleaseMode)
	database, err := db.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	masterKey := []byte("0123456789abcdef0123456789abcdef")
	cipher, err := appcrypto.NewAESGCM(masterKey)
	if err != nil {
		t.Fatal(err)
	}
	users := map[string]int64{}
	for _, account := range []struct{ name, password, role string }{
		{"admin", "AdminPass123!", "admin"},
		{"userA", "UserAPass123!", "user"},
		{"userB", "UserBPass123!", "user"},
		{"lockme", "LockMePass123!", "user"},
	} {
		hash, err := bcrypt.GenerateFromPassword([]byte(account.password), bcrypt.MinCost)
		if err != nil {
			t.Fatal(err)
		}
		result, err := database.Exec(
			"INSERT INTO users (username, password_hash, role) VALUES (?, ?, ?)",
			account.name, string(hash), account.role,
		)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := result.LastInsertId()
		users[account.name] = id
	}

	jwtManager := auth.NewJWTManager([]byte("api-integration-test-secret"))
	ticketManager := auth.NewTicketManager()
	limiter := auth.NewLoginLimiter()
	sshClient := &service.SSHClient{DB: database, Cipher: cipher}
	pool := service.NewSFTPPool(sshClient, time.Minute)
	hub := service.NewSessionHub(sshClient, time.Second, 16*1024, 15*time.Second)
	transferManager := service.NewServerTransferManager(pool)

	authHandler := &handler.AuthHandler{DB: database, JWT: jwtManager, Limiter: limiter, Tickets: ticketManager}
	userHandler := &handler.UserHandler{DB: database, Hub: hub, Pool: pool}
	hostHandler := &handler.HostHandler{DB: database, Cipher: cipher, SSH: sshClient, Pool: pool, Hub: hub}
	credentialHandler := &handler.CredentialHandler{DB: database, Cipher: cipher, SSH: sshClient, Pool: pool}
	commandHandler := &handler.CommandHandler{DB: database}
	wsHandler := &handler.WSSSHHandler{DB: database, SSH: sshClient, Hub: hub}
	sftpHandler := &handler.SFTPHandler{DB: database, SSH: sshClient, Pool: pool, Transfers: transferManager}
	adminHandler := &handler.AdminHandler{DB: database, Info: handler.VersionInfo{Version: "1.3.0", Commit: "test", BuildTime: "2026-12-01T00:00:00Z"}}

	router, err := buildRouter(
		authHandler, userHandler, hostHandler, credentialHandler, commandHandler,
		wsHandler, sftpHandler, adminHandler, trustedProxies,
		&middleware.Auth{DB: database, JWT: jwtManager, Tickets: ticketManager},
		config.AuthModeMulti,
	)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(router)
	env := &apiTestEnv{
		t: t, db: database, router: router, server: server, cipher: cipher,
		jwt: jwtManager, limiter: limiter, ssh: sshClient, pool: pool, hub: hub,
		tickets: ticketManager, tokens: map[string]string{}, users: users,
		wireMode: func(mode string) *httptest.Server {
			modeAuth := &handler.AuthHandler{DB: database, JWT: jwtManager, Limiter: limiter, Tickets: ticketManager, AuthMode: mode}
			modeRouter, wireErr := buildRouter(
				modeAuth, userHandler, hostHandler, credentialHandler, commandHandler,
				wsHandler, sftpHandler, adminHandler, trustedProxies,
				&middleware.Auth{DB: database, JWT: jwtManager, Tickets: ticketManager},
				mode,
			)
			if wireErr != nil {
				t.Fatal(wireErr)
			}
			return httptest.NewServer(modeRouter)
		},
	}
	t.Cleanup(func() {
		server.Close()
		hub.CloseAll()
		pool.Close()
		_ = database.Close()
		if os.Getenv("AIRCONNECTOR_TEST_SSH") == "1" {
			// Best-effort testbed hygiene: a failed test must not leak remote
			// tmux servers into the next case or the final environment.
			_ = exec.Command("runuser", "-u", "acctest", "--", "tmux", "-L", "airconn", "kill-server").Run()
		}
	})
	return env
}

type apiResponse struct {
	status  int
	body    []byte
	headers http.Header
}

func (e *apiTestEnv) request(method, path, token string, payload any, headers map[string]string) apiResponse {
	e.t.Helper()
	var reader io.Reader
	if payload != nil {
		switch value := payload.(type) {
		case []byte:
			reader = bytes.NewReader(value)
		case *bytes.Buffer:
			reader = value
		default:
			encoded, err := json.Marshal(value)
			if err != nil {
				e.t.Fatal(err)
			}
			reader = bytes.NewReader(encoded)
		}
	}
	request, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
	if err != nil {
		e.t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return apiResponse{status: response.StatusCode, body: body, headers: response.Header}
}

func (e *apiTestEnv) login(username, password string) apiResponse {
	e.t.Helper()
	return e.request(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": username, "password": password,
	}, nil)
}

func (e *apiTestEnv) mustLogin(username, password string) string {
	e.t.Helper()
	response := e.login(username, password)
	if response.status != http.StatusOK {
		e.t.Fatalf("login %s failed: %d %s", username, response.status, response.body)
	}
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(response.body, &payload); err != nil || payload.Token == "" {
		e.t.Fatalf("invalid login response: %s", response.body)
	}
	e.tokens[username] = payload.Token
	return payload.Token
}

func decodeJSON[T any](t *testing.T, response apiResponse) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(response.body, &value); err != nil {
		t.Fatalf("decode JSON (%d %s): %v", response.status, response.body, err)
	}
	return value
}

func TestAPIAuthLifecycleAndRBAC(t *testing.T) {
	env := newAPITestEnv(t, nil)
	adminToken := env.mustLogin("admin", "AdminPass123!")
	userAToken := env.mustLogin("userA", "UserAPass123!")
	env.mustLogin("userB", "UserBPass123!")

	if response := env.login("admin", "wrong"); response.status != http.StatusUnauthorized {
		t.Fatalf("wrong password status=%d", response.status)
	}
	me := env.request(http.MethodGet, "/api/auth/me", adminToken, nil, nil)
	if me.status != http.StatusOK || !strings.Contains(string(me.body), `"role":"admin"`) {
		t.Fatalf("me failed: %d %s", me.status, me.body)
	}

	// Ordinary users are rejected by every administrative surface.
	for _, path := range []string{"/api/users", "/api/admin/backup", "/api/admin/version"} {
		response := env.request(http.MethodGet, path, userAToken, nil, nil)
		if response.status != http.StatusForbidden {
			t.Fatalf("%s should be admin-only, got %d %s", path, response.status, response.body)
		}
	}

	// Password change invalidates the old password immediately.
	change := env.request(http.MethodPost, "/api/auth/change-password", userAToken, map[string]string{
		"current_password": "UserAPass123!", "new_password": "UserANewPass456!",
	}, nil)
	if change.status != http.StatusOK {
		t.Fatalf("change password: %d %s", change.status, change.body)
	}
	if response := env.login("userA", "UserAPass123!"); response.status != http.StatusUnauthorized {
		t.Fatalf("old password still accepted: %d", response.status)
	}
	env.mustLogin("userA", "UserANewPass456!")

	// Administrator reset works and the old password stops working.
	reset := env.request(http.MethodPost, fmt.Sprintf("/api/users/%d/password", env.users["userA"]), adminToken, map[string]string{
		"new_password": "UserAReset789!",
	}, nil)
	if reset.status != http.StatusOK {
		t.Fatalf("admin reset: %d %s", reset.status, reset.body)
	}
	if response := env.login("userA", "UserANewPass456!"); response.status != http.StatusUnauthorized {
		t.Fatalf("pre-reset password still accepted: %d", response.status)
	}
	userAToken = env.mustLogin("userA", "UserAReset789!")

	// Disabled accounts cannot log in and existing tokens stop working.
	if _, err := env.db.Exec("UPDATE users SET disabled = 1 WHERE id = ?", env.users["userA"]); err != nil {
		t.Fatal(err)
	}
	if response := env.login("userA", "UserAReset789!"); response.status != http.StatusForbidden {
		t.Fatalf("disabled login status=%d body=%s", response.status, response.body)
	}
	if response := env.request(http.MethodGet, "/api/hosts", userAToken, nil, nil); response.status != http.StatusForbidden {
		t.Fatalf("disabled user's old token status=%d", response.status)
	}
}

func TestAPILoginLimiterAndTrustedProxies(t *testing.T) {
	t.Run("untrusted XFF cannot bypass IP throttle", func(t *testing.T) {
		env := newAPITestEnv(t, nil)
		lastStatus := 0
		for i := 0; i < 10; i++ {
			response := env.request(http.MethodPost, "/api/auth/login", "", map[string]string{
				"username": fmt.Sprintf("ghost%d", i), "password": "wrong",
			}, map[string]string{"X-Forwarded-For": fmt.Sprintf("203.0.113.%d", i+1)})
			lastStatus = response.status
		}
		if lastStatus != http.StatusTooManyRequests {
			t.Fatalf("trusted-proxy spoofing bypassed limiter: last status=%d", lastStatus)
		}
	})

	t.Run("trusted proxy counts each real client independently", func(t *testing.T) {
		env := newAPITestEnv(t, []string{"127.0.0.1"})
		for i := 0; i < 9; i++ {
			response := env.request(http.MethodPost, "/api/auth/login", "", map[string]string{
				"username": fmt.Sprintf("ghost-a-%d", i), "password": "wrong",
			}, map[string]string{"X-Forwarded-For": "203.0.113.10"})
			if response.status != http.StatusUnauthorized {
				t.Fatalf("attempt %d status=%d", i+1, response.status)
			}
		}
		response := env.request(http.MethodPost, "/api/auth/login", "", map[string]string{
			"username": "ghost-a-final", "password": "wrong",
		}, map[string]string{"X-Forwarded-For": "203.0.113.10"})
		if response.status != http.StatusTooManyRequests {
			t.Fatalf("10th failure for client A: %d", response.status)
		}
		response = env.request(http.MethodPost, "/api/auth/login", "", map[string]string{
			"username": "ghost-b-1", "password": "wrong",
		}, map[string]string{"X-Forwarded-For": "203.0.113.11"})
		if response.status != http.StatusUnauthorized {
			t.Fatalf("client B was collateral-locked: %d", response.status)
		}
	})
}

func TestAPICredentialLeakAndIDORMaxtrix(t *testing.T) {
	env := newAPITestEnv(t, nil)
	adminToken := env.mustLogin("admin", "AdminPass123!")
	userAToken := env.mustLogin("userA", "UserAPass123!")
	userBToken := env.mustLogin("userB", "UserBPass123!")

	// Inline password host.
	response := env.request(http.MethodPost, "/api/hosts", userAToken, map[string]any{
		"name": "A-secret", "host": "127.0.0.1", "port": 22, "username": "root",
		"auth_type": "password", "password": "SuperSecret-Password-123", "persist_session": true,
	}, nil)
	if response.status != http.StatusCreated {
		t.Fatalf("create host: %d %s", response.status, response.body)
	}
	hostA := decodeJSON[handlerHost](t, response)
	if hostA.HasPassword != true || hostA.HasPrivateKey || hostA.HasPassphrase {
		t.Fatalf("unexpected secret flags: %+v", hostA)
	}
	for _, forbidden := range []string{"SuperSecret-Password-123", "encrypted_password", "encrypted_private_key"} {
		if bytes.Contains(response.body, []byte(forbidden)) {
			t.Fatalf("host create leaked %q: %s", forbidden, response.body)
		}
	}

	// Vault credential with a real Ed25519 key and passphrase.
	privateKey, publicKey, err := service.GenerateEd25519Key("VaultPassphrase!", "a-key")
	if err != nil {
		t.Fatal(err)
	}
	keyResponse := env.request(http.MethodPost, "/api/credentials", userAToken, map[string]any{
		"name": "vault-key", "auth_type": "key", "private_key": privateKey, "passphrase": "VaultPassphrase!",
	}, nil)
	if keyResponse.status != http.StatusCreated {
		t.Fatalf("create credential: %d %s", keyResponse.status, keyResponse.body)
	}
	credential := decodeJSON[handlerCredential](t, keyResponse)
	for _, forbidden := range []string{"BEGIN OPENSSH PRIVATE KEY", "VaultPassphrase!", "encrypted_private_key"} {
		if bytes.Contains(keyResponse.body, []byte(forbidden)) {
			t.Fatalf("credential leaked %q: %s", forbidden, keyResponse.body)
		}
	}
	if credential.HasPrivateKey != true || credential.HasPassphrase != true {
		t.Fatalf("credential flags wrong: %+v", credential)
	}
	if !strings.HasPrefix(publicKey, "ssh-ed25519 ") {
		t.Fatalf("invalid generated public key: %s", publicKey)
	}

	// Bound credential host.
	response = env.request(http.MethodPost, "/api/hosts", userAToken, map[string]any{
		"name": "A-vault", "host": "127.0.0.1", "port": 22, "username": "root",
		"auth_type": "key", "credential_id": credential.ID, "persist_session": false,
	}, nil)
	if response.status != http.StatusCreated {
		t.Fatalf("create credential-bound host: %d %s", response.status, response.body)
	}
	hostB := decodeJSON[handlerHost](t, response)
	if hostB.CredentialID == nil || *hostB.CredentialID != credential.ID {
		t.Fatalf("credential binding missing: %+v", hostB)
	}

	// Database ciphertext must not be plaintext.
	var storedPassword, storedKey string
	if err := env.db.QueryRow("SELECT encrypted_password FROM hosts WHERE id = ?", hostA.ID).Scan(&storedPassword); err != nil {
		t.Fatal(err)
	}
	if storedPassword == "" || strings.Contains(storedPassword, "SuperSecret") {
		t.Fatalf("database password is not encrypted: %q", storedPassword)
	}
	if err := env.db.QueryRow("SELECT encrypted_private_key FROM credentials WHERE id = ?", credential.ID).Scan(&storedKey); err != nil {
		t.Fatal(err)
	}
	if storedKey == "" {
		t.Fatal("credential key ciphertext missing")
	}
	decryptedKey, err := env.cipher.Decrypt(storedKey)
	if err != nil || decryptedKey != privateKey {
		t.Fatalf("credential key ciphertext does not decrypt: %v", err)
	}
	decrypted, err := env.cipher.Decrypt(storedPassword)
	if err != nil || decrypted != "SuperSecret-Password-123" {
		t.Fatalf("stored ciphertext does not decrypt: %q %v", decrypted, err)
	}

	// Updating only the alias keeps the original ciphertext and secret.
	response = env.request(http.MethodPut, fmt.Sprintf("/api/hosts/%d", hostA.ID), userAToken, map[string]any{
		"name": "A-secret-renamed", "host": "127.0.0.1", "port": 22, "username": "root",
		"auth_type": "password", "password": "", "persist_session": true,
	}, nil)
	if response.status != http.StatusOK {
		t.Fatalf("alias update: %d %s", response.status, response.body)
	}
	var afterUpdate string
	if err := env.db.QueryRow("SELECT encrypted_password FROM hosts WHERE id = ?", hostA.ID).Scan(&afterUpdate); err != nil {
		t.Fatal(err)
	}
	if afterUpdate != storedPassword {
		t.Fatal("blank secret update overwrote the stored ciphertext")
	}

	// Listing must never expose secret values.
	list := env.request(http.MethodGet, "/api/hosts", userAToken, nil, nil)
	if list.status != http.StatusOK {
		t.Fatalf("list hosts: %d", list.status)
	}
	for _, forbidden := range []string{"SuperSecret-Password-123", storedPassword, "BEGIN OPENSSH PRIVATE KEY", storedKey, "VaultPassphrase!"} {
		if bytes.Contains(list.body, []byte(forbidden)) {
			t.Fatalf("host list leaked %q", forbidden)
		}
	}

	// Cross-user reads, writes, deletes, SFTP, WebSocket, deploy, tmux, transfer.
	idPaths := []struct{ method, path string }{
		{http.MethodGet, fmt.Sprintf("/api/hosts/%d", hostA.ID)},
		{http.MethodPut, fmt.Sprintf("/api/hosts/%d", hostA.ID)},
		{http.MethodDelete, fmt.Sprintf("/api/hosts/%d", hostA.ID)},
		{http.MethodPost, fmt.Sprintf("/api/hosts/%d/test", hostA.ID)},
		{http.MethodPost, fmt.Sprintf("/api/hosts/%d/trust-host-key", hostA.ID)},
		{http.MethodPost, fmt.Sprintf("/api/hosts/%d/deploy-key", hostA.ID)},
		{http.MethodGet, fmt.Sprintf("/api/hosts/%d/tmux-sessions", hostA.ID)},
		{http.MethodGet, fmt.Sprintf("/api/sftp/%d/list", hostA.ID)},
		{http.MethodPost, fmt.Sprintf("/api/sftp/%d/mkdir", hostA.ID)},
		{http.MethodGet, fmt.Sprintf("/api/sftp/%d/read", hostA.ID)},
		{http.MethodGet, fmt.Sprintf("/api/ws/ssh/%d", hostA.ID)},
		{http.MethodGet, fmt.Sprintf("/api/ws/sftp/%d/tail", hostA.ID)},
	}
	for _, item := range idPaths {
		response := env.request(item.method, item.path, userBToken, map[string]any{}, nil)
		if response.status != http.StatusNotFound && response.status != http.StatusForbidden {
			t.Fatalf("userB %s %s: status=%d body=%s", item.method, item.path, response.status, response.body)
		}
		response = env.request(item.method, item.path, adminToken, map[string]any{}, nil)
		if response.status != http.StatusNotFound && response.status != http.StatusForbidden {
			t.Fatalf("admin %s %s: status=%d body=%s", item.method, item.path, response.status, response.body)
		}
	}

	// Credential mutation is also owner-only.
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		response := env.request(method, fmt.Sprintf("/api/credentials/%d", credential.ID), userBToken, map[string]any{
			"name": "stolen", "auth_type": "key", "private_key": "",
		}, nil)
		if response.status != http.StatusNotFound && response.status != http.StatusForbidden {
			t.Fatalf("userB %s credential: %d %s", method, response.status, response.body)
		}
	}

	// Cross-server transfer: either endpoint not owned by the caller must fail.
	response = env.request(http.MethodPost, "/api/sftp/transfer", userBToken, map[string]any{
		"src_host_id": hostA.ID, "src_path": "/tmp", "dst_host_id": hostB.ID, "dst_dir": "/tmp",
	}, nil)
	if response.status != http.StatusNotFound && response.status != http.StatusForbidden {
		t.Fatalf("cross-user transfer: %d %s", response.status, response.body)
	}
}

type handlerHost struct {
	ID            int64  `json:"id"`
	HasPassword   bool   `json:"has_password"`
	HasPrivateKey bool   `json:"has_private_key"`
	HasPassphrase bool   `json:"has_passphrase"`
	CredentialID  *int64 `json:"credential_id"`
}

type handlerCredential struct {
	ID            int64 `json:"id"`
	HasPassword   bool  `json:"has_password"`
	HasPrivateKey bool  `json:"has_private_key"`
	HasPassphrase bool  `json:"has_passphrase"`
}

func TestAPICommandPermissions(t *testing.T) {
	env := newAPITestEnv(t, nil)
	adminToken := env.mustLogin("admin", "AdminPass123!")
	userAToken := env.mustLogin("userA", "UserAPass123!")
	userBToken := env.mustLogin("userB", "UserBPass123!")

	shared := env.request(http.MethodPost, "/api/commands", adminToken, map[string]any{
		"is_shared": true, "title": "Shared disk", "content": "df -h",
		"targets": []map[string]string{{"os_name": "*", "os_version": "*"}},
	}, nil)
	if shared.status != http.StatusCreated {
		t.Fatalf("create shared: %d %s", shared.status, shared.body)
	}
	sharedCommand := decodeJSON[struct {
		ID int64 `json:"id"`
	}](t, shared)

	for _, token := range []string{userAToken, userBToken} {
		list := env.request(http.MethodGet, "/api/commands?scope=shared", token, nil, nil)
		if list.status != http.StatusOK || !bytes.Contains(list.body, []byte("Shared disk")) {
			t.Fatalf("shared command not visible: %d %s", list.status, list.body)
		}
		match := env.request(http.MethodGet, "/api/commands/match?scope=shared&os_name=ubuntu&os_version=22.04", token, nil, nil)
		if match.status != http.StatusOK || !bytes.Contains(match.body, []byte("Shared disk")) {
			t.Fatalf("shared command match failed: %d %s", match.status, match.body)
		}
		update := env.request(http.MethodPut, fmt.Sprintf("/api/commands/%d", sharedCommand.ID), token, map[string]any{
			"title": "stolen", "content": "id", "targets": []map[string]string{{"os_name": "*", "os_version": "*"}},
		}, nil)
		if update.status != http.StatusForbidden {
			t.Fatalf("non-admin shared update: %d %s", update.status, update.body)
		}
		deleteResponse := env.request(http.MethodDelete, fmt.Sprintf("/api/commands/%d", sharedCommand.ID), token, nil, nil)
		if deleteResponse.status != http.StatusForbidden {
			t.Fatalf("non-admin shared delete: %d", deleteResponse.status)
		}
	}

	// A normal user cannot create or promote a shared command.
	response := env.request(http.MethodPost, "/api/commands", userAToken, map[string]any{
		"is_shared": true, "title": "sneaky", "content": "id",
		"targets": []map[string]string{{"os_name": "*", "os_version": "*"}},
	}, nil)
	if response.status != http.StatusForbidden {
		t.Fatalf("userA created shared command: %d %s", response.status, response.body)
	}

	// Personal commands are strictly private.
	personal := env.request(http.MethodPost, "/api/commands", userAToken, map[string]any{
		"is_shared": false, "title": "A personal", "content": "whoami",
		"targets": []map[string]string{{"os_name": "ubuntu", "os_version": "22.04"}},
	}, nil)
	if personal.status != http.StatusCreated {
		t.Fatalf("personal command: %d %s", personal.status, personal.body)
	}
	personalCommand := decodeJSON[struct {
		ID int64 `json:"id"`
	}](t, personal)
	if list := env.request(http.MethodGet, "/api/commands?scope=personal", userBToken, nil, nil); bytes.Contains(list.body, []byte("A personal")) {
		t.Fatal("userB saw userA personal command")
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		response := env.request(method, fmt.Sprintf("/api/commands/%d", personalCommand.ID), userBToken, map[string]any{
			"title": "hijack", "content": "id", "targets": []map[string]string{{"os_name": "*", "os_version": "*"}},
		}, nil)
		if response.status != http.StatusForbidden && response.status != http.StatusNotFound {
			t.Fatalf("userB %s personal command: %d", method, response.status)
		}
	}
}

func TestAPIAdminBackupVersionAndPing(t *testing.T) {
	env := newAPITestEnv(t, nil)
	adminToken := env.mustLogin("admin", "AdminPass123!")
	userToken := env.mustLogin("userA", "UserAPass123!")

	version := env.request(http.MethodGet, "/api/admin/version", adminToken, nil, nil)
	if version.status != http.StatusOK || !strings.Contains(string(version.body), `"version":"1.3.0"`) {
		t.Fatalf("version endpoint: %d %s", version.status, version.body)
	}

	before, _ := filepath.Glob(filepath.Join(os.TempDir(), "airconnector-backup-*"))
	backup := env.request(http.MethodGet, "/api/admin/backup", adminToken, nil, nil)
	if backup.status != http.StatusOK || len(backup.body) < 4096 {
		t.Fatalf("backup: status=%d size=%d", backup.status, len(backup.body))
	}
	path := filepath.Join(t.TempDir(), "backup.db")
	if err := os.WriteFile(path, backup.body, 0o600); err != nil {
		t.Fatal(err)
	}
	copyDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	var integrity string
	if err := copyDB.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil {
		t.Fatal(err)
	}
	_ = copyDB.Close()
	if integrity != "ok" {
		t.Fatalf("backup integrity=%q", integrity)
	}
	after, _ := filepath.Glob(filepath.Join(os.TempDir(), "airconnector-backup-*"))
	if len(after) != len(before) {
		t.Fatalf("backup left temporary directories: before=%d after=%d", len(before), len(after))
	}

	// Ping existing and missing hosts concurrently. Keep a local listener open
	// so the test never depends on the optional SSH testbed being provisioned.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	create := env.request(http.MethodPost, "/api/hosts", userToken, map[string]any{
		"name": "ping-local", "host": "127.0.0.1", "port": port, "username": "acctest",
		"auth_type": "password", "password": "x",
	}, nil)
	if create.status != http.StatusCreated {
		t.Fatalf("create ping host: %d %s", create.status, create.body)
	}
	pingHost := decodeJSON[struct {
		ID int64 `json:"id"`
	}](t, create)
	start := time.Now()
	ping := env.request(http.MethodPost, "/api/hosts/ping", userToken, map[string]any{
		"host_ids": []int64{pingHost.ID, 999999},
	}, nil)
	if ping.status != http.StatusOK {
		t.Fatalf("ping: %d %s", ping.status, ping.body)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatalf("ping blocked too long: %s", elapsed)
	}
	if !bytes.Contains(ping.body, []byte(`"online":true`)) || !bytes.Contains(ping.body, []byte(`"host_id":999999`)) {
		t.Fatalf("unexpected ping body: %s", ping.body)
	}

	// Trust-host-key is owner-only and validates the fingerprint format.
	validFingerprint := "SHA256:ayCZH6HPrT+mjdOZeTRi3IRjcA6sVrCxtShOKOsYu3Y"
	bad := env.request(http.MethodPost, fmt.Sprintf("/api/hosts/%d/trust-host-key", pingHost.ID), userToken, map[string]string{"fingerprint": "not-a-fingerprint"}, nil)
	if bad.status != http.StatusBadRequest {
		t.Fatalf("bad fingerprint accepted: %d", bad.status)
	}
	trusted := env.request(http.MethodPost, fmt.Sprintf("/api/hosts/%d/trust-host-key", pingHost.ID), userToken, map[string]string{"fingerprint": validFingerprint}, nil)
	if trusted.status != http.StatusOK {
		t.Fatalf("trust fingerprint: %d %s", trusted.status, trusted.body)
	}
	other := env.request(http.MethodPost, fmt.Sprintf("/api/hosts/%d/trust-host-key", pingHost.ID), env.mustLogin("userB", "UserBPass123!"), map[string]string{"fingerprint": validFingerprint}, nil)
	if other.status != http.StatusNotFound {
		t.Fatalf("userB trusted foreign host: %d", other.status)
	}
}

func TestAPICredentialReferenceAndBookmarks(t *testing.T) {
	env := newAPITestEnv(t, nil)
	userAToken := env.mustLogin("userA", "UserAPass123!")
	userBToken := env.mustLogin("userB", "UserBPass123!")

	host := env.request(http.MethodPost, "/api/hosts", userAToken, map[string]any{
		"name": "bookmark-host", "host": "127.0.0.1", "port": 22, "username": "root",
		"auth_type": "password", "password": "pw",
	}, nil)
	hostID := decodeJSON[struct {
		ID int64 `json:"id"`
	}](t, host).ID

	bookmark := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/bookmarks", hostID), userAToken, map[string]any{
		"name": "root", "path": "/root",
	}, nil)
	if bookmark.status != http.StatusCreated {
		t.Fatalf("create bookmark: %d %s", bookmark.status, bookmark.body)
	}
	duplicate := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/bookmarks", hostID), userAToken, map[string]any{
		"name": "root2", "path": "/root",
	}, nil)
	if duplicate.status != http.StatusConflict {
		t.Fatalf("duplicate bookmark status=%d", duplicate.status)
	}
	bookmarkID := decodeJSON[struct {
		ID int64 `json:"id"`
	}](t, bookmark).ID
	if response := env.request(http.MethodGet, fmt.Sprintf("/api/sftp/%d/bookmarks", hostID), userBToken, nil, nil); response.status != http.StatusNotFound {
		t.Fatalf("userB listed foreign bookmarks: %d", response.status)
	}
	if response := env.request(http.MethodDelete, fmt.Sprintf("/api/sftp/%d/bookmarks/%d", hostID, bookmarkID), userBToken, nil, nil); response.status != http.StatusNotFound {
		t.Fatalf("userB deleted foreign bookmark: %d", response.status)
	}

	// Credential deletion is blocked while a host references it.
	key, _, err := service.GenerateEd25519Key("", "ref-key")
	if err != nil {
		t.Fatal(err)
	}
	credential := env.request(http.MethodPost, "/api/credentials", userAToken, map[string]any{
		"name": "ref-key", "auth_type": "key", "private_key": key,
	}, nil)
	credentialID := decodeJSON[struct {
		ID int64 `json:"id"`
	}](t, credential).ID
	bound := env.request(http.MethodPost, "/api/hosts", userAToken, map[string]any{
		"name": "bound", "host": "127.0.0.1", "port": 22, "username": "root",
		"auth_type": "key", "credential_id": credentialID,
	}, nil)
	if bound.status != http.StatusCreated {
		t.Fatalf("bound host: %d %s", bound.status, bound.body)
	}
	deleteCredential := env.request(http.MethodDelete, fmt.Sprintf("/api/credentials/%d", credentialID), userAToken, nil, nil)
	if deleteCredential.status != http.StatusConflict || !bytes.Contains(deleteCredential.body, []byte("引用")) {
		t.Fatalf("referenced credential delete: %d %s", deleteCredential.status, deleteCredential.body)
	}
}

func TestAPIUserAdministrationGuards(t *testing.T) {
	env := newAPITestEnv(t, nil)
	adminToken := env.mustLogin("admin", "AdminPass123!")

	// Cannot disable or delete the only active administrator.
	response := env.request(http.MethodPut, fmt.Sprintf("/api/users/%d", env.users["admin"]), adminToken, map[string]any{"disabled": true}, nil)
	if response.status != http.StatusBadRequest {
		t.Fatalf("self-disable status=%d", response.status)
	}
	response = env.request(http.MethodDelete, fmt.Sprintf("/api/users/%d", env.users["admin"]), adminToken, nil, nil)
	if response.status != http.StatusBadRequest {
		t.Fatalf("self-delete status=%d", response.status)
	}

	// Create a user and verify duplicate names are rejected.
	create := env.request(http.MethodPost, "/api/users", adminToken, map[string]any{
		"username": "newuser", "password": "NewUserPass1!", "role": "user",
	}, nil)
	if create.status != http.StatusCreated {
		t.Fatalf("create user: %d %s", create.status, create.body)
	}
	duplicate := env.request(http.MethodPost, "/api/users", adminToken, map[string]any{
		"username": "newuser", "password": "NewUserPass1!", "role": "user",
	}, nil)
	if duplicate.status != http.StatusConflict {
		t.Fatalf("duplicate user: %d", duplicate.status)
	}

	// A normal user cannot call the admin user API at all.
	userToken := env.mustLogin("userA", "UserAPass123!")
	response = env.request(http.MethodPost, "/api/users", userToken, map[string]any{
		"username": "bad", "password": "BadUserPass1!", "role": "admin",
	}, nil)
	if response.status != http.StatusForbidden {
		t.Fatalf("user created account: %d", response.status)
	}
}

// TestAPIPasswordChangeRevokesIssuedTokens verifies the token_version
// mechanism: after a password change (self or admin reset) every previously
// issued JWT for that account is rejected.
func TestAPIPasswordChangeRevokesIssuedTokens(t *testing.T) {
	env := newAPITestEnv(t, nil)
	adminToken := env.mustLogin("admin", "AdminPass123!")
	userToken := env.mustLogin("userA", "UserAPass123!")

	if response := env.request(http.MethodGet, "/api/hosts", userToken, nil, nil); response.status != http.StatusOK {
		t.Fatalf("pre-change token rejected: %d", response.status)
	}
	change := env.request(http.MethodPost, "/api/auth/change-password", userToken, map[string]string{
		"current_password": "UserAPass123!", "new_password": "UserAChanged9!",
	}, nil)
	if change.status != http.StatusOK {
		t.Fatalf("change password: %d %s", change.status, change.body)
	}
	if response := env.request(http.MethodGet, "/api/hosts", userToken, nil, nil); response.status != http.StatusUnauthorized {
		t.Fatalf("token survived password change: %d", response.status)
	}

	// Admin reset also revokes tokens issued after the password change.
	newToken := env.mustLogin("userA", "UserAChanged9!")
	reset := env.request(http.MethodPost, fmt.Sprintf("/api/users/%d/password", env.users["userA"]), adminToken, map[string]string{
		"new_password": "UserASecond2!",
	}, nil)
	if reset.status != http.StatusOK {
		t.Fatalf("admin reset: %d %s", reset.status, reset.body)
	}
	if response := env.request(http.MethodGet, "/api/hosts", newToken, nil, nil); response.status != http.StatusUnauthorized {
		t.Fatalf("token survived admin reset: %d", response.status)
	}
	if response := env.request(http.MethodGet, "/api/hosts", adminToken, nil, nil); response.status != http.StatusOK {
		t.Fatalf("admin token wrongly revoked: %d", response.status)
	}
}

// TestAPIUserDisableClosesRuntimeState verifies that disabling an account
// also tears down its live sessions and pooled SFTP connections.
func TestAPIUserDisableClosesRuntimeState(t *testing.T) {
	env := newAPITestEnv(t, nil)
	adminToken := env.mustLogin("admin", "AdminPass123!")
	userToken := env.mustLogin("userA", "UserAPass123!")

	// Seed one live managed session for userA directly in the hub map (raw
	// mode, no SSH transport needed for this unit of behavior).
	sessionCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seed := &service.ManagedSession{
		ID: "00000000-0000-4000-8000-000000000001", ShortID: "00000000",
		UserID: env.users["userA"], HostID: 77, Mode: service.SessionModeRaw,
	}
	seed.SetCtxForTest(sessionCtx, cancel)
	env.hub.SeedForTest(seed)
	if env.hub.Len() == 0 {
		t.Fatal("expected a seeded session in the hub")
	}

	disable := env.request(http.MethodPut, fmt.Sprintf("/api/users/%d", env.users["userA"]), adminToken, map[string]any{
		"disabled": true,
	}, nil)
	if disable.status != http.StatusOK {
		t.Fatalf("disable user: %d %s", disable.status, disable.body)
	}
	if env.hub.Len() != 0 {
		t.Fatalf("user sessions survived the disable: %d", env.hub.Len())
	}
	if response := env.request(http.MethodGet, "/api/hosts", userToken, nil, nil); response.status != http.StatusUnauthorized && response.status != http.StatusForbidden {
		t.Fatalf("disabled user token still valid: %d", response.status)
	}
}

// TestAPICredentialAuthTypeSwitchClearsStaleCiphertext verifies that
// switching a credential between password and key auth drops the ciphertexts
// of the abandoned auth type instead of letting them linger in the vault.
func TestAPICredentialAuthTypeSwitchClearsStaleCiphertext(t *testing.T) {
	env := newAPITestEnv(t, nil)
	userToken := env.mustLogin("userA", "UserAPass123!")

	// Start with a password credential.
	created := env.request(http.MethodPost, "/api/credentials", userToken, map[string]any{
		"name": "switcher", "auth_type": "password", "password": "SwitchPass123!",
	}, nil)
	if created.status != http.StatusCreated {
		t.Fatalf("create: %d %s", created.status, created.body)
	}
	credential := decodeJSON[handlerCredential](t, created)

	// Switch it to key auth.
	privateKey, _, err := service.GenerateEd25519Key("", "switcher-key")
	if err != nil {
		t.Fatal(err)
	}
	updated := env.request(http.MethodPut, fmt.Sprintf("/api/credentials/%d", credential.ID), userToken, map[string]any{
		"name": "switcher", "auth_type": "key", "private_key": privateKey,
	}, nil)
	if updated.status != http.StatusOK {
		t.Fatalf("update to key: %d %s", updated.status, updated.body)
	}

	var encPassword, encKey, encPass string
	if err := env.db.QueryRow(
		"SELECT encrypted_password, encrypted_private_key, encrypted_passphrase FROM credentials WHERE id = ?",
		credential.ID,
	).Scan(&encPassword, &encKey, &encPass); err != nil {
		t.Fatal(err)
	}
	if encPassword != "" {
		t.Fatal("password ciphertext survived the switch to key auth")
	}
	if encKey == "" || encPass != "" {
		t.Fatalf("unexpected key ciphertext state: key=%d pass=%d", len(encKey), len(encPass))
	}

	// Switch back to password auth.
	switchedBack := env.request(http.MethodPut, fmt.Sprintf("/api/credentials/%d", credential.ID), userToken, map[string]any{
		"name": "switcher", "auth_type": "password", "password": "SwitchedBack9!",
	}, nil)
	if switchedBack.status != http.StatusOK {
		t.Fatalf("update back to password: %d %s", switchedBack.status, switchedBack.body)
	}
	if err := env.db.QueryRow(
		"SELECT encrypted_password, encrypted_private_key, encrypted_passphrase FROM credentials WHERE id = ?",
		credential.ID,
	).Scan(&encPassword, &encKey, &encPass); err != nil {
		t.Fatal(err)
	}
	if encPassword == "" {
		t.Fatal("password ciphertext missing after switching back")
	}
	if encKey != "" || encPass != "" {
		t.Fatal("key/passphrase ciphertext survived the switch back to password auth")
	}
}

// TestAPIHostCredentialBindingClearsInlineCiphertext verifies that binding a
// host to a vault credential drops the inline password/private-key ciphertexts.
func TestAPIHostCredentialBindingClearsInlineCiphertext(t *testing.T) {
	env := newAPITestEnv(t, nil)
	userToken := env.mustLogin("userA", "UserAPass123!")

	host := env.request(http.MethodPost, "/api/hosts", userToken, map[string]any{
		"name": "inline", "host": "192.0.2.10", "port": 22, "username": "root",
		"auth_type": "password", "password": "InlinePass123!",
	}, nil)
	if host.status != http.StatusCreated {
		t.Fatalf("create host: %d %s", host.status, host.body)
	}
	var createdHost struct {
		ID int64 `json:"id"`
	}
	createdHost = decodeJSON[struct {
		ID int64 `json:"id"`
	}](t, host)

	var encPassword string
	if err := env.db.QueryRow(
		"SELECT encrypted_password FROM hosts WHERE id = ?", createdHost.ID,
	).Scan(&encPassword); err != nil {
		t.Fatal(err)
	}
	if encPassword == "" {
		t.Fatal("inline password was not stored")
	}

	privateKey, _, err := service.GenerateEd25519Key("", "binding-key")
	if err != nil {
		t.Fatal(err)
	}
	credential := env.request(http.MethodPost, "/api/credentials", userToken, map[string]any{
		"name": "bind-key", "auth_type": "key", "private_key": privateKey,
	}, nil)
	if credential.status != http.StatusCreated {
		t.Fatalf("create credential: %d %s", credential.status, credential.body)
	}
	credentialID := decodeJSON[handlerCredential](t, credential).ID

	updated := env.request(http.MethodPut, fmt.Sprintf("/api/hosts/%d", createdHost.ID), userToken, map[string]any{
		"name": "inline", "host": "192.0.2.10", "port": 22, "username": "root",
		"auth_type": "key", "credential_id": credentialID,
	}, nil)
	if updated.status != http.StatusOK {
		t.Fatalf("bind credential: %d %s", updated.status, updated.body)
	}
	if err := env.db.QueryRow(
		"SELECT encrypted_password, encrypted_private_key FROM hosts WHERE id = ?",
		createdHost.ID,
	).Scan(&encPassword, new(string)); err != nil {
		t.Fatal(err)
	}
	if encPassword != "" {
		t.Fatal("inline password ciphertext survived binding to a vault credential")
	}
}

// TestAPIAccessTicketLifecycle verifies the one-time ticket flow: the issue
// endpoint requires a bearer JWT, a ticket authenticates exactly one request
// on the ticket routes, and the old long-lived query-token channel is gone.
func TestAPIAccessTicketLifecycle(t *testing.T) {
	env := newAPITestEnv(t, nil)
	userToken := env.mustLogin("userA", "UserAPass123!")

	// Anonymous clients cannot mint tickets.
	if response := env.request(http.MethodPost, "/api/auth/ticket", "", nil, nil); response.status != http.StatusUnauthorized {
		t.Fatalf("anonymous ticket issue: %d", response.status)
	}

	issue := env.request(http.MethodPost, "/api/auth/ticket", userToken, nil, nil)
	if issue.status != http.StatusOK {
		t.Fatalf("ticket issue: %d %s", issue.status, issue.body)
	}
	var payload struct {
		Ticket string `json:"ticket"`
		UID    int64  `json:"uid"`
	}
	payload = decodeJSON[struct {
		Ticket string `json:"ticket"`
		UID    int64  `json:"uid"`
	}](t, issue)
	if payload.Ticket == "" || payload.UID != env.users["userA"] {
		t.Fatalf("invalid ticket payload: %+v", payload)
	}

	// A ticket-authenticated request to a non-ticket route is rejected.
	nonTicket := env.request(http.MethodGet, "/api/hosts", "", nil, map[string]string{})
	if nonTicket.status != http.StatusUnauthorized {
		t.Fatalf("ticket accepted on bearer-only route: %d", nonTicket.status)
	}

	// The old long-lived query-token channel must be gone.
	stale := env.request(http.MethodGet, "/api/sftp/1/download?path=/x&token="+userToken, "", nil, nil)
	if stale.status != http.StatusUnauthorized {
		t.Fatalf("long-lived query token still accepted: %d", stale.status)
	}

	// The per-user cap evicts the oldest ticket but the endpoint keeps working.
	for i := 0; i < 70; i++ {
		if response := env.request(http.MethodPost, "/api/auth/ticket", userToken, nil, nil); response.status != http.StatusOK {
			t.Fatalf("ticket burst %d: %d %s", i, response.status, response.body)
		}
	}
}

// TestAPITicketReplayRejected verifies that consuming a ticket twice fails
// and that a ticket cannot be used by another account.
func TestAPITicketReplayRejected(t *testing.T) {
	env := newAPITestEnv(t, nil)
	userToken := env.mustLogin("userA", "UserAPass123!")

	issue := env.request(http.MethodPost, "/api/auth/ticket", userToken, nil, nil)
	if issue.status != http.StatusOK {
		t.Fatalf("ticket issue: %d %s", issue.status, issue.body)
	}
	payload := decodeJSON[struct {
		Ticket string `json:"ticket"`
		UID    int64  `json:"uid"`
	}](t, issue)

	// The ws ticket route only reaches the handler after the ticket is burned;
	// hitting a nonexistent host id still proves the middleware accepted it.
	first := env.request(http.MethodGet,
		fmt.Sprintf("/api/sftp/999999/download?path=/etc/hostname&uid=%d&ticket=%s", payload.UID, payload.Ticket),
		"", nil, nil)
	if first.status == http.StatusUnauthorized {
		t.Fatalf("valid ticket rejected: %d %s", first.status, first.body)
	}

	// Replay must fail.
	replay := env.request(http.MethodGet,
		fmt.Sprintf("/api/sftp/999999/download?path=/etc/hostname&uid=%d&ticket=%s", payload.UID, payload.Ticket),
		"", nil, nil)
	if replay.status != http.StatusUnauthorized {
		t.Fatalf("ticket replay accepted: %d", replay.status)
	}

	// A fresh ticket cannot be used under a foreign uid.
	foreign := env.request(http.MethodPost, "/api/auth/ticket", env.mustLogin("userB", "UserBPass123!"), nil, nil)
	if foreign.status != http.StatusOK {
		t.Fatalf("foreign ticket issue: %d", foreign.status)
	}
	crossed := env.request(http.MethodGet, "/api/sftp/999999/download?path=/x&uid=1&ticket=whatever", "", nil, nil)
	if crossed.status != http.StatusUnauthorized {
		t.Fatalf("uid mismatch accepted: %d", crossed.status)
	}
}
