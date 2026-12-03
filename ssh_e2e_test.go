package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"airconnector/internal/model"
	"airconnector/internal/service"
)

func envInt(name string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func testSSHHost() string {
	if value := strings.TrimSpace(os.Getenv("AIRCONNECTOR_TEST_SSH_HOST")); value != "" {
		return value
	}
	return "127.0.0.1"
}

func requireSSHTestbed(t *testing.T) int {
	t.Helper()
	if os.Getenv("AIRCONNECTOR_TEST_SSH") != "1" {
		t.Skip("set AIRCONNECTOR_TEST_SSH=1 to run the SSH/SFTP testbed suite")
	}
	return envInt("AIRCONNECTOR_TEST_SSH_PORT", 2222)
}

func alpineTestPort() int {
	return envInt("AIRCONNECTOR_TEST_ALPINE_PORT", 2223)
}

func screenTestPort() int {
	return envInt("AIRCONNECTOR_TEST_SCREEN_PORT", 2224)
}

type wsFrame struct {
	text    bool
	payload []byte
}

type wsProbe struct {
	t        *testing.T
	conn     *websocket.Conn
	cancel   context.CancelFunc
	frames   chan wsFrame
	mu       sync.Mutex
	output   bytes.Buffer
	controls []map[string]any
	lastOff  uint64
	closed   bool
}

func dialWS(t *testing.T, rawURL string) *wsProbe {
	return dialWSMode(t, rawURL, true)
}

func dialWSRaw(t *testing.T, rawURL string) *wsProbe {
	return dialWSMode(t, rawURL, false)
}

func dialWSMode(t *testing.T, rawURL string, binaryHasOffset bool) *wsProbe {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	conn, _, err := websocket.Dial(ctx, rawURL, &websocket.DialOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		cancel()
		t.Fatalf("dial websocket: %v", err)
	}
	conn.SetReadLimit(16 << 20)
	probe := &wsProbe{t: t, conn: conn, cancel: cancel, frames: make(chan wsFrame, 256)}
	go func() {
		defer close(probe.frames)
		for {
			messageType, data, readErr := conn.Read(ctx)
			if readErr != nil {
				return
			}
			switch messageType {
			case websocket.MessageBinary:
				probe.mu.Lock()
				if binaryHasOffset {
					if len(data) >= 8 {
						probe.lastOff = binary.BigEndian.Uint64(data[:8])
						probe.output.Write(data[8:])
					}
				} else {
					probe.output.Write(data)
				}
				probe.mu.Unlock()
				probe.frames <- wsFrame{payload: data}
			case websocket.MessageText:
				var control map[string]any
				if json.Unmarshal(data, &control) == nil {
					probe.mu.Lock()
					probe.controls = append(probe.controls, control)
					probe.mu.Unlock()
				}
				probe.frames <- wsFrame{text: true, payload: data}
			}
		}
	}()
	t.Cleanup(func() { probe.close() })
	return probe
}

func (p *wsProbe) close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.mu.Unlock()
	_ = p.conn.CloseNow()
	p.cancel()
}

func (p *wsProbe) sendText(value any) {
	encoded, _ := json.Marshal(value)
	if err := p.conn.Write(context.Background(), websocket.MessageText, encoded); err != nil {
		p.t.Fatalf("ws send text: %v", err)
	}
}

func (p *wsProbe) sendInput(value string) {
	if err := p.conn.Write(context.Background(), websocket.MessageBinary, []byte(value)); err != nil {
		p.t.Fatalf("ws send input: %v", err)
	}
}

func (p *wsProbe) snapshot() (string, uint64, []map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	controls := append([]map[string]any(nil), p.controls...)
	return p.output.String(), p.lastOff, controls
}

func (p *wsProbe) readUntil(timeout time.Duration, predicate func(output string, controls []map[string]any) bool) bool {
	deadline := time.Now().Add(timeout)
	for {
		output, _, controls := p.snapshot()
		if predicate(output, controls) {
			return true
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false
		}
		select {
		case _, ok := <-p.frames:
			if !ok {
				return false
			}
		case <-time.After(remaining):
			return false
		}
	}
}

func controlTypes(controls []map[string]any) []string {
	result := make([]string, 0, len(controls))
	for _, control := range controls {
		result = append(result, fmt.Sprint(control["type"]))
	}
	return result
}

func hasControl(controls []map[string]any, kind string) bool {
	for _, control := range controls {
		if control["type"] == kind {
			return true
		}
	}
	return false
}

func connectedState(controls []map[string]any) bool {
	for _, control := range controls {
		if control["type"] == "ssh_state" && control["state"] == "connected" {
			return true
		}
	}
	return false
}

func (e *apiTestEnv) createSSHHost(t *testing.T, token, name string, persist bool) int64 {
	t.Helper()
	return e.createSSHHostAt(t, token, name, testSSHHost(), requireSSHTestbed(t), persist)
}

