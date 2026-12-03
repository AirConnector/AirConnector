package config

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config contains the process-level settings required by the application.
type Config struct {
	MasterKey                  []byte
	JWTSecret                  []byte
	ListenAddr                 string
	DBPath                     string
	InitAdminUser              string
	InitAdminPass              string
	TrustedProxies             []string
	PTYGraceSeconds            int
	PTYBufferKB                int
	SSHReconnectTimeoutSeconds int
	// AuthMode is "single" (default) or "multi". Single-user mode exposes
	// only the administrator: user management routes are disabled and
	// multi-user features are hidden from the API surface.
	AuthMode string
}

const (
	AuthModeSingle = "single"
	AuthModeMulti  = "multi"
)

// Load reads and validates all environment configuration. It intentionally
// fails fast when APP_MASTER_KEY is missing or malformed.
func Load() (*Config, error) {
	rawMaster := strings.TrimSpace(os.Getenv("APP_MASTER_KEY"))
	if rawMaster == "" {
		return nil, errors.New("APP_MASTER_KEY is required (use 64 hex characters or base64 of 32 bytes)")
	}

	masterKey, err := decodeMasterKey(rawMaster)
	if err != nil {
		return nil, fmt.Errorf("invalid APP_MASTER_KEY: %w", err)
	}

	ptyGrace, err := envInt("APP_PTY_GRACE_SECONDS", 120)
	if err != nil {
		return nil, fmt.Errorf("invalid APP_PTY_GRACE_SECONDS: %w", err)
	}
	if ptyGrace < 0 || ptyGrace > 86400 {
		return nil, errors.New("APP_PTY_GRACE_SECONDS must be between 0 and 86400")
	}
	ptyBufferKB, err := envInt("APP_PTY_BUFFER_KB", 512)
	if err != nil {
		return nil, fmt.Errorf("invalid APP_PTY_BUFFER_KB: %w", err)
	}
	if ptyBufferKB < 16 || ptyBufferKB > 16384 {
		return nil, errors.New("APP_PTY_BUFFER_KB must be between 16 and 16384")
	}
	sshReconnectTimeout, err := envInt("APP_SSH_RECONNECT_TIMEOUT_SECONDS", 300)
	if err != nil {
		return nil, fmt.Errorf("invalid APP_SSH_RECONNECT_TIMEOUT_SECONDS: %w", err)
	}
	if sshReconnectTimeout < 1 || sshReconnectTimeout > 86400 {
		return nil, errors.New("APP_SSH_RECONNECT_TIMEOUT_SECONDS must be between 1 and 86400")
	}

	authMode := strings.ToLower(strings.TrimSpace(os.Getenv("APP_AUTH_MODE")))
	if authMode == "" {
		authMode = AuthModeSingle
	}
	if authMode != AuthModeSingle && authMode != AuthModeMulti {
		return nil, fmt.Errorf("APP_AUTH_MODE must be %q or %q", AuthModeSingle, AuthModeMulti)
	}

	cfg := &Config{
		MasterKey:                  masterKey,
		ListenAddr:                 envOr("APP_LISTEN_ADDR", ":8080"),
		DBPath:                     envOr("APP_DB_PATH", "./data/webssh.db"),
		InitAdminUser:              envOr("APP_INIT_ADMIN_USER", "admin"),
		InitAdminPass:              os.Getenv("APP_INIT_ADMIN_PASS"),
		TrustedProxies:             parseList(os.Getenv("APP_TRUSTED_PROXIES")),
		PTYGraceSeconds:            ptyGrace,
		PTYBufferKB:                ptyBufferKB,
		SSHReconnectTimeoutSeconds: sshReconnectTimeout,
		AuthMode:                   authMode,
	}

	if secret := strings.TrimSpace(os.Getenv("APP_JWT_SECRET")); secret != "" {
		if len(secret) < 32 {
			return nil, errors.New("APP_JWT_SECRET must be at least 32 characters for HS256")
		}
		cfg.JWTSecret = []byte(secret)
	} else {
		mac := hmac.New(sha256.New, masterKey)
		_, _ = mac.Write([]byte("jwt-secret"))
		cfg.JWTSecret = mac.Sum(nil)
	}

	return cfg, nil
}

// DecodeMasterKey validates and decodes a 32-byte master key from the
// supported 64-character hex or base64 representations.
func DecodeMasterKey(value string) ([]byte, error) {
	return decodeMasterKey(strings.TrimSpace(value))
}

func decodeMasterKey(value string) ([]byte, error) {
	// A 64-character hexadecimal key is the preferred printable form.
	if len(value) == 64 {
		decoded, err := hex.DecodeString(value)
		if err == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}

	for _, encoding := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		decoded, err := encoding.DecodeString(value)
		if err == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}

	return nil, errors.New("must encode exactly 32 bytes (64 hex characters or a 32-byte base64 value)")
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envInt(name string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", name)
	}
	return value, nil
}

func parseList(value string) []string {
	items := make([]string, 0)
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			items = append(items, item)
		}
	}
	return items
}
