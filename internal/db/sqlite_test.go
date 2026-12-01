package db

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestOpenMigratesLegacyHostsSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")

	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`
CREATE TABLE users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'user',
    disabled INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE hosts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    group_name TEXT NOT NULL DEFAULT '默认分组',
    host TEXT NOT NULL,
    port INTEGER NOT NULL DEFAULT 22,
    username TEXT NOT NULL,
    auth_type TEXT NOT NULL,
    encrypted_password TEXT DEFAULT '',
    encrypted_private_key TEXT DEFAULT '',
    encrypted_passphrase TEXT DEFAULT '',
    os_name TEXT DEFAULT '',
    os_version TEXT DEFAULT '',
    remark TEXT DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO users (username, password_hash, role) VALUES ('legacy', 'hash', 'admin');
INSERT INTO hosts (user_id, name, host, username, auth_type, encrypted_password)
VALUES (1, 'old-host', '127.0.0.1', 'root', 'password', 'ciphertext');
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	foundCredentialColumn := false
	foundFingerprintColumn := false
	foundPersistColumn := false
	rows, err := database.Query("PRAGMA table_info(hosts)")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatal(err)
		}
		if name == "credential_id" {
			foundCredentialColumn = true
		}
		if name == "host_key_fingerprint" {
			foundFingerprintColumn = true
		}
		if name == "persist_session" {
			foundPersistColumn = true
		}
	}
	_ = rows.Close()
	if !foundCredentialColumn {
		t.Fatal("credential_id column was not added to the legacy hosts table")
	}
	if !foundFingerprintColumn {
		t.Fatal("host_key_fingerprint column was not added to the legacy hosts table")
	}
	if !foundPersistColumn {
		t.Fatal("persist_session column was not added to the legacy hosts table")
	}
	var persistDefault int
	if err := database.QueryRow("SELECT persist_session FROM hosts WHERE name = 'old-host'").Scan(&persistDefault); err != nil {
		t.Fatal(err)
	}
	if persistDefault != 1 {
		t.Fatalf("legacy host should default persist_session=1, got %d", persistDefault)
	}

	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM hosts WHERE name = 'old-host' AND credential_id IS NULL").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("legacy host row was not preserved, count=%d", count)
	}

	var credentialTable int
	if err := database.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='credentials'").Scan(&credentialTable); err != nil {
		t.Fatal(err)
	}
	if credentialTable != 1 {
		t.Fatal("credentials table was not created")
	}
	var bookmarkTable int
	if err := database.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='sftp_bookmarks'").Scan(&bookmarkTable); err != nil {
		t.Fatal(err)
	}
	if bookmarkTable != 1 {
		t.Fatal("sftp_bookmarks table was not created")
	}

	fkRows, err := database.Query("PRAGMA foreign_key_list(hosts)")
	if err != nil {
		t.Fatal(err)
	}
	foundCredentialFK := false
	for fkRows.Next() {
		var id, seq int
		var table, from, to, onUpdate, onDelete, match string
		if err := fkRows.Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			fkRows.Close()
			t.Fatal(err)
		}
		if table == "credentials" && from == "credential_id" && onDelete == "SET NULL" {
			foundCredentialFK = true
		}
	}
	_ = fkRows.Close()
	if !foundCredentialFK {
		t.Fatal("hosts.credential_id foreign key was not created")
	}

	// Running Open again must be idempotent.
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	database2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = database2.Close()
}

func TestOpenMigratesTokenVersion(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "tokenver.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	rows, err := database.Query("PRAGMA table_info(users)")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatal(err)
		}
		if name == "token_version" {
			found = true
		}
	}
	if !found {
		t.Fatal("users table missing token_version column after migration")
	}
}