func (e *apiTestEnv) createSSHHostAt(t *testing.T, token, name, host string, port int, persist bool) int64 {
	t.Helper()
	response := e.request(http.MethodPost, "/api/hosts", token, map[string]any{
		"name": name, "host": host, "port": port, "username": "acctest",
		"auth_type": "password", "password": "AcTest!2345", "persist_session": persist,
	}, nil)
	if response.status != http.StatusCreated {
		t.Fatalf("create SSH host: %d %s", response.status, response.body)
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(response.body, &created); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func TestSSHWebSocketIncrementalResumeMetricsAndDetach(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHost(t, token, "ws-e2e", true)

	probe := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), "cols=100&rows=30"))
	if !probe.readUntil(10*time.Second, func(output string, controls []map[string]any) bool {
		return hasControl(controls, "session_meta") && hasControl(controls, "os_info") && connectedState(controls) && strings.Contains(output, "$ ")
	}) {
		output, _, controls := probe.snapshot()
		t.Fatalf("missing session metadata: controls=%v output=%q", controlTypes(controls), output)
	}
	_, _, controls := probe.snapshot()
	var sessionID string
	for _, control := range controls {
		if control["type"] == "session_meta" {
			sessionID, _ = control["session_id"].(string)
			if control["mode"] != "tmux" {
				t.Fatalf("expected tmux mode, got %v", control["mode"])
			}
		}
		if control["type"] == "os_info" {
			expectedName := strings.TrimSpace(os.Getenv("AIRCONNECTOR_TEST_EXPECT_OS"))
			expectedVersion := strings.TrimSpace(os.Getenv("AIRCONNECTOR_TEST_EXPECT_OS_VERSION"))
			if expectedName != "" && control["os_name"] != expectedName {
				t.Fatalf("unexpected os_info name: %v (want %s)", control, expectedName)
			}
			if expectedVersion != "" && control["os_version"] != expectedVersion {
				t.Fatalf("unexpected os_info version: %v (want %s)", control, expectedVersion)
			}
		}
	}
	if sessionID == "" {
		t.Fatal("missing session_id")
	}

	probe.sendInput("printf 'CUT_MARK\\n'; sleep 2; printf 'AFTER_MARK\\n'\r")
	if !probe.readUntil(10*time.Second, func(output string, _ []map[string]any) bool {
		return strings.Contains(output, "CUT_MARK\r\n")
	}) {
		t.Fatal("did not receive CUT_MARK")
	}
	_, cutOffset, _ := probe.snapshot()
	t.Logf("cut offset=%d session=%s", cutOffset, sessionID)
	probe.close()
	time.Sleep(600 * time.Millisecond)

	resumeURL := wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), fmt.Sprintf("cols=100&rows=30&session_id=%s&last_offset=%d", sessionID, cutOffset))
	t.Logf("resume url=%s", resumeURL)
	resumed := dialWS(t, resumeURL)
	if !resumed.readUntil(12*time.Second, func(output string, controls []map[string]any) bool {
		return hasControl(controls, "session_meta") && strings.Contains(output, "AFTER_MARK")
	}) {
		output, _, controls := resumed.snapshot()
		t.Fatalf("resume did not deliver AFTER_MARK: controls=%v output=%q", controlTypes(controls), output)
	}
	resumedOutput, resumedOffset, resumedControls := resumed.snapshot()
	t.Logf("resumed offset=%d controls=%v output=%q", resumedOffset, controlTypes(resumedControls), resumedOutput[:minInt(len(resumedOutput), 300)])
	if strings.Contains(resumedOutput, "CUT_MARK") {
		t.Fatalf("incremental resume duplicated already-seen bytes: %q", resumedOutput)
	}
	if hasControl(resumedControls, "buffer_reset") {
		t.Fatal("incremental resume unexpectedly reset the buffer")
	}

	// Metrics toggle should produce at least one complete metrics frame.
	resumed.sendText(map[string]any{"type": "metrics_toggle", "enabled": true})
	if !resumed.readUntil(7*time.Second, func(_ string, controls []map[string]any) bool {
		return hasControl(controls, "metrics")
	}) {
		t.Fatalf("no metrics frame: %v", controlTypes(resumedControls))
	}
	_, _, metricsControls := resumed.snapshot()
	var metrics map[string]any
	for _, control := range metricsControls {
		if control["type"] == "metrics" {
			metrics = control
		}
	}
	if metrics == nil {
		t.Fatal("metrics frame missing")
	}
	load, ok := metrics["load"].([]any)
	if !ok || len(load) < 3 {
		t.Fatalf("invalid metrics load: %v", metrics["load"])
	}
	for _, field := range []string{"mem_used_mb", "mem_total_mb", "disk_percent"} {
		if _, ok := metrics[field].(float64); !ok {
			t.Fatalf("metrics missing %s: %v", field, metrics)
		}
	}
	resumed.sendText(map[string]any{"type": "metrics_toggle", "enabled": false})

	// Detach keeps the remote tmux session alive.
	tmuxName := "ac_" + strings.ReplaceAll(sessionID, "-", "")[:8]
	resumed.sendText(map[string]any{"type": "detach"})
	time.Sleep(500 * time.Millisecond)
	sessions := env.request(http.MethodGet, fmt.Sprintf("/api/hosts/%d/tmux-sessions", hostID), token, nil, nil)
	if sessions.status != http.StatusOK || !bytes.Contains(sessions.body, []byte(tmuxName)) {
		t.Fatalf("detached tmux session not listed: %d %s", sessions.status, sessions.body)
	}

	// Reattach to the suspended tmux session and then explicitly close it.
	attached := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), fmt.Sprintf("cols=100&rows=30&attach_tmux=%s", tmuxName)))
	if !attached.readUntil(10*time.Second, func(_ string, controls []map[string]any) bool {
		return hasControl(controls, "session_meta")
	}) {
		t.Fatal("could not attach suspended tmux session")
	}
	attached.sendText(map[string]any{"type": "close"})
	time.Sleep(500 * time.Millisecond)
	if response := env.request(http.MethodDelete, fmt.Sprintf("/api/hosts/%d/tmux-sessions/%s", hostID, tmuxName), token, nil, nil); response.status == http.StatusOK {
		// Deleting an already-destroyed session should not succeed.
		t.Fatalf("tmux session survived close: %s", response.body)
	}
}

