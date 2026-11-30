package service

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// GenerateEd25519Key creates an OpenSSH-format private key and an
// authorized_keys-compatible public key line.
func GenerateEd25519Key(passphrase, comment string) (privateKey, publicKey string, err error) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}

	comment = strings.TrimSpace(comment)
	if comment == "" {
		comment = "airconnector"
	}

	var block *pem.Block
	if passphrase != "" {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(private, comment, []byte(passphrase))
	} else {
		block, err = ssh.MarshalPrivateKey(private, comment)
	}
	if err != nil {
		return "", "", fmt.Errorf("marshal OpenSSH private key: %w", err)
	}

	sshPublic, err := ssh.NewPublicKey(public)
	if err != nil {
		return "", "", err
	}
	publicLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPublic))) + " " + comment
	return string(pem.EncodeToMemory(block)), publicLine, nil
}

// PublicKeyForSigner returns an authorized_keys-compatible public key.
func PublicKeyForSigner(signer ssh.Signer, comment string) string {
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if comment = strings.TrimSpace(comment); comment != "" {
		line += " " + comment
	}
	return line
}
