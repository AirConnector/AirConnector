package service

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	appcrypto "airconnector/internal/crypto"
	"airconnector/internal/model"
)

type SSHClient struct {
	DB     *sql.DB
	Cipher *appcrypto.AESGCM
}

type OSInfo struct {
	Name       string `json:"os_name"`
	Version    string `json:"os_version"`
	PrettyName string `json:"pretty_name"`
}

// HostKeyMismatchError is returned during the SSH handshake when the observed
// host key differs from the fingerprint previously stored for the host.
type HostKeyMismatchError struct {
	Expected string
	Actual   string
}

func (e *HostKeyMismatchError) Error() string {
	return "SSH 主机指纹已变更"
}

func (s *SSHClient) LoadHost(userID, hostID int64) (model.Host, error) {
	var h model.Host
	var credentialID sql.NullInt64
	err := s.DB.QueryRow(`
		SELECT h.id, h.user_id, h.name, h.group_name, h.host, h.port, h.username, h.auth_type,
		       h.encrypted_password, h.encrypted_private_key, h.encrypted_passphrase,
		       h.credential_id, COALESCE(c.name, ''),
		       h.os_name, h.os_version, h.remark, h.host_key_fingerprint, h.persist_session,
		       h.created_at, h.updated_at
		FROM hosts h
		LEFT JOIN credentials c ON c.id = h.credential_id AND c.user_id = h.user_id
		WHERE h.id = ? AND h.user_id = ?`, hostID, userID,
	).Scan(
		&h.ID, &h.UserID, &h.Name, &h.GroupName, &h.Host, &h.Port, &h.Username, &h.AuthType,
		&h.EncryptedPassword, &h.EncryptedPK, &h.EncryptedPass,
		&credentialID, &h.CredentialName,
		&h.OSName, &h.OSVersion, &h.Remark, &h.HostKeyFingerprint, &h.PersistSession,
		&h.CreatedAt, &h.UpdatedAt,
	)
	if err != nil {
		return model.Host{}, err
	}
	if credentialID.Valid {
		id := credentialID.Int64
		h.CredentialID = &id
	}
	return h, nil
}

func (s *SSHClient) LoadCredential(userID, credentialID int64) (model.Credential, error) {
	var credential model.Credential
	err := s.DB.QueryRow(`
		SELECT id, user_id, name, auth_type, encrypted_password,
		       encrypted_private_key, encrypted_passphrase, created_at, updated_at
		FROM credentials WHERE id = ? AND user_id = ?`, credentialID, userID,
	).Scan(
		&credential.ID, &credential.UserID, &credential.Name, &credential.AuthType,
		&credential.EncryptedPassword, &credential.EncryptedPK, &credential.EncryptedPass,
		&credential.CreatedAt, &credential.UpdatedAt,
	)
	return credential, err
}

// EffectiveAuthType returns the authentication type that will actually be used
// for a host, taking a bound vault credential into account.
func (s *SSHClient) EffectiveAuthType(userID int64, h model.Host) (string, error) {
	if h.CredentialID == nil {
		return h.AuthType, nil
	}
	credential, err := s.LoadCredential(userID, *h.CredentialID)
	if err != nil {
		return "", err
	}
	return credential.AuthType, nil
}

// SignerFromCredential decrypts and parses a key credential.
func (s *SSHClient) SignerFromCredential(credential model.Credential) (ssh.Signer, error) {
	privateKey, err := s.Cipher.Decrypt(credential.EncryptedPK)
	if err != nil {
		return nil, fmt.Errorf("解密私钥失败: %w", err)
	}
	if strings.TrimSpace(privateKey) == "" {
		return nil, errors.New("凭据未保存私钥")
	}
	passphrase, err := s.Cipher.Decrypt(credential.EncryptedPass)
	if err != nil {
		return nil, fmt.Errorf("解密私钥口令失败: %w", err)
	}
	var signer ssh.Signer
	if passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(privateKey), []byte(passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey([]byte(privateKey))
	}
	if err != nil {
		return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
	}
	return signer, nil
}

func (s *SSHClient) authMethods(h model.Host) ([]ssh.AuthMethod, error) {
	methods := make([]ssh.AuthMethod, 0, 2)

	authType := h.AuthType
	encryptedPassword := h.EncryptedPassword
	encryptedPrivateKey := h.EncryptedPK
	encryptedPassphrase := h.EncryptedPass
	if h.CredentialID != nil {
		credential, err := s.LoadCredential(h.UserID, *h.CredentialID)
		if err != nil {
			return nil, fmt.Errorf("读取凭据库失败: %w", err)
		}
		authType = credential.AuthType
		encryptedPassword = credential.EncryptedPassword
		encryptedPrivateKey = credential.EncryptedPK
		encryptedPassphrase = credential.EncryptedPass
	}

	switch authType {
	case "password":
		password, err := s.Cipher.Decrypt(encryptedPassword)
		if err != nil {
			return nil, fmt.Errorf("解密主机密码失败: %w", err)
		}
		if password == "" {
			return nil, errors.New("该主机未保存密码")
		}
		methods = append(methods, ssh.Password(password))
		methods = append(methods, ssh.KeyboardInteractive(func(_, _ string, questions []string, echos []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = password
			}
			return answers, nil
		}))
	case "key":
		privateKey, err := s.Cipher.Decrypt(encryptedPrivateKey)
		if err != nil {
			return nil, fmt.Errorf("解密私钥失败: %w", err)
		}
		if strings.TrimSpace(privateKey) == "" {
			return nil, errors.New("该主机未保存私钥")
		}
		passphrase, err := s.Cipher.Decrypt(encryptedPassphrase)
		if err != nil {
			return nil, fmt.Errorf("解密私钥口令失败: %w", err)
		}

		var signer ssh.Signer
		if passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(privateKey), []byte(passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(privateKey))
		}
		if err != nil {
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		methods = append(methods, ssh.PublicKeys(signer))
	default:
		return nil, fmt.Errorf("不支持的身份验证类型: %s", authType)
	}
	return methods, nil
}