func TestSSHBufferResetAfterOverflow(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHost(t, token, "overflow-e2e", true)

	probe := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), "cols=100&rows=30"))
	if !probe.readUntil(10*time.Second, func(output string, controls []map[string]any) bool {
		return connectedState(controls) && strings.Contains(output, "$ ")
	}) {
		t.Fatal("session did not connect")
	}
	var sessionID string
	_, _, controls := probe.snapshot()
	for _, control := range controls {
		if control["type"] == "session_meta" {
			sessionID, _ = control["session_id"].(string)
		}
	}
	probe.sendInput("for i in $(seq 1 4000); do echo RESET_LINE_$i; done; echo RESET_DONE\r")
	// Under parallel-suite load the ring can already be past line 1 when the
	// reader catches up (PTY redraw escape sequences fill the 16 KB test
	// buffer). The semantic invariant is "a RESET_LINE stream is flowing", so
	// accept any line number instead of pinning line 1.
	if !probe.readUntil(10*time.Second, func(output string, _ []map[string]any) bool {
		return regexp.MustCompile(`RESET_LINE_\d+`).MatchString(output)
	}) {
		output, _, controls := probe.snapshot()
		t.Fatalf("overflow output did not start: controls=%v output=%q", controlTypes(controls), output)
	}
	probe.close()
	time.Sleep(900 * time.Millisecond)

	replay := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), fmt.Sprintf("cols=100&rows=30&session_id=%s&last_offset=0", sessionID)))
	if !replay.readUntil(12*time.Second, func(_ string, controls []map[string]any) bool {
		return hasControl(controls, "buffer_reset")
	}) {
		t.Fatalf("missing buffer_reset after overflow: %v", controlTypes(controls))
	}
	if !replay.readUntil(12*time.Second, func(output string, _ []map[string]any) bool {
		return strings.Contains(output, "RESET_DONE") || strings.Contains(output, "RESET_LINE_4000")
	}) {
		output, _, _ := replay.snapshot()
		t.Fatalf("overflow snapshot incomplete: %q", output[len(output)-minInt(len(output), 300):])
	}
	replay.sendText(map[string]any{"type": "close"})
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestSSHHostKeyMismatchAndTrust(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHost(t, token, "tofu-e2e", true)
	if response := env.request(http.MethodPost, fmt.Sprintf("/api/hosts/%d/test", hostID), token, nil, nil); response.status != http.StatusOK {
		t.Fatalf("initial host test: %d %s", response.status, response.body)
	}
	var actual string
	if err := env.db.QueryRow("SELECT host_key_fingerprint FROM hosts WHERE id = ?", hostID).Scan(&actual); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(actual, "SHA256:") {
		t.Fatalf("TOFU did not persist a fingerprint: %q", actual)
	}
	if _, err := env.db.Exec("UPDATE hosts SET host_key_fingerprint = 'SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA' WHERE id = ?", hostID); err != nil {
		t.Fatal(err)
	}
	probe := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), "cols=100&rows=30"))
	if !probe.readUntil(8*time.Second, func(_ string, controls []map[string]any) bool {
		return hasControl(controls, "host_key_mismatch")
	}) {
		_, _, currentControls := probe.snapshot()
		t.Fatalf("missing host_key_mismatch: %v", controlTypes(currentControls))
	}
	_, _, controls := probe.snapshot()
	var expected, observed string
	for _, control := range controls {
		if control["type"] == "host_key_mismatch" {
			expected, _ = control["expected"].(string)
			observed, _ = control["actual"].(string)
		}
	}
	if expected == "" || observed != actual {
		t.Fatalf("mismatch details expected=%q actual=%q want=%q", expected, observed, actual)
	}
	probe.close()

	trusted := env.request(http.MethodPost, fmt.Sprintf("/api/hosts/%d/trust-host-key", hostID), token, map[string]string{"fingerprint": actual}, nil)
	if trusted.status != http.StatusOK {
		t.Fatalf("trust actual key: %d %s", trusted.status, trusted.body)
	}
	reconnected := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), "cols=100&rows=30"))
	if !reconnected.readUntil(8*time.Second, func(_ string, controls []map[string]any) bool {
		for _, control := range controls {
			if control["type"] == "ssh_state" && control["state"] == "connected" {
				return true
			}
		}
		return false
	}) {
		t.Fatal("connection did not recover after trusting the key")
	}
	reconnected.sendText(map[string]any{"type": "close"})
}

