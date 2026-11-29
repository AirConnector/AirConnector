package crypto

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	cipher, err := NewAESGCM(key)
	if err != nil {
		t.Fatal(err)
	}

	for _, plaintext := range []string{"secret-password", "-----BEGIN KEY-----\nabc\n", strings.Repeat("x", 4096)} {
		encrypted, err := cipher.Encrypt(plaintext)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(encrypted, plaintext) {
			t.Fatal("ciphertext leaked plaintext")
		}
		decrypted, err := cipher.Decrypt(encrypted)
		if err != nil {
			t.Fatal(err)
		}
		if decrypted != plaintext {
			t.Fatalf("roundtrip mismatch: %q", decrypted)
		}
	}
}

func TestEncryptionUsesFreshNonce(t *testing.T) {
	cipher, _ := NewAESGCM([]byte("0123456789abcdef0123456789abcdef"))
	first, _ := cipher.Encrypt("same")
	second, _ := cipher.Encrypt("same")
	if first == second {
		t.Fatal("expected distinct ciphertexts because of random nonces")
	}
}

func TestTamperingIsRejected(t *testing.T) {
	cipher, _ := NewAESGCM([]byte("0123456789abcdef0123456789abcdef"))
	encrypted, _ := cipher.Encrypt("important")
	raw, _ := base64.StdEncoding.DecodeString(encrypted)
	raw[len(raw)-1] ^= 0x7f
	if _, err := cipher.Decrypt(base64.StdEncoding.EncodeToString(raw)); err == nil {
		t.Fatal("expected authentication failure after tampering")
	}
}

func TestEmptyAndInvalidKey(t *testing.T) {
	if _, err := NewAESGCM([]byte("short")); err == nil {
		t.Fatal("expected invalid key length to fail")
	}
	cipher, _ := NewAESGCM([]byte("0123456789abcdef0123456789abcdef"))
	encrypted, err := cipher.Encrypt("")
	if err != nil || encrypted != "" {
		t.Fatalf("empty plaintext should stay empty: %q %v", encrypted, err)
	}
}
