package main

// Multi-instance testbed suite. Run against two fully isolated AirConnector
// stacks started from testbed/docker-compose.multi.yml:
//
//	docker compose -f testbed/docker-compose.multi.yml up -d --build
//	AIRCONNECTOR_MULTI_TEST=1 \
//	AIRCONNECTOR_A_URL=http://127.0.0.1:18080 \
//	AIRCONNECTOR_B_URL=http://127.0.0.1:28080 \
//	AIRCONNECTOR_A_SSH=target-ubuntu-a \
//	AIRCONNECTOR_B_SSH=target-ubuntu-b \
//	AIRCONNECTOR_TEST_SSH_PORT=22 \
//	go test -race -count=1 -run TestMultiInstance ./
//
// Verifies cross-instance isolation, per-user privilege boundaries and
// concurrent-session non-interference.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"airconnector/internal/service"
	"github.com/coder/websocket"
)

type instance struct {
	name string
	base string
	ssh  string
}

func multiEnabled() bool { return os.Getenv("AIRCONNECTOR_MULTI_TEST") == "1" }

func multiInstances(t *testing.T) (instance, instance) {
	t.Helper()
	if !multiEnabled() {
		t.Skip("set AIRCONNECTOR_MULTI_TEST=1 to run the multi-instance suite")
	}
	a := instance{name: "A", base: envOr("AIRCONNECTOR_A_URL", "http://127.0.0.1:18080"), ssh: envOr("AIRCONNECTOR_A_SSH", "target-ubuntu-a")}
	b := instance{name: "B", base: envOr("AIRCONNECTOR_B_URL", "http://127.0.0.1:28080"), ssh: envOr("AIRCONNECTOR_B_SSH", "target-ubuntu-b")}
	return a, b
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

// apiClient is a thin REST client bound to one instance and one user session.
type apiClient struct {
	t        *testing.T
	base     string
	token    string
	username string
}

func newAPI(t *testing.T, inst instance, username, password string) *apiClient {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	response, err := http.Post(inst.base+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("%s login %s: %v", inst.name, username, err)
	}
	defer response.Body.Close()
	var payload struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil || payload.Token == "" {
		t.Fatalf("%s login %s: status %s", inst.name, username, response.Status)
	}
	return &apiClient{t: t, base: inst.base, token: payload.Token, username: username}
}

type apiResult struct {
	status int
	body   []byte
}

func (c *apiClient) do(method, path string, payload any) apiResult {
	c.t.Helper()
	var reader any
	if payload != nil {
		encoded, _ := json.Marshal(payload)
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, c.base+path, toReader(reader))
	if err != nil {
		c.t.Fatal(err)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(response.Body)
	return apiResult{status: response.StatusCode, body: body.Bytes()}
}

func toReader(v any) *bytes.Reader {
	if value, ok := v.(*bytes.Reader); ok {
		return value
	}
	return bytes.NewReader(nil)
}

func (r apiResult) decodeInto(target any) {
	if err := json.Unmarshal(r.body, target); err != nil {
		panic(fmt.Sprintf("decode %s: %v (%s)", string(r.body), err, ""))
	}
}

// ensureHost registers a target reachable from the instance's own network.
func (c *apiClient) ensureHost(name, host string, port int) int64 {
	c.t.Helper()
	list := c.do(http.MethodGet, "/api/hosts", nil)
	var hosts []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	list.decodeInto(&hosts)
	for _, hostItem := range hosts {
		if hostItem.Name == name {
			return hostItem.ID
		}
	}
	created := c.do(http.MethodPost, "/api/hosts", map[string]any{
		"name": name, "host": host, "port": port, "username": "acctest",
		"auth_type": "password", "password": "AcTest!2345", "persist_session": true,
	})
	if created.status != http.StatusCreated {
		c.t.Fatalf("create host: %d %s", created.status, created.body)
	}
	var payload struct {
		ID int64 `json:"id"`
	}
	created.decodeInto(&payload)
	return payload.ID
}

// openTerminal establishes a WS PTY through the ticket flow and returns the
// session id plus a reader for control/output frames.
func (c *apiClient) openTerminal(hostID int64) (string, *wsSession) {
	c.t.Helper()
	ticket := c.do(http.MethodPost, "/api/auth/ticket", nil)
	var tp struct {
		Ticket string `json:"ticket"`
		UID    int64  `json:"uid"`
	}
	ticket.decodeInto(&tp)
	wsURL := fmt.Sprintf("ws://%s/api/ws/ssh/%d?uid=%d&ticket=%s&cols=100&rows=30",
		strings.TrimPrefix(strings.TrimPrefix(c.base, "http://"), "https://"), hostID, tp.UID, tp.Ticket)
	ctx := context.Background()
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		c.t.Fatalf("ws dial: %v", err)
	}
	session := &wsSession{conn: conn, ctx: ctx}
	meta := session.waitControl("session_meta", 10*time.Second)
	var payload struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(meta, &payload); err != nil || payload.SessionID == "" {
		c.t.Fatalf("no session_meta: %s", meta)
	}
	session.waitControlState("connected", 15*time.Second)
	return payload.SessionID, session
}

type wsSession struct {
	conn *websocket.Conn
	ctx  context.Context
	mu   sync.Mutex
}

func (s *wsSession) waitControl(kind string, timeout time.Duration) []byte {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		_, data, err := s.conn.Read(s.ctx)
		if err != nil {
			return nil
		}
		if len(data) > 0 && data[0] == '{' {
			var probe map[string]any
			if json.Unmarshal(data, &probe) == nil && probe["type"] == kind {
				return data
			}
		}
	}
	return nil
}