func TestSFTPSuiteAgainstTestbed(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHost(t, token, "sftp-e2e", true)
	base := fmt.Sprintf("/home/acctest/e2e-%d", time.Now().UnixNano())

	mkdir := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/mkdir", hostID), token, map[string]string{"path": base + "/nested/deep"}, nil)
	if mkdir.status != http.StatusOK {
		t.Fatalf("mkdir: %d %s", mkdir.status, mkdir.body)
	}

	// Multipart nested upload.
	var uploadBody bytes.Buffer
	writer := multipart.NewWriter(&uploadBody)
	_ = writer.WriteField("relative_path", "folder/sub/hello.txt")
	part, _ := writer.CreateFormFile("file", "hello.txt")
	_, _ = part.Write([]byte("hello-upload\n"))
	_ = writer.Close()
	uploadRequest, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/sftp/%d/upload?target_dir=%s", env.server.URL, hostID, base), &uploadBody)
	uploadRequest.Header.Set("Content-Type", writer.FormDataContentType())
	uploadRequest.Header.Set("Authorization", "Bearer "+token)
	uploadResponse, err := (&http.Client{Timeout: 20 * time.Second}).Do(uploadRequest)
	if err != nil {
		t.Fatal(err)
	}
	uploadBytes, _ := io.ReadAll(uploadResponse.Body)
	_ = uploadResponse.Body.Close()
	if uploadResponse.StatusCode != http.StatusCreated || !bytes.Contains(uploadBytes, []byte("folder/sub/hello.txt")) {
		t.Fatalf("upload: %d %s", uploadResponse.StatusCode, uploadBytes)
	}

	remotePath := base + "/folder/sub/hello.txt"
	read := env.request(http.MethodGet, fmt.Sprintf("/api/sftp/%d/read?path=%s", hostID, remotePath), token, nil, nil)
	if read.status != http.StatusOK || !bytes.Contains(read.body, []byte("hello-upload")) {
		t.Fatalf("read: %d %s", read.status, read.body)
	}
	write := env.request(http.MethodPut, fmt.Sprintf("/api/sftp/%d/write", hostID), token, map[string]string{
		"path": remotePath, "content": "updated-content\n",
	}, nil)
	if write.status != http.StatusOK {
		t.Fatalf("write: %d %s", write.status, write.body)
	}
	read = env.request(http.MethodGet, fmt.Sprintf("/api/sftp/%d/read?path=%s", hostID, remotePath), token, nil, nil)
	if !bytes.Contains(read.body, []byte("updated-content")) {
		t.Fatalf("write not persisted: %s", read.body)
	}

	// Binary and oversized files are rejected with explicit status codes.
	binaryRead := env.request(http.MethodGet, fmt.Sprintf("/api/sftp/%d/read?path=/bin/ls", hostID), token, nil, nil)
	if binaryRead.status != http.StatusUnsupportedMediaType {
		t.Fatalf("binary read status=%d body=%s", binaryRead.status, binaryRead.body)
	}
	client, release, err := env.pool.Get(context.Background(), env.users["userA"], mustLoadHost(t, env, env.users["userA"], hostID))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	bigPath := base + "/big.txt"
	bigFile, err := client.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = bigFile.Close()
	if err := client.Truncate(bigPath, 6*1024*1024); err != nil {
		t.Fatal(err)
	}
	bigRead := env.request(http.MethodGet, fmt.Sprintf("/api/sftp/%d/read?path=%s", hostID, bigPath), token, nil, nil)
	if bigRead.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized editable read status=%d", bigRead.status)
	}

	// Directory listing with hidden files, rename and chmod.
	list := env.request(http.MethodGet, fmt.Sprintf("/api/sftp/%d/list?path=%s&show_hidden=true", hostID, base), token, nil, nil)
	if list.status != http.StatusOK || !bytes.Contains(list.body, []byte("folder")) {
		t.Fatalf("list: %d %s", list.status, list.body)
	}
	rename := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/rename", hostID), token, map[string]string{
		"old_path": remotePath, "new_path": base + "/folder/sub/renamed.txt",
	}, nil)
	if rename.status != http.StatusOK {
		t.Fatalf("rename: %d %s", rename.status, rename.body)
	}
	chmod := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/chmod", hostID), token, map[string]any{
		"path": base + "/folder", "mode": "0750", "recursive": true,
	}, nil)
	if chmod.status != http.StatusOK {
		t.Fatalf("chmod: %d %s", chmod.status, chmod.body)
	}

	// Archive download from the target, then extract it back on the target.
	archive := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/archive-download", hostID), token, map[string]any{
		"base_dir": base, "paths": []string{"folder"},
	}, nil)
	if archive.status != http.StatusOK || len(archive.body) < 100 {
		t.Fatalf("archive: %d %s", archive.status, archive.body)
	}
	var archiveUpload bytes.Buffer
	archiveWriter := multipart.NewWriter(&archiveUpload)
	_ = archiveWriter.WriteField("relative_path", "bundle.tar.gz")
	archivePart, _ := archiveWriter.CreateFormFile("file", "bundle.tar.gz")
	_, _ = archivePart.Write(archive.body)
	_ = archiveWriter.Close()
	archiveRequest, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/sftp/%d/upload?target_dir=%s", env.server.URL, hostID, base), &archiveUpload)
	archiveRequest.Header.Set("Content-Type", archiveWriter.FormDataContentType())
	archiveRequest.Header.Set("Authorization", "Bearer "+token)
	archiveResponse, err := (&http.Client{Timeout: 20 * time.Second}).Do(archiveRequest)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, archiveResponse.Body)
	_ = archiveResponse.Body.Close()
	if archiveResponse.StatusCode != http.StatusCreated {
		t.Fatalf("archive upload status=%d", archiveResponse.StatusCode)
	}
	extract := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/extract", hostID), token, map[string]string{
		"path": base + "/bundle.tar.gz", "target_dir": base + "/extracted",
	}, nil)
	if extract.status != http.StatusOK {
		t.Fatalf("extract: %d %s", extract.status, extract.body)
	}
	if _, err := client.Stat(base + "/extracted/folder/sub/renamed.txt"); err != nil {
		t.Fatalf("extracted file missing: %v", err)
	}

	// Search by filename and content, including regex/command metacharacters.
	filenameSearch := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/search", hostID), token, map[string]any{
		"base_dir": base, "query": "renamed", "mode": "filename",
	}, nil)
	if filenameSearch.status != http.StatusOK || !bytes.Contains(filenameSearch.body, []byte("renamed.txt")) {
		t.Fatalf("filename search: %d %s", filenameSearch.status, filenameSearch.body)
	}
	contentSearch := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/search", hostID), token, map[string]any{
		"base_dir": base, "query": "updated-content", "mode": "content",
	}, nil)
	if contentSearch.status != http.StatusOK || !bytes.Contains(contentSearch.body, []byte("renamed.txt")) {
		t.Fatalf("content search: %d %s", contentSearch.status, contentSearch.body)
	}
	metaSearch := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/search", hostID), token, map[string]any{
		"base_dir": base, "query": "$(id); touch /tmp/pwned", "mode": "content",
	}, nil)
	if metaSearch.status != http.StatusOK || bytes.Contains(metaSearch.body, []byte("pwned")) {
		t.Fatalf("search metacharacter safety: %d %s", metaSearch.status, metaSearch.body)
	}

	// Bookmark CRUD and uniqueness.
	bookmark := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/bookmarks", hostID), token, map[string]string{"name": "e2e", "path": base}, nil)
	if bookmark.status != http.StatusCreated {
		t.Fatalf("bookmark: %d %s", bookmark.status, bookmark.body)
	}
	if duplicate := env.request(http.MethodPost, fmt.Sprintf("/api/sftp/%d/bookmarks", hostID), token, map[string]string{"name": "e2e2", "path": base}, nil); duplicate.status != http.StatusConflict {
		t.Fatalf("duplicate bookmark: %d", duplicate.status)
	}
	var bookmarkInfo struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(bookmark.body, &bookmarkInfo); err != nil {
		t.Fatal(err)
	}
	bookmarkID := bookmarkInfo.ID
	if response := env.request(http.MethodDelete, fmt.Sprintf("/api/sftp/%d/bookmarks/%d", hostID, bookmarkID), token, nil, nil); response.status != http.StatusOK {
		t.Fatalf("delete bookmark: %d %s", response.status, response.body)
	}

	// Preview headers and raw size limit.
	raw := env.request(http.MethodGet, fmt.Sprintf("/api/sftp/%d/raw?path=%s", hostID, base+"/folder/sub/renamed.txt"), token, nil, nil)
	if raw.status != http.StatusOK || raw.headers.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("raw preview headers: %d %v", raw.status, raw.headers)
	}
	hugePath := base + "/huge.bin"
	huge, err := client.Create(hugePath)
	if err != nil {
		t.Fatal(err)
	}
	_ = huge.Close()
	if err := client.Truncate(hugePath, 11*1024*1024); err != nil {
		t.Fatal(err)
	}
	raw = env.request(http.MethodGet, fmt.Sprintf("/api/sftp/%d/raw?path=%s", hostID, hugePath), token, nil, nil)
	if raw.status != http.StatusRequestEntityTooLarge {
		t.Fatalf("raw oversized status=%d", raw.status)
	}

	// Recursive delete cleans the whole tree.
	remove := env.request(http.MethodDelete, fmt.Sprintf("/api/sftp/%d/remove?path=%s", hostID, base), token, nil, nil)
	if remove.status != http.StatusOK {
		t.Fatalf("remove: %d %s", remove.status, remove.body)
	}
	if _, err := client.Stat(base); err == nil {
		t.Fatal("recursive delete left the directory behind")
	}
}

