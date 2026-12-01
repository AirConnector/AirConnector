package service

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"

	"airconnector/internal/db"
)

func TestHostKeyTOFUAndMismatch(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "hostkey.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	if _, err := database.Exec(
		"INSERT INTO users (username, password_hash, role) VALUES ('alice', 'hash', 'user')",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`
		INSERT INTO hosts (user_id, name, host, username, auth_type, encrypted_password)
		VALUES (1, 'host', '127.0.0.1', 'alice', 'password', 'ciphertext')`,
	); err != nil {
		t.Fatal(err)
	}
	client := &SSHClient{DB: database}
	host, err := client.LoadHost(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if host.HostKeyFingerprint != "" {
		t.Fatalf("new host should start without a fingerprint: %q", host.HostKeyFingerprint)
	}

	pub1, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key1, err := ssh.NewPublicKey(pub1)
	if err != nil {
		t.Fatal(err)
	}
	callback := client.hostKeyCallback(host)
	if err := callback("127.0.0.1:22", nil, key1); err != nil {
		t.Fatalf("TOFU first connection failed: %v", err)
	}
	expected := ssh.FingerprintSHA256(key1)
	host, err = client.LoadHost(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if host.HostKeyFingerprint != expected {
		t.Fatalf("stored fingerprint %q, want %q", host.HostKeyFingerprint, expected)
	}

	// The same key is accepted after TOFU.
	if err := callback("127.0.0.1:22", nil, key1); err != nil {
		t.Fatalf("matching host key rejected: %v", err)
	}

	pub2, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key2, err := ssh.NewPublicKey(pub2)
	if err != nil {
		t.Fatal(err)
	}
	err = callback("127.0.0.1:22", nil, key2)
	var mismatch *HostKeyMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("expected mismatch error, got %v", err)
	}
	if mismatch.Expected != expected || mismatch.Actual != ssh.FingerprintSHA256(key2) {
		t.Fatalf("unexpected mismatch details: %+v", mismatch)
	}
}