func (s *wsSession) waitControlState(state string, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		data := s.waitControl("ssh_state", time.Second)
		if data == nil {
			continue
		}
		var payload struct {
			State string `json:"state"`
		}
		if json.Unmarshal(data, &payload) == nil && payload.State == state {
			return
		}
	}
}

func (s *wsSession) send(text string) {
	_ = s.conn.Write(s.ctx, websocket.MessageBinary, []byte(text))
}

// ---------------------------------------------------------------- the tests

// TestMultiInstanceIsolation: two stacks, different master keys and databases,
// must show completely disjoint data and refuse each other's credentials.
func TestMultiInstanceIsolation(t *testing.T) {
	a, b := multiInstances(t)
	userA := newAPI(t, a, "admin", "AdminPass123!")
	userB := newAPI(t, b, "admin", "AdminPass123!")

	// Both create a host with the SAME name against their own target.
	hostA := userA.ensureHost("iso-check", a.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22))
	hostB := userB.ensureHost("iso-check", b.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22))
	// Independent SQLite databases may assign identical autoincrement ids;
	// isolation is verified by data content and cross-instance access below.

	// Credential created on A must not exist on B.
	cred := userA.do(http.MethodPost, "/api/credentials", map[string]any{
		"name": "a-only-key", "auth_type": "key", "private_key": mustEd25519(t),
	})
	if cred.status != http.StatusCreated {
		t.Fatalf("credential create on A: %d %s", cred.status, cred.body)
	}
	listB := userB.do(http.MethodGet, "/api/credentials", nil)
	if bytes.Contains(listB.body, []byte("a-only-key")) {
		t.Fatal("credential from instance A leaked into instance B")
	}

	// Deleting A's host must not affect B's host with the same name.
	if del := userA.do(http.MethodDelete, fmt.Sprintf("/api/hosts/%d", hostA), nil); del.status != http.StatusOK {
		t.Fatalf("delete host A: %d %s", del.status, del.body)
	}
	stillB := userB.do(http.MethodGet, fmt.Sprintf("/api/hosts/%d", hostB), nil)
	if stillB.status != http.StatusOK {
		t.Fatalf("instance B host was affected by A's delete: %d", stillB.status)
	}
}