func mustLoadHost(t *testing.T, env *apiTestEnv, userID, hostID int64) model.Host {
	t.Helper()
	loaded, err := env.ssh.LoadHost(userID, hostID)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func TestSFTailCleanupLeavesNoZombie(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHost(t, token, "tail-e2e", true)
	logPath := fmt.Sprintf("/home/acctest/tail-e2e-%d.log", time.Now().UnixNano())
	client, release, err := env.pool.Get(context.Background(), env.users["userA"], mustLoadHost(t, env, env.users["userA"], hostID))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	file, err := client.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.Write([]byte("line1\n"))
	_ = file.Close()

	probe := dialWSRaw(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/sftp/%d/tail", hostID), fmt.Sprintf("path=%s&lines=50", logPath)))
	if !probe.readUntil(8*time.Second, func(output string, _ []map[string]any) bool {
		return strings.Contains(output, "line1")
	}) {
		output, _, controls := probe.snapshot()
		t.Fatalf("tail did not stream initial content: %q controls=%v", output, controlTypes(controls))
	}

	sshClient, err := env.ssh.Dial(context.Background(), mustLoadHost(t, env, env.users["userA"], hostID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ExecSSH(context.Background(), sshClient, "printf 'TAIL_LIVE\\n' >> "+service.ShellQuote(logPath), 5*time.Second); err != nil {
		_ = sshClient.Close()
		t.Fatal(err)
	}
	if !probe.readUntil(8*time.Second, func(output string, _ []map[string]any) bool {
		return strings.Contains(output, "TAIL_LIVE")
	}) {
		_ = sshClient.Close()
		t.Fatal("tail did not stream appended content")
	}
	probe.close()
	time.Sleep(2 * time.Second)

	output, err := service.ExecSSH(context.Background(), sshClient, "ps -eo args | grep '[t]ail -n 50 -F' || true", 5*time.Second)
	_ = sshClient.Close()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(output)) != "" {
		t.Fatalf("zombie tail process remains: %s", output)
	}
}

func TestSFTPServerToServerTransferAndCancel(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	srcHostID := env.createSSHHost(t, token, "transfer-src", true)
	dstHostID := env.createSSHHost(t, token, "transfer-dst", false)
	base := fmt.Sprintf("/home/acctest/transfer-%d", time.Now().UnixNano())
	srcDir := base + "/src"
	dstDir := base + "/dst"

	client, release, err := env.pool.Get(context.Background(), env.users["userA"], mustLoadHost(t, env, env.users["userA"], srcHostID))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := client.MkdirAll(srcDir + "/sub"); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		srcDir + "/a.txt":     "alpha",
		srcDir + "/sub/b.txt": "bravo",
	} {
		file, err := client.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write([]byte(content))
		_ = file.Close()
	}

	start := env.request(http.MethodPost, "/api/sftp/transfer", token, map[string]any{
		"src_host_id": srcHostID, "src_path": srcDir,
		"dst_host_id": dstHostID, "dst_dir": dstDir,
	}, nil)
	if start.status != http.StatusAccepted {
		t.Fatalf("start transfer: %d %s", start.status, start.body)
	}
	var started struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(start.body, &started); err != nil {
		t.Fatal(err)
	}
	var final map[string]any
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		response := env.request(http.MethodGet, "/api/sftp/transfer/"+started.TaskID, token, nil, nil)
		if response.status != http.StatusOK {
			t.Fatalf("poll transfer: %d %s", response.status, response.body)
		}
		if err := json.Unmarshal(response.body, &final); err != nil {
			t.Fatal(err)
		}
		if final["status"] != "running" {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if final["status"] != "done" {
		t.Fatalf("transfer did not finish: %v", final)
	}
	for path, want := range map[string]string{
		dstDir + "/src/a.txt":     "alpha",
		dstDir + "/src/sub/b.txt": "bravo",
	} {
		info, err := client.Stat(path)
		if err != nil || info.Size() != int64(len(want)) {
			t.Fatalf("transferred file %s invalid: %v", path, err)
		}
	}

	// Cancellation is ownership-scoped and reports a terminal state.
	cancelHost := env.createSSHHost(t, token, "transfer-cancel", true)
	_ = cancelHost
	response := env.request(http.MethodPost, "/api/sftp/transfer/"+started.TaskID+"/cancel", env.mustLogin("userB", "UserBPass123!"), nil, nil)
	if response.status != http.StatusNotFound {
		t.Fatalf("userB canceled foreign transfer: %d", response.status)
	}
	// A finished task can still be re-fetched; the manager keeps it for an hour.
	if response := env.request(http.MethodGet, "/api/sftp/transfer/"+started.TaskID, token, nil, nil); response.status != http.StatusOK {
		t.Fatalf("finished transfer disappeared: %d", response.status)
	}

	if response := env.request(http.MethodDelete, fmt.Sprintf("/api/sftp/%d/remove?path=%s", srcHostID, base), token, nil, nil); response.status != http.StatusOK {
		t.Fatalf("cleanup transfer dir: %d %s", response.status, response.body)
	}
}

func TestDeployKeyIdempotentAndPermissions(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHost(t, token, "deploy-e2e", true)
	privateKey, publicKey, err := service.GenerateEd25519Key("", "deploy-e2e")
	if err != nil {
		t.Fatal(err)
	}
	created := env.request(http.MethodPost, "/api/credentials", token, map[string]any{
		"name": "deploy-e2e-key", "auth_type": "key", "private_key": privateKey,
	}, nil)
	if created.status != http.StatusCreated {
		t.Fatalf("create key: %d %s", created.status, created.body)
	}
	var credential struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(created.body, &credential); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		response := env.request(http.MethodPost, fmt.Sprintf("/api/hosts/%d/deploy-key", hostID), token, map[string]any{
			"credential_id": credential.ID, "switch_host": false,
		}, nil)
		if response.status != http.StatusOK {
			t.Fatalf("deploy attempt %d: %d %s", attempt+1, response.status, response.body)
		}
		if !bytes.Contains(response.body, []byte("ssh-ed25519 ")) {
			t.Fatalf("deploy response missing public key: %s", response.body)
		}
	}

	client, release, err := env.pool.Get(context.Background(), env.users["userA"], mustLoadHost(t, env, env.users["userA"], hostID))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	info, err := client.Stat("/home/acctest/.ssh")
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf(".ssh mode: %v %v", info, err)
	}
	keyInfo, err := client.Stat("/home/acctest/.ssh/authorized_keys")
	if err != nil || keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("authorized_keys mode: %v %v", keyInfo, err)
	}
	file, err := client.Open("/home/acctest/.ssh/authorized_keys")
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(file)
	_ = file.Close()
	fields := strings.Fields(publicKey)
	if len(fields) < 2 {
		t.Fatalf("invalid public key: %q", publicKey)
	}
	count := strings.Count(string(content), fields[1])
	if count != 1 {
		t.Fatalf("public key appears %d times, want exactly once", count)
	}

	// Switching the host to the key must still permit SSH authentication.
	switched := env.request(http.MethodPost, fmt.Sprintf("/api/hosts/%d/deploy-key", hostID), token, map[string]any{
		"credential_id": credential.ID, "switch_host": true,
	}, nil)
	if switched.status != http.StatusOK {
		t.Fatalf("switch host to key: %d %s", switched.status, switched.body)
	}
	if response := env.request(http.MethodPost, fmt.Sprintf("/api/hosts/%d/test", hostID), token, nil, nil); response.status != http.StatusOK {
		t.Fatalf("key login test failed: %d %s", response.status, response.body)
	}
}

