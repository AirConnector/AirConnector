package config

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func TestLoadRequiresMasterKey(t *testing.T) {
	t.Setenv("APP_MASTER_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing APP_MASTER_KEY to fail")
	}
}

func TestLoadInstallsDefaultsAndDerivesJWTSecret(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	t.Setenv("APP_MASTER_KEY", hex.EncodeToString(key))
	t.Setenv("APP_JWT_SECRET", "")
	t.Setenv("APP_LISTEN_ADDR", "")
	t.Setenv("APP_DB_PATH", "")
	t.Setenv("APP_INIT_ADMIN_USER", "")
	t.Setenv("APP_TRUSTED_PROXIES", "")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":8080" || cfg.DBPath != "./data/webssh.db" || cfg.InitAdminUser != "admin" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if len(cfg.TrustedProxies) != 0 {
		t.Fatalf("trusted proxies should default to empty: %+v", cfg.TrustedProxies)
	}
	if cfg.PTYGraceSeconds != 120 || cfg.PTYBufferKB != 512 || cfg.SSHReconnectTimeoutSeconds != 300 {
		t.Fatalf("unexpected PTY defaults: grace=%d buffer=%d reconnect=%d", cfg.PTYGraceSeconds, cfg.PTYBufferKB, cfg.SSHReconnectTimeoutSeconds)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("jwt-secret"))
	if !hmac.Equal(cfg.JWTSecret, mac.Sum(nil)) {
		t.Fatal("JWT secret was not derived deterministically")
	}
}

func TestLoadUsesExplicitJWTSecret(t *testing.T) {
	secret := "custom-secret-that-is-long-enough-for-hs256"
	t.Setenv("APP_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("APP_JWT_SECRET", secret)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.JWTSecret) != secret {
		t.Fatalf("unexpected JWT secret: %q", cfg.JWTSecret)
	}
}

func TestLoadRejectsShortJWTSecret(t *testing.T) {
	t.Setenv("APP_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("APP_JWT_SECRET", "short")
	if _, err := Load(); err == nil {
		t.Fatal("expected short APP_JWT_SECRET to be rejected")
	}
}

func TestPTYGraceSeconds(t *testing.T) {
	t.Setenv("APP_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("APP_PTY_GRACE_SECONDS", "15")
	t.Setenv("APP_PTY_BUFFER_KB", "1024")
	t.Setenv("APP_SSH_RECONNECT_TIMEOUT_SECONDS", "45")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PTYGraceSeconds != 15 || cfg.PTYBufferKB != 1024 || cfg.SSHReconnectTimeoutSeconds != 45 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	t.Setenv("APP_PTY_GRACE_SECONDS", "-1")
	if _, err := Load(); err == nil {
		t.Fatal("expected negative PTY grace to fail")
	}
	t.Setenv("APP_PTY_GRACE_SECONDS", "not-a-number")
	if _, err := Load(); err == nil {
		t.Fatal("expected malformed PTY grace to fail")
	}
	t.Setenv("APP_PTY_GRACE_SECONDS", "10")
	t.Setenv("APP_PTY_BUFFER_KB", "8")
	if _, err := Load(); err == nil {
		t.Fatal("expected too-small PTY buffer to fail")
	}
	t.Setenv("APP_PTY_BUFFER_KB", "512")
	t.Setenv("APP_SSH_RECONNECT_TIMEOUT_SECONDS", "0")
	if _, err := Load(); err == nil {
		t.Fatal("expected zero SSH reconnect timeout to fail")
	}
}

func TestDecodeMasterKey(t *testing.T) {
	valid := make([]byte, 32)
	for i := range valid {
		valid[i] = byte(255 - i)
	}
	cases := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{"hex", hex.EncodeToString(valid), false},
		{"base64", base64.StdEncoding.EncodeToString(valid), false},
		{"raw-std-base64", base64.RawStdEncoding.EncodeToString(valid), false},
		{"url-base64", base64.URLEncoding.EncodeToString(valid), false},
		{"too-short", base64.StdEncoding.EncodeToString(valid[:16]), true},
		{"not-base64", "****", true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			decoded, err := decodeMasterKey(test.value)
			if test.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(decoded) != 32 {
				t.Fatalf("expected 32 bytes, got %d", len(decoded))
			}
		})
	}
}

func TestTrustedProxiesParsing(t *testing.T) {
	t.Setenv("APP_MASTER_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("APP_TRUSTED_PROXIES", " 127.0.0.1, 172.16.0.0/12, ,10.0.0.0/8 ")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"127.0.0.1", "172.16.0.0/12", "10.0.0.0/8"}
	if len(cfg.TrustedProxies) != len(want) {
		t.Fatalf("got %v, want %v", cfg.TrustedProxies, want)
	}
	for i := range want {
		if cfg.TrustedProxies[i] != want[i] {
			t.Fatalf("got %v, want %v", cfg.TrustedProxies, want)
		}
	}
}
