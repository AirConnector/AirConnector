package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// SeedAdmin creates the first administrator when the users table is empty. If
// no password was supplied, a random one is generated and returned so main can
// print it exactly once.
func SeedAdmin(database *sql.DB, username, password string) (generatedPassword string, created bool, err error) {
	if username == "" {
		username = "admin"
	}

	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return "", false, fmt.Errorf("count users: %w", err)
	}
	if count > 0 {
		return "", false, nil
	}

	if password == "" {
		buf := make([]byte, 15)
		if _, err := rand.Read(buf); err != nil {
			return "", false, fmt.Errorf("generate admin password: %w", err)
		}
		password = base64.RawURLEncoding.EncodeToString(buf)
		generatedPassword = password
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", false, fmt.Errorf("hash admin password: %w", err)
	}

	_, err = database.Exec(
		`INSERT INTO users (username, password_hash, role, disabled) VALUES (?, ?, 'admin', 0)`,
		username, string(hash),
	)
	if err != nil {
		return "", false, fmt.Errorf("insert initial admin: %w", err)
	}

	return generatedPassword, true, nil
}