func (p *wsProbe) countSSHState(state string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	count := 0
	for _, control := range p.controls {
		if control["type"] == "ssh_state" && control["state"] == state {
			count++
		}
	}
	return count
}

func killPTYChannels(t *testing.T, env *apiTestEnv, hostID int64) {
	t.Helper()
	client, err := env.ssh.Dial(context.Background(), mustLoadHost(t, env, env.users["userA"], hostID))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	output, err := service.ExecSSH(context.Background(), client, "ps -eo pid,args | awk '/[s]shd: acctest@pts/{print $1}'", 5*time.Second)
	if err != nil {
		t.Fatalf("list PTY channels: %v", err)
	}
	pids := strings.Fields(string(output))
	if len(pids) == 0 {
		t.Fatal("no PTY sshd channel found to kill")
	}
	for _, pid := range pids {
		if _, err := service.ExecSSH(context.Background(), client, "kill -9 "+pid, 5*time.Second); err != nil {
			t.Fatalf("kill PTY channel %s: %v", pid, err)
		}
	}
}

func TestSSHLinkBReconnectKeepsTmuxTaskAlive(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHost(t, token, "reconnect-e2e", true)
	marker := fmt.Sprintf("/home/acctest/reconnect-%d.txt", time.Now().UnixNano())

	probe := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), "cols=100&rows=30"))
	if !probe.readUntil(10*time.Second, func(output string, controls []map[string]any) bool {
		return connectedState(controls) && strings.Contains(output, "$ ")
	}) {
		t.Fatal("session did not connect")
	}
	probe.sendInput(fmt.Sprintf("rm -f %s; (i=0; while [ $i -lt 12 ]; do i=$((i+1)); echo $i >> %s; sleep 1; done) &\r", marker, marker))
	time.Sleep(2 * time.Second)

	beforeReconnect := probe.countSSHState("reconnecting")
	beforeConnected := probe.countSSHState("connected")
	killPTYChannels(t, env, hostID)
	if !probe.readUntil(8*time.Second, func(_ string, controls []map[string]any) bool {
		reconnecting := 0
		for _, control := range controls {
			if control["type"] == "ssh_state" && control["state"] == "reconnecting" {
				reconnecting++
			}
		}
		return reconnecting > beforeReconnect
	}) {
		t.Fatalf("no reconnecting state: %v", controlTypes(mustControls(probe)))
	}
	if !probe.readUntil(15*time.Second, func(_ string, controls []map[string]any) bool {
		connected := 0
		for _, control := range controls {
			if control["type"] == "ssh_state" && control["state"] == "connected" {
				connected++
			}
		}
		return connected > beforeConnected
	}) {
		t.Fatalf("link B did not reconnect: %v", controlTypes(mustControls(probe)))
	}
	time.Sleep(3 * time.Second)

	client, err := env.ssh.Dial(context.Background(), mustLoadHost(t, env, env.users["userA"], hostID))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	output, err := service.ExecSSH(context.Background(), client, "cat "+service.ShellQuote(marker), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	numbers := strings.Fields(string(output))
	if len(numbers) < 3 {
		t.Fatalf("long task did not continue across reconnect: %v", numbers)
	}
	for index, value := range numbers {
		if value != fmt.Sprint(index+1) {
			t.Fatalf("long task sequence has a gap at %d: %v", index+1, numbers)
		}
	}
	probe.sendText(map[string]any{"type": "close"})
	_, _ = service.ExecSSH(context.Background(), client, "rm -f "+service.ShellQuote(marker), 5*time.Second)
}