func (s *SSHClient) Dial(ctx context.Context, h model.Host) (*ssh.Client, error) {
	methods, err := s.authMethods(h)
	if err != nil {
		return nil, err
	}

	address := net.JoinHostPort(h.Host, fmt.Sprintf("%d", h.Port))
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("连接 %s 超时或失败: %w", address, err)
	}
	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetKeepAlive(true)
		_ = tcpConn.SetKeepAlivePeriod(15 * time.Second)
	}

	config := &ssh.ClientConfig{
		User:            h.Username,
		Auth:            methods,
		HostKeyCallback: s.hostKeyCallback(h),
		Timeout:         10 * time.Second,
		ClientVersion:   "SSH-2.0-AirConnector",
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("SSH 认证失败: %w", err)
	}
	return ssh.NewClient(sshConn, chans, reqs), nil
}

func (s *SSHClient) hostKeyCallback(h model.Host) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		actual := ssh.FingerprintSHA256(key)
		expected := strings.TrimSpace(h.HostKeyFingerprint)
		if expected == "" {
			return s.rememberHostKey(h.UserID, h.ID, actual)
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1 {
			return nil
		}
		return &HostKeyMismatchError{Expected: expected, Actual: actual}
	}
}

func (s *SSHClient) rememberHostKey(userID, hostID int64, actual string) error {
	result, err := s.DB.Exec(`
		UPDATE hosts SET host_key_fingerprint = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND user_id = ?
		  AND (host_key_fingerprint IS NULL OR host_key_fingerprint = '')`,
		actual, hostID, userID,
	)
	if err != nil {
		return fmt.Errorf("保存 SSH 主机指纹失败: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("保存 SSH 主机指纹失败: %w", err)
	}
	if affected == 1 {
		return nil
	}
	var stored string
	if err := s.DB.QueryRow(
		"SELECT host_key_fingerprint FROM hosts WHERE id = ? AND user_id = ?", hostID, userID,
	).Scan(&stored); err != nil {
		return fmt.Errorf("读取 SSH 主机指纹失败: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(stored)), []byte(actual)) == 1 {
		return nil
	}
	return &HostKeyMismatchError{Expected: stored, Actual: actual}
}

// ProbeOS runs in a separate, non-interactive SSH session so it never touches
// the user's PTY stream. It is bounded to three seconds.
func ProbeOS(client *ssh.Client) (OSInfo, error) {
	session, err := client.NewSession()
	if err != nil {
		return OSInfo{}, err
	}
	defer session.Close()

	type result struct {
		output []byte
		err    error
	}
	done := make(chan result, 1)
	go func() {
		output, runErr := session.Output("cat /etc/os-release 2>/dev/null || cat /etc/redhat-release 2>/dev/null")
		done <- result{output: output, err: runErr}
	}()

	select {
	case <-time.After(3 * time.Second):
		_ = session.Close()
		return OSInfo{}, errors.New("操作系统探测超时")
	case got := <-done:
		if len(strings.TrimSpace(string(got.output))) == 0 {
			if got.err != nil {
				return OSInfo{}, got.err
			}
			return OSInfo{}, errors.New("未找到操作系统版本信息")
		}
		return ParseOSRelease(string(got.output))
	}
}

var releaseLine = regexp.MustCompile(`(?i)^([a-z][a-z0-9 _-]*?)\s+(?:linux\s+)?release\s+([0-9][0-9.]*)`)

func ParseOSRelease(raw string) (OSInfo, error) {
	values := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"'`)
		values[strings.ToUpper(key)] = value
	}

	name := strings.ToLower(strings.TrimSpace(values["ID"]))
	version := normalizeVersion(values["VERSION_ID"])
	pretty := strings.TrimSpace(values["PRETTY_NAME"])

	if name == "" {
		if match := releaseLine.FindStringSubmatch(raw); len(match) == 3 {
			name = normalizeDistroName(match[1])
			if version == "" {
				version = normalizeVersion(match[2])
			}
			if pretty == "" {
				pretty = strings.TrimSpace(strings.SplitN(raw, "\n", 2)[0])
			}
		}
	}

	if name == "" {
		return OSInfo{}, errors.New("无法解析操作系统标识")
	}
	if version == "" {
		version = "*"
	}
	if pretty == "" {
		pretty = strings.TrimSpace(name + " " + version)
		if version == "*" {
			pretty = name
		}
	}

	return OSInfo{Name: name, Version: version, PrettyName: pretty}, nil
}

func normalizeVersion(version string) string {
	version = strings.TrimSpace(strings.Trim(version, `"'`))
	if version == "" || version == "*" {
		return version
	}
	parts := strings.Split(version, ".")
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return strings.Join(parts, ".")
}

func normalizeDistroName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, " ", "")
	switch {
	case strings.Contains(name, "redhat") || name == "rhel":
		return "rhel"
	case strings.Contains(name, "centos"):
		return "centos"
	case strings.Contains(name, "rocky"):
		return "rocky"
	case strings.Contains(name, "alma"):
		return "almalinux"
	case strings.Contains(name, "fedora"):
		return "fedora"
	case strings.Contains(name, "ubuntu"):
		return "ubuntu"
	case strings.Contains(name, "debian"):
		return "debian"
	case strings.Contains(name, "alpine"):
		return "alpine"
	}
	return name
}