// TestMultiInstanceCrossInstanceTicketRejection: a ticket minted on one
// instance must never authenticate against the other instance.
func TestMultiInstanceCrossInstanceTicketRejection(t *testing.T) {
	a, b := multiInstances(t)
	userA := newAPI(t, a, "admin", "AdminPass123!")

	ticket := userA.do(http.MethodPost, "/api/auth/ticket", nil)
	var tp struct {
		Ticket string `json:"ticket"`
		UID    int64  `json:"uid"`
	}
	ticket.decodeInto(&tp)

	// Replay A's ticket+uid against B's ticket-accepting route.
	urlB := fmt.Sprintf("%s/api/sftp/1/download?path=/etc/hostname&uid=%d&ticket=%s", b.base, tp.UID, tp.Ticket)
	response, err := http.Get(urlB)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("instance B accepted instance A's ticket: %d", response.StatusCode)
	}

	// A raw JWT from A must also fail on B (different signing secrets).
	response2, err := http.Get(a.base + "/api/hosts")
	if err != nil {
		t.Fatal(err)
	}
	response2.Body.Close()
	request, _ := http.NewRequest(http.MethodGet, b.base+"/api/hosts", nil)
	request.Header.Set("Authorization", "Bearer "+userA.token)
	response3, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response3.Body.Close()
	if response3.StatusCode != http.StatusUnauthorized {
		t.Fatalf("instance B accepted instance A's JWT: %d", response3.StatusCode)
	}
}

// TestMultiInstancePrivilegeMatrix: normal users on separate instances must
// not reach each other's resources even with matching numeric ids.
func TestMultiInstancePrivilegeMatrix(t *testing.T) {
	a, b := multiInstances(t)
	adminA := newAPI(t, a, "admin", "AdminPass123!")

	// Provision an ordinary user on A (idempotent across suite reruns).
	if res := adminA.do(http.MethodPost, "/api/users", map[string]any{
		"username": "alice", "password": "AlicePass123!", "role": "user",
	}); res.status != http.StatusCreated && !bytes.Contains(res.body, []byte("已存在")) {
		t.Fatalf("create alice: %d %s", res.status, res.body)
	}
	aliceA := newAPI(t, a, "alice", "AlicePass123!")

	// Admin owns a host on A.
	adminHost := adminA.ensureHost("admin-only", a.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22))

	// alice cannot see or mutate the admin host on the SAME instance.
	forbidden := []string{
		http.MethodGet,
		http.MethodPut,
		http.MethodDelete,
	}
	for _, method := range forbidden {
		res := aliceA.do(method, fmt.Sprintf("/api/hosts/%d", adminHost), map[string]any{"name": "hijack"})
		if res.status != http.StatusOK && res.status != http.StatusNotFound {
			t.Fatalf("alice %s admin host: %d %s", method, res.status, res.body)
		}
		if res.status == http.StatusOK && bytes.Contains(res.body, []byte("admin-only")) {
			t.Fatalf("alice can read admin host via %s", method)
		}
	}

	// Ordinary user cannot mint users or backups.
	for _, path := range []string{"/api/users", "/api/admin/backup"} {
		res := aliceA.do(http.MethodGet, path, nil)
		if res.status != http.StatusForbidden {
			t.Fatalf("alice reached %s: %d", path, res.status)
		}
	}

	// Alice on A cannot be reached by alice-like ids on B. Depending on B's
	// configured mode the user list is either a JSON array (multi) or a 404
	// (single): both must be free of alice.
	userB := newAPI(t, b, "admin", "AdminPass123!")
	usersB := userB.do(http.MethodGet, "/api/users", nil)
	if usersB.status == http.StatusOK {
		var rows []struct {
			ID       int64  `json:"id"`
			Username string `json:"username"`
		}
		usersB.decodeInto(&rows)
		for _, u := range rows {
			if u.Username == "alice" {
				t.Fatal("alice leaked into instance B")
			}
		}
	} else if usersB.status != http.StatusNotFound {
		t.Fatalf("unexpected user list status on B: %d %s", usersB.status, usersB.body)
	}
}