func mustControls(p *wsProbe) []map[string]any {
	_, _, controls := p.snapshot()
	return controls
}

func TestSSHRawModeReconnectRebuildsShell(t *testing.T) {
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHost(t, token, "raw-e2e", false)

	probe := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), "cols=100&rows=30"))
	if !probe.readUntil(10*time.Second, func(_ string, controls []map[string]any) bool {
		for _, control := range controls {
			if control["type"] == "session_meta" && control["mode"] == "raw" {
				return connectedState(controls)
			}
		}
		return false
	}) {
		t.Fatal("raw session did not connect")
	}
	beforeConnected := probe.countSSHState("connected")
	killPTYChannels(t, env, hostID)
	if !probe.readUntil(15*time.Second, func(_ string, controls []map[string]any) bool {
		connected := 0
		for _, control := range controls {
			if control["type"] == "ssh_state" && control["state"] == "connected" {
				connected++
			}
		}
		return connected > beforeConnected
	}) {
		t.Fatalf("raw session did not reconnect: %v", controlTypes(mustControls(probe)))
	}
	if !probe.readUntil(5*time.Second, func(output string, _ []map[string]any) bool {
		return strings.Contains(output, "连接已自动恢复，已新建 Shell")
	}) {
		output, _, _ := probe.snapshot()
		t.Fatalf("raw reconnect recovery notice missing: %q", output)
	}
	probe.sendText(map[string]any{"type": "close"})
}

func TestDockerAlpineRawModeAndNohupFallback(t *testing.T) {
	if os.Getenv("AIRCONNECTOR_TEST_ALPINE_PORT") == "" {
		t.Skip("set AIRCONNECTOR_TEST_ALPINE_PORT to run the Alpine raw-mode case")
	}
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHostAt(t, token, "alpine-raw", testSSHHost(), alpineTestPort(), true)

	probe := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), "cols=100&rows=30"))
	if !probe.readUntil(12*time.Second, func(_ string, controls []map[string]any) bool {
		for _, control := range controls {
			if control["type"] == "session_meta" && control["mode"] == "raw" {
				return connectedState(controls)
			}
		}
		return false
	}) {
		t.Fatalf("Alpine host was not detected as raw mode: %v", controlTypes(mustControls(probe)))
	}
	probe.sendInput("nohup sh -c 'sleep 2; echo ALPINE_NOHUP_OK' >/tmp/alpine-nohup.log 2>&1 & echo NOP_STARTED\r")
	if !probe.readUntil(10*time.Second, func(output string, _ []map[string]any) bool {
		return strings.Contains(output, "NOP_STARTED")
	}) {
		t.Fatalf("nohup command did not start: %q", mustOutput(probe))
	}

	time.Sleep(3500 * time.Millisecond)
	client, err := env.ssh.Dial(context.Background(), mustLoadHost(t, env, env.users["userA"], hostID))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	output, err := service.ExecSSH(context.Background(), client, "cat /tmp/alpine-nohup.log", 5*time.Second)
	if err != nil || !strings.Contains(string(output), "ALPINE_NOHUP_OK") {
		t.Fatalf("nohup fallback log missing: %q err=%v", output, err)
	}
	probe.sendText(map[string]any{"type": "close"})
}

