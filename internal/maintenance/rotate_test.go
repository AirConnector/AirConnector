package maintenance

import (
	"context"
	"path/filepath"
	"testing"

	appcrypto "airconnector/internal/crypto"
	"airconnector/internal/db"
)

func TestRotateMasterKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rotate.db")
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := []byte("0123456789abcdef0123456789abcdef")
	newKey := []byte("fedcba9876543210fedcba9876543210")
	oldCipher, _ := appcrypto.NewAESGCM(oldKey)

	if _, err := database.Exec("INSERT INTO users (username, password_hash, role) VALUES ('admin', 'hash', 'admin')"); err != nil {
		t.Fatal(err)
	}
	password, _ := oldCipher.Encrypt("host-password")
	credentialKey, _ := oldCipher.Encrypt("credential-private-key")
	passphrase, _ := oldCipher.Encrypt("credential-passphrase")
	if _, err := database.Exec(`
		INSERT INTO credentials (user_id, name, auth_type, encrypted_private_key, encrypted_passphrase)
		VALUES (1, 'vault-key', 'key', ?, ?)`, credentialKey, passphrase); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`
		INSERT INTO hosts (user_id, name, host, username, auth_type, encrypted_password)
		VALUES (1, 'host', '127.0.0.1', 'root', 'password', ?)`, password); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}

	result, err := RotateMasterKey(context.Background(), path, oldKey, newKey)
	if err != nil {
		t.Fatal(err)
	}
	if result.Hosts != 1 || result.Credentials != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}

	database, err = db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	newCipher, _ := appcrypto.NewAESGCM(newKey)
	var rotatedHostPassword, rotatedCredentialKey, rotatedPassphrase string
	if err := database.QueryRow("SELECT encrypted_password FROM hosts WHERE id=1").Scan(&rotatedHostPassword); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRow("SELECT encrypted_private_key, encrypted_passphrase FROM credentials WHERE id=1").Scan(&rotatedCredentialKey, &rotatedPassphrase); err != nil {
		t.Fatal(err)
	}
	if value, err := newCipher.Decrypt(rotatedHostPassword); err != nil || value != "host-password" {
		t.Fatalf("host password rotation failed: %q %v", value, err)
	}
	if value, err := newCipher.Decrypt(rotatedCredentialKey); err != nil || value != "credential-private-key" {
		t.Fatalf("credential key rotation failed: %q %v", value, err)
	}
	if value, err := newCipher.Decrypt(rotatedPassphrase); err != nil || value != "credential-passphrase" {
		t.Fatalf("passphrase rotation failed: %q %v", value, err)
	}
	if _, err := oldCipher.Decrypt(rotatedHostPassword); err == nil {
		t.Fatal("old key should no longer decrypt rotated data")
	}
}

func TestRotateMasterKeyRollsBackOnBadCiphertext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.db")
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	oldKey := []byte("0123456789abcdef0123456789abcdef")
	newKey := []byte("fedcba9876543210fedcba9876543210")
	oldCipher, _ := appcrypto.NewAESGCM(oldKey)
	if _, err := database.Exec("INSERT INTO users (username, password_hash, role) VALUES ('admin', 'hash', 'admin')"); err != nil {
		t.Fatal(err)
	}
	password, _ := oldCipher.Encrypt("host-password")
	if _, err := database.Exec(`INSERT INTO hosts (user_id, name, host, username, auth_type, encrypted_password) VALUES (1, 'good', '127.0.0.1', 'root', 'password', ?)`, password); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO hosts (user_id, name, host, username, auth_type, encrypted_password) VALUES (1, 'bad', '127.0.0.1', 'root', 'password', 'not-valid-ciphertext')`); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := RotateMasterKey(context.Background(), path, oldKey, newKey); err == nil {
		t.Fatal("expected rotation to fail on invalid ciphertext")
	}

	database, err = db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var unchanged string
	if err := database.QueryRow("SELECT encrypted_password FROM hosts WHERE name='good'").Scan(&unchanged); err != nil {
		t.Fatal(err)
	}
	if value, err := oldCipher.Decrypt(unchanged); err != nil || value != "host-password" {
		t.Fatalf("rollback did not preserve old ciphertext: %v", err)
	}
}
