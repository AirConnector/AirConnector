package handler

import (
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"airconnector/internal/model"
)

func TestSanitizeRelativePath(t *testing.T) {
	valid := map[string]string{
		"my-app/conf/app.yaml": "my-app/conf/app.yaml",
		"./a/./b":              "a/b",
		`folder\sub\file.txt`:  "folder/sub/file.txt",
		"file.txt":             "file.txt",
		"":                     "",
	}
	for input, want := range valid {
		got, err := sanitizeRelativePath(input)
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		if got != want {
			t.Fatalf("%q: got %q, want %q", input, got, want)
		}
	}

	for _, input := range []string{"../evil", "a/../../b", "a/..", `a\..\b`, "bad\x00name"} {
		if _, err := sanitizeRelativePath(input); err == nil {
			t.Fatalf("expected %q to be rejected", input)
		}
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"file.txt":            "file.txt",
		"../../etc/passwd":    "passwd",
		`..\..\windows\hosts`: "hosts",
		"..":                  "",
		".":                   "",
		"":                    "",
	}
	for input, want := range cases {
		if got := sanitizeFilename(input); got != want {
			t.Fatalf("sanitizeFilename(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestBinaryDetection(t *testing.T) {
	if isBinaryContent([]byte("plain text")) {
		t.Fatal("text should not be binary")
	}
	if !isBinaryContent(append([]byte("header"), 0, 'x')) {
		t.Fatal("NUL byte should be detected")
	}
	// NUL after the first 512 bytes is intentionally outside the sampling window.
	content := make([]byte, 600)
	for i := range content {
		content[i] = 'a'
	}
	content[550] = 0
	if isBinaryContent(content) {
		t.Fatal("only the first 512 bytes are inspected")
	}
}

func TestSortEntriesGroupsDirectories(t *testing.T) {
	now := time.Now()
	entries := []fileEntry{
		{Name: "b.txt", Size: 20, ModTime: now.Add(2 * time.Hour)},
		{Name: "a-dir", IsDir: true},
		{Name: "a.txt", Size: 10, ModTime: now},
		{Name: "z-dir", IsDir: true},
	}
	sortEntries(entries, "size", "asc")
	if !entries[0].IsDir || !entries[1].IsDir {
		t.Fatal("directories should remain grouped first")
	}
	if entries[2].Name != "a.txt" || entries[3].Name != "b.txt" {
		t.Fatalf("unexpected size order: %+v", entries)
	}

	sort.Slice(entries, func(i, j int) bool { return false })
	sortEntries(entries, "size", "desc")
	if entries[2].Name != "b.txt" || entries[3].Name != "a.txt" {
		t.Fatalf("unexpected descending order: %+v", entries)
	}
}

func TestNormalizeCommandRequest(t *testing.T) {
	request := commandRequest{
		Title:   "  Disk usage  ",
		Content: "df -h\r\n",
		Targets: []model.OSTarget{
			{OSName: "Ubuntu", OSVersion: "22.04"},
			{OSName: "ubuntu", OSVersion: "22.04"},
			{OSName: "*", OSVersion: "*"},
		},
	}
	if err := normalizeCommandRequest(&request); err != nil {
		t.Fatal(err)
	}
	if request.Title != "Disk usage" || request.Content != "df -h" {
		t.Fatalf("normalization failed: %+v", request)
	}
	if len(request.Targets) != 2 || request.Targets[0].OSName != "ubuntu" {
		t.Fatalf("targets were not normalized/deduplicated: %+v", request.Targets)
	}

	empty := commandRequest{Title: "x", Content: "y"}
	if err := normalizeCommandRequest(&empty); err == nil {
		t.Fatal("expected missing targets to fail")
	}

	invalid := commandRequest{Title: "x", Content: "y", Targets: []model.OSTarget{{OSName: "../evil", OSVersion: "1"}}}
	if err := normalizeCommandRequest(&invalid); err == nil {
		t.Fatal("expected invalid OS name to fail")
	}
}

func TestArchivePathValidation(t *testing.T) {
	for _, item := range []string{"file.txt", "my app", "目录", "a.tar.gz"} {
		if err := validateArchiveItem(item); err != nil {
			t.Fatalf("%q should be valid: %v", item, err)
		}
	}
	for _, item := range []string{"", ".", "..", "../etc/passwd", "a/b", `a\b`, "-rf", "bad\x00name", "line\nbreak"} {
		if err := validateArchiveItem(item); err == nil {
			t.Fatalf("%q should be rejected", item)
		}
	}
}

func TestCleanRemoteAbsolute(t *testing.T) {
	cases := map[string]string{
		"/home/user":        "/home/user",
		"/home/user/../app": "/home/app",
		"/":                 "/",
	}
	for input, want := range cases {
		got, err := cleanRemoteAbsolute(input, "path")
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		if got != want {
			t.Fatalf("%q -> %q, want %q", input, got, want)
		}
	}
	for _, input := range []string{"", "relative/path", "/tmp/a\nb", "/tmp/a\x00b"} {
		if _, err := cleanRemoteAbsolute(input, "path"); err == nil {
			t.Fatalf("%q should be rejected", input)
		}
	}
}

func TestChmodModePattern(t *testing.T) {
	for _, mode := range []string{"755", "0755", "000", "0777"} {
		if !chmodModePattern.MatchString(mode) {
			t.Fatalf("%q should be valid", mode)
		}
	}
	for _, mode := range []string{"", "75", "999", "0o755", "7777", "07555"} {
		if chmodModePattern.MatchString(mode) {
			t.Fatalf("%q should be invalid", mode)
		}
	}
}

func TestEscapeFindPattern(t *testing.T) {
	cases := map[string]string{
		"nginx":  "nginx",
		"a*b?c[": `a\*b\?c\[`,
		`a\b`:    `a\\b`,
		"目录":     "目录",
	}
	for input, want := range cases {
		if got := escapeFindPattern(input); got != want {
			t.Fatalf("escapeFindPattern(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestPreviewContentType(t *testing.T) {
	cases := map[string]string{
		"a.png": "image/png",
		"a.jpg": "image/jpeg",
		"a.md":  "text/markdown; charset=utf-8",
		"a.bin": "application/octet-stream",
	}
	for name, want := range cases {
		if got := previewContentType(name); got != want {
			t.Fatalf("previewContentType(%q) = %q, want %q", name, got, want)
		}
	}
	// Active content must never be served inline on this origin.
	for _, name := range []string{"a.svg", "a.html", "a.htm", "a.xhtml", "a.js"} {
		if got := previewContentType(name); got != "application/octet-stream" {
			t.Fatalf("previewContentType(%q) = %q, must be application/octet-stream", name, got)
		}
	}
}

func TestRequireSameOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		origin string
		host   string
		want   bool
	}{
		{"", "app.example:8080", true}, // non-browser client
		{"https://app.example:8080", "app.example:8080", true},
		{"https://APP.example:8080", "app.example:8080", true},
		{"https://evil.example", "app.example:8080", false},
		{"https://app.example:8080", "evil.example:8080", false},
		{"::not a url::", "app.example:8080", false},
		{"https://", "app.example:8080", false},
	}
	for _, item := range cases {
		request := httptest.NewRequest(http.MethodGet, "/ws", nil)
		request.Host = item.host
		if item.origin != "" {
			request.Header.Set("Origin", item.origin)
		}
		recorder := httptest.NewRecorder()
		context, _ := gin.CreateTestContext(recorder)
		context.Request = request
		if got := requireSameOrigin(context); got != item.want {
			t.Fatalf("origin=%q host=%q: got %v want %v", item.origin, item.host, got, item.want)
		}
	}
}