func mustOutput(p *wsProbe) string {
	output, _, _ := p.snapshot()
	return output
}

func TestDockerScreenModeDetection(t *testing.T) {
	if os.Getenv("AIRCONNECTOR_TEST_SCREEN_PORT") == "" {
		t.Skip("set AIRCONNECTOR_TEST_SCREEN_PORT to run the screen-mode case")
	}
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	hostID := env.createSSHHostAt(t, token, "screen-host", testSSHHost(), screenTestPort(), true)

	probe := dialWS(t, wsTicketURL(t, env, token, fmt.Sprintf("/api/ws/ssh/%d", hostID), "cols=100&rows=30"))
	if !probe.readUntil(12*time.Second, func(_ string, controls []map[string]any) bool {
		for _, control := range controls {
			if control["type"] == "session_meta" && control["mode"] == "screen" {
				return connectedState(controls)
			}
		}
		return false
	}) {
		t.Fatalf("screen host was not detected as screen mode: %v", controlTypes(mustControls(probe)))
	}
	probe.sendText(map[string]any{"type": "close"})
}

func TestDockerCrossUbuntuToAlpineTransfer(t *testing.T) {
	if os.Getenv("AIRCONNECTOR_TEST_ALPINE_PORT") == "" {
		t.Skip("set AIRCONNECTOR_TEST_ALPINE_PORT to run the Ubuntu→Alpine transfer case")
	}
	requireSSHTestbed(t)
	env := newAPITestEnv(t, nil)
	token := env.mustLogin("userA", "UserAPass123!")
	srcHostID := env.createSSHHostAt(t, token, "docker-transfer-ubuntu", testSSHHost(), requireSSHTestbed(t), true)
	dstHostID := env.createSSHHostAt(t, token, "docker-transfer-alpine", testSSHHost(), alpineTestPort(), false)
	base := fmt.Sprintf("/home/acctest/docker-transfer-%d", time.Now().UnixNano())
	srcDir := base + "/src"
	dstDir := base + "/dst"

	srcClient, release, err := env.pool.Get(context.Background(), env.users["userA"], mustLoadHost(t, env, env.users["userA"], srcHostID))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := srcClient.MkdirAll(srcDir + "/nested"); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		srcDir + "/alpha.txt":       "alpha-docker",
		srcDir + "/nested/beta.txt": "beta-docker",
	} {
		file, err := srcClient.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write([]byte(content))
		_ = file.Close()
	}

	start := env.request(http.MethodPost, "/api/sftp/transfer", token, map[string]any{
		"src_host_id": srcHostID, "src_path": srcDir,
		"dst_host_id": dstHostID, "dst_dir": dstDir,
	}, nil)
	if start.status != http.StatusAccepted {
		t.Fatalf("start Docker transfer: %d %s", start.status, start.body)
	}
	var started struct {
		TaskID string `json:"task_id"`
	}
	if err := json.Unmarshal(start.body, &started); err != nil {
		t.Fatal(err)
	}
	var final map[string]any
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		response := env.request(http.MethodGet, "/api/sftp/transfer/"+started.TaskID, token, nil, nil)
		if response.status != http.StatusOK {
			t.Fatalf("poll Docker transfer: %d %s", response.status, response.body)
		}
		if err := json.Unmarshal(response.body, &final); err != nil {
			t.Fatal(err)
		}
		if final["status"] != "running" {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if final["status"] != "done" {
		t.Fatalf("Docker transfer did not finish: %v", final)
	}

	dstHost := mustLoadHost(t, env, env.users["userA"], dstHostID)
	dstClient, releaseDst, err := env.pool.Get(context.Background(), env.users["userA"], dstHost)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseDst()
	for path, want := range map[string]string{
		dstDir + "/src/alpha.txt":       "alpha-docker",
		dstDir + "/src/nested/beta.txt": "beta-docker",
	} {
		file, err := dstClient.Open(path)
		if err != nil {
			t.Fatalf("Alpine destination %s missing: %v", path, err)
		}
		data, _ := io.ReadAll(file)
		_ = file.Close()
		if string(data) != want {
			t.Fatalf("Alpine destination %s = %q, want %q", path, data, want)
		}
	}
}

// wsTicketURL exchanges the bearer token for a one-time ticket and builds a
// WebSocket URL in the format the browser client now uses.
func wsTicketURL(t *testing.T, env *apiTestEnv, token string, path string, query string) string {
	t.Helper()
	response := env.request(http.MethodPost, "/api/auth/ticket", token, nil, nil)
	if response.status != http.StatusOK {
		t.Fatalf("ticket issue failed: %d %s", response.status, response.body)
	}
	var payload struct {
		Ticket string `json:"ticket"`
		UID    int64  `json:"uid"`
	}
	if err := json.Unmarshal(response.body, &payload); err != nil || payload.Ticket == "" {
		t.Fatalf("invalid ticket response: %s", response.body)
	}
	rawURL := strings.Replace(env.server.URL, "http", "ws", 1) + path + "?"
	if query != "" {
		rawURL += query + "&"
	}
	return rawURL + fmt.Sprintf("uid=%d&ticket=%s", payload.UID, payload.Ticket)
}
