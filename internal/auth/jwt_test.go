package auth

import (
	"testing"
	"time"

	"airconnector/internal/model"
)

func TestIssueAndParse(t *testing.T) {
	manager := NewJWTManager([]byte("test-secret"))
	user := model.User{ID: 42, Username: "alice", Role: "user"}
	token, expiresAt, err := manager.Issue(user)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(expiresAt) <= 0 {
		t.Fatal("token should have a future expiry")
	}
	claims, err := manager.Parse(token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.UserID != 42 || claims.Username != "alice" || claims.Role != "user" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestParseRejectsWrongSecret(t *testing.T) {
	token, _, err := NewJWTManager([]byte("secret-a")).Issue(model.User{ID: 1, Username: "a", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewJWTManager([]byte("secret-b")).Parse(token); err == nil {
		t.Fatal("expected signature validation to fail")
	}
}
