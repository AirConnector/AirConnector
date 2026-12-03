package main

// Performance and soak checks for the Docker testbed. These are not strict
// benchmarks: they assert service-level floors so a regression that makes the
// product unusably slow fails CI instead of a user's patience.
//
//	AIRCONNECTOR_MULTI_TEST=1 go test -count=1 -run TestPerf ./...
import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestPerfSessionSetupFloor: establishing a PTY session (login, ticket, WS
// handshake, ssh_state=connected) must stay under a few seconds against a
// local Docker target.
func TestPerfSessionSetupFloor(t *testing.T) {
	a, _ := multiInstances(t)
	client := newAPI(t, a, "admin", "AdminPass123!")
	host := client.ensureHost("perf-setup", a.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22))

	const runs = 5
	var worst time.Duration
	for i := 0; i < runs; i++ {
		start := time.Now()
		_, session := client.openTerminal(host)
		elapsed := time.Since(start)
		session.conn.Close(websocket.StatusNormalClosure, "done")
		if elapsed > worst {
			worst = elapsed
		}
	}
	if worst > 8*time.Second {
		t.Fatalf("worst session setup %v exceeds 8s floor", worst)
	}
	t.Logf("session setup worst=%v over %d runs", worst, runs)
}

// TestPerfConcurrentSessions: 10 simultaneous PTY sessions on one instance
// must all connect and echo without interference.
func TestPerfConcurrentSessions(t *testing.T) {
	a, _ := multiInstances(t)
	client := newAPI(t, a, "admin", "AdminPass123!")
	host := client.ensureHost("perf-concurrent", a.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22))

	const sessions = 10
	var wg sync.WaitGroup
	errs := make([]error, sessions)
	start := time.Now()
	for i := 0; i < sessions; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			marker := fmt.Sprintf("PERF_MARKER_%02d", idx)
			_, session := client.openTerminal(host)
			defer session.conn.Close(websocket.StatusNormalClosure, "done")
			session.send("echo " + marker + "\r")
			if !strings.Contains(readUntilMarker(session, marker, 20*time.Second), marker) {
				errs[idx] = fmt.Errorf("marker %s not observed", marker)
			}
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)
	for i, err := range errs {
		if err != nil {
			t.Fatalf("session %d: %v", i, err)
		}
	}
	if elapsed > 60*time.Second {
		t.Fatalf("10 concurrent sessions took %v", elapsed)
	}
	t.Logf("10 concurrent echo sessions in %v", elapsed)
}

// TestPerfSFTPThroughput: upload a 16 MiB file through the HTTP API and
// download it back; both must sustain at least 2 MiB/s through the full
// browser→app→SFTP→target path.
func TestPerfSFTPThroughput(t *testing.T) {
	a, _ := multiInstances(t)
	client := newAPI(t, a, "admin", "AdminPass123!")
	hostID := client.ensureHost("perf-throughput", a.ssh, envInt("AIRCONNECTOR_TEST_SSH_PORT", 22))

	const size = 16 << 20
	payload := bytes.Repeat([]byte("AirConnector-perf-\n"), size/19+1)[:size]

	// Upload.
	bodyBuffer := new(bytes.Buffer)
	form := multipart.NewWriter(bodyBuffer)
	_ = form.WriteField("target_dir", "/home/acctest")
	part, _ := form.CreateFormFile("file", "perf-upload.bin")
	_, _ = part.Write(payload)
	_ = form.Close()

	uploadStart := time.Now()
	request, _ := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/api/sftp/%d/upload?target_dir=/home/acctest", client.base, hostID),
		bodyBuffer)
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("Authorization", "Bearer "+client.token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %d %s", response.StatusCode, body)
	}
	uploadElapsed := time.Since(uploadStart)

	// Download.
	downloadStart := time.Now()
	downloadRequest, _ := http.NewRequest(http.MethodGet,
		fmt.Sprintf("%s/api/sftp/%d/download?path=/home/acctest/perf-upload.bin", client.base, hostID), nil)
	downloadRequest.Header.Set("Authorization", "Bearer "+client.token)
	downloadResponse, err := http.DefaultClient.Do(downloadRequest)
	if err != nil {
		t.Fatal(err)
	}
	downloaded, _ := io.ReadAll(downloadResponse.Body)
	downloadResponse.Body.Close()
	downloadElapsed := time.Since(downloadStart)

	if len(downloaded) != size {
		t.Fatalf("downloaded %d bytes, want %d", len(downloaded), size)
	}
	uploadSpeed := float64(size) / (1024 * 1024) / uploadElapsed.Seconds()
	downloadSpeed := float64(size) / (1024 * 1024) / downloadElapsed.Seconds()
	if uploadSpeed < 2 {
		t.Fatalf("upload throughput %.1f MiB/s below 2 MiB/s floor", uploadSpeed)
	}
	if downloadSpeed < 2 {
		t.Fatalf("download throughput %.1f MiB/s below 2 MiB/s floor", downloadSpeed)
	}
	t.Logf("16 MiB upload %.1f MiB/s, download %.1f MiB/s", uploadSpeed, downloadSpeed)

	// Cleanup.
	client.do(http.MethodDelete,
		fmt.Sprintf("/api/sftp/%d/remove?path=/home/acctest/perf-upload.bin", hostID), nil)
}
