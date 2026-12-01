package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Open creates the parent directory, opens the SQLite database and applies the
// connection settings and schema needed by the application.
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// A single connection makes the per-connection PRAGMAs deterministic for
	// this small deployment while WAL still keeps reads cheap.
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	database.SetConnMaxLifetime(0)

	if err := database.Ping(); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA foreign_keys = ON",
		"PRAGMA busy_timeout = 5000",
	}
	for _, stmt := range pragmas {
		if _, err := database.Exec(stmt); err != nil {
			_ = database.Close()
			return nil, fmt.Errorf("apply %q: %w", stmt, err)
		}
	}

	var journalMode string
	if err := database.QueryRow("PRAGMA journal_mode").Scan(&journalMode); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("verify WAL mode: %w", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		_ = database.Close()
		return nil, fmt.Errorf("sqlite did not enable WAL mode (got %q)", journalMode)
	}

	if err := migrate(database); err != nil {
		_ = database.Close()
		return nil, err
	}

	// Credentials live in this file; keep it private when the filesystem allows.
	_ = os.Chmod(path, 0o600)

	return database, nil
}

func migrate(database *sql.DB) error {
	ddl := `
CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'user')),
    disabled INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS credentials (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    auth_type TEXT NOT NULL CHECK (auth_type IN ('password', 'key')),
    encrypted_password TEXT DEFAULT '',
    encrypted_private_key TEXT DEFAULT '',
    encrypted_passphrase TEXT DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_credentials_user_id ON credentials(user_id);

CREATE TABLE IF NOT EXISTS hosts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    group_name TEXT NOT NULL DEFAULT '默认分组',
    host TEXT NOT NULL,
    port INTEGER NOT NULL DEFAULT 22,
    username TEXT NOT NULL,
    auth_type TEXT NOT NULL CHECK (auth_type IN ('password', 'key')),
    encrypted_password TEXT DEFAULT '',
    encrypted_private_key TEXT DEFAULT '',
    encrypted_passphrase TEXT DEFAULT '',
    credential_id INTEGER DEFAULT NULL REFERENCES credentials(id) ON DELETE SET NULL,
    os_name TEXT DEFAULT '',
    os_version TEXT DEFAULT '',
    remark TEXT DEFAULT '',
    host_key_fingerprint TEXT DEFAULT '',
    persist_session INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_hosts_user_id ON hosts(user_id);

CREATE TABLE IF NOT EXISTS sftp_bookmarks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL,
    host_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    path TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
    FOREIGN KEY (host_id) REFERENCES hosts(id) ON DELETE CASCADE,
    UNIQUE(user_id, host_id, path)
);
CREATE INDEX IF NOT EXISTS idx_sftp_bookmarks_host ON sftp_bookmarks(user_id, host_id);

CREATE TABLE IF NOT EXISTS commands (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL,
    is_shared INTEGER NOT NULL DEFAULT 0,
    title TEXT NOT NULL,
    content TEXT NOT NULL,
    description TEXT DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_commands_scope ON commands(is_shared, user_id);

CREATE TABLE IF NOT EXISTS command_os_targets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    command_id INTEGER NOT NULL,
    os_name TEXT NOT NULL,
    os_version TEXT NOT NULL,
    FOREIGN KEY (command_id) REFERENCES commands(id) ON DELETE CASCADE,
    UNIQUE(command_id, os_name, os_version)
);
CREATE INDEX IF NOT EXISTS idx_cmd_targets_match ON command_os_targets(os_name, os_version);
`
	if _, err := database.Exec(ddl); err != nil {
		return fmt.Errorf("apply schema: %w", err)
	}

	// Existing databases predate the credential vault. ALTER TABLE is not
	// idempotent, so inspect table_info before adding the column.
	if err := ensureColumn(
		database,
		"hosts",
		"credential_id",
		"INTEGER DEFAULT NULL REFERENCES credentials(id) ON DELETE SET NULL",
	); err != nil {
		return err
	}
	if _, err := database.Exec("CREATE INDEX IF NOT EXISTS idx_hosts_credential_id ON hosts(credential_id)"); err != nil {
		return fmt.Errorf("create credential index: %w", err)
	}
	if err := ensureColumn(
		database,
		"hosts",
		"host_key_fingerprint",
		"TEXT DEFAULT ''",
	); err != nil {
		return err
	}
	if err := ensureColumn(
		database,
		"hosts",
		"persist_session",
		"INTEGER NOT NULL DEFAULT 1",
	); err != nil {
		return err
	}
	// token_version lets password changes revoke previously issued JWTs.
	if err := ensureColumn(
		database,
		"users",
		"token_version",
		"INTEGER NOT NULL DEFAULT 0",
	); err != nil {
		return err
	}
	return nil
}

func ensureColumn(database *sql.DB, table, column, definition string) error {
	rows, err := database.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return fmt.Errorf("inspect %s columns: %w", table, err)
	}
	found := false
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return fmt.Errorf("read %s columns: %w", table, err)
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if found {
		return nil
	}
	if _, err := database.Exec(
		"ALTER TABLE " + table + " ADD COLUMN " + column + " " + definition,
	); err != nil {
		return fmt.Errorf("add %s.%s: %w", table, column, err)
	}
	return nil
}