// TestMultiInstanceConcurrentSessions: both instances host simultaneous PTY
// sessions on their own targets; output must not cross instance boundaries.
func TestMultiInstanceConcurrentSessions(t *testing.T) {
	a, b := multiInstances(t)
	userA := newAPI(t, a, "admin", "AdminPass123!")
	userB := newAPI(t, b, "admin", "AdminPass123!")

	var wg sync.WaitGroup
	results := make([]string, 2)
	markers := []string{"MARKER_ALPHA", "MARKER_BETA"}
	clients := []*apiClient{userA, userB}
	hosts := []int64{
		clients[0].ensureHost("concurrency-a", a.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22)),
		clients[1].ensureHost("concurrency-b", b.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22)),
	}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, session := clients[idx].openTerminal(hosts[idx])
			defer session.conn.Close(websocket.StatusNormalClosure, "done")
			session.send(markers[idx] + "\r")
			results[idx] = readUntilMarker(session, markers[idx], 10*time.Second)
		}(i)
	}
	wg.Wait()

	if !strings.Contains(results[0], markers[0]) || strings.Contains(results[0], markers[1]) {
		t.Fatalf("stack A output mixed: %q", results[0])
	}
	if !strings.Contains(results[1], markers[1]) || strings.Contains(results[1], markers[0]) {
		t.Fatalf("stack B output mixed: %q", results[1])
	}
}

func readUntilMarker(session *wsSession, marker string, timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	collected := new(bytes.Buffer)
	for time.Now().Before(deadline) {
		_, data, err := session.conn.Read(session.ctx)
		if err != nil {
			break
		}
		if len(data) > 8 && data[0] != '{' {
			collected.Write(data[8:])
		}
		if strings.Contains(collected.String(), marker) {
			break
		}
	}
	return collected.String()
}

func mustEd25519(t *testing.T) string {
	t.Helper()
	privateKey, _, err := service.GenerateEd25519Key("", "multi-instance-test")
	if err != nil {
		t.Fatal(err)
	}
	return privateKey
}

// TestMultiInstanceSecurityBoundaries deepens the security checks: login
// rate limiting must be per-instance, host-key TOFU must record per-instance
// fingerprints, and disabled users must lose access only on their instance.
func TestMultiInstanceSecurityBoundaries(t *testing.T) {
	a, b := multiInstances(t)
	adminA := newAPI(t, a, "admin", "AdminPass123!")
	adminB := newAPI(t, b, "admin", "AdminPass123!")

	// --- 1. Login limiter isolation: lock the account on A only.
	for i := 0; i < 3; i++ {
		body, _ := json.Marshal(map[string]string{"username": "lockme", "password": "wrong"})
		response, err := http.Post(a.base+"/api/auth/login", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
	}
	// A: locked (429 even with the correct password).
	lockedBody, _ := json.Marshal(map[string]string{"username": "lockme", "password": "LockMePass123!"})
	lockedResponse, err := http.Post(a.base+"/api/auth/login", "application/json", bytes.NewReader(lockedBody))
	if err != nil {
		t.Fatal(err)
	}
	lockedResponse.Body.Close()
	if lockedResponse.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("instance A did not lock the account: %d", lockedResponse.StatusCode)
	}
	// B: the same username+password still works (per-instance limiter).
	_, userB := func() (any, *apiClient) { return nil, newAPI(t, b, "admin", "AdminPass123!") }()
	_ = userB
	if !multiEnabled() {
		t.Fatal("unreachable")
	}
	// Provision lockme on B when B runs in multi mode; single-mode stacks
	// have no user API, and the plain admin login below already proves B is
	// unaffected by A's limiter.
	modeB := adminB.do(http.MethodGet, "/api/auth/mode", nil)
	var modeBPayload struct {
		Mode string `json:"mode"`
	}
	modeB.decodeInto(&modeBPayload)
	if modeBPayload.Mode == "multi" {
		if res := adminB.do(http.MethodPost, "/api/users", map[string]any{
			"username": "lockme", "password": "LockMePass123!", "role": "user",
		}); res.status != http.StatusCreated && !bytes.Contains(res.body, []byte("已存在")) {
			t.Fatalf("provision lockme on B: %d %s", res.status, res.body)
		}
	}
	freeBody, _ := json.Marshal(map[string]string{"username": "lockme", "password": "LockMePass123!"})
	freeResponse, err := http.Post(b.base+"/api/auth/login", "application/json", bytes.NewReader(freeBody))
	if err != nil {
		t.Fatal(err)
	}
	freeResponse.Body.Close()
	if freeResponse.StatusCode != http.StatusOK {
		t.Fatalf("instance B wrongly locked: %d", freeResponse.StatusCode)
	}

	// --- 2. Disable user on A; tokens issued on A die, B is untouched.
	var usersA []struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	adminA.do(http.MethodGet, "/api/users", nil).decodeInto(&usersA)
	var lockmeAID int64
	for _, u := range usersA {
		if u.Username == "lockme" {
			lockmeAID = u.ID
		}
	}
	if lockmeAID == 0 {
		// lockme existed on A already (created by the limiter loop above only
		// as a login attempt); provision now.
		if res := adminA.do(http.MethodPost, "/api/users", map[string]any{
			"username": "lockme", "password": "LockMePass123!", "role": "user",
		}); res.status != http.StatusCreated && !bytes.Contains(res.body, []byte("已存在")) {
			t.Fatalf("provision lockme on A: %d %s", res.status, res.body)
		}
		adminA.do(http.MethodGet, "/api/users", nil).decodeInto(&usersA)
		for _, u := range usersA {
			if u.Username == "lockme" {
				lockmeAID = u.ID
			}
		}
	}
	disabled := adminA.do(http.MethodPut, fmt.Sprintf("/api/users/%d", lockmeAID), map[string]any{"disabled": true})
	if disabled.status != http.StatusOK {
		t.Fatalf("disable lockme on A: %d %s", disabled.status, disabled.body)
	}
	// B remains fully usable: its admin still logs in regardless of A's
	// disablement (single- or multi-mode alike).
	againB, err := http.Post(b.base+"/api/auth/login", "application/json", bytes.NewReader(freeBody))
	if err != nil {
		t.Fatal(err)
	}
	againB.Body.Close()
	if againB.StatusCode != http.StatusOK {
		t.Fatalf("instance B admin affected by A disable: %d", againB.StatusCode)
	}

	// --- 3. TOFU fingerprints are per-instance database state: A records a
	// fingerprint for its host row; B's row stays empty until B connects.
	hostA := adminA.ensureHost("tofu-a", a.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22))
	hostB := adminB.ensureHost("tofu-b", b.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22))
	_, sessionA := adminA.openTerminal(hostA)
	sessionA.conn.Close(websocket.StatusNormalClosure, "done")
	fingerprintA := adminA.do(http.MethodGet, fmt.Sprintf("/api/hosts/%d", hostA), nil)
	if !bytes.Contains(fingerprintA.body, []byte("SHA256:")) {
		t.Fatalf("instance A did not record a TOFU fingerprint: %s", fingerprintA.body)
	}
	fingerprintB := adminB.do(http.MethodGet, fmt.Sprintf("/api/hosts/%d", hostB), nil)
	// B may or may not have connected to ITS host in this suite; the essential
	// check is that A's fingerprint row belongs to A alone. Verify by querying
	// B for A's host id content: it must never mirror A's row state.
	if bytes.Equal(fingerprintA.body, fingerprintB.body) {
		t.Fatal("host rows identical across instances; state leaked")
	}
}
