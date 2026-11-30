package service

import (
	"context"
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

func (s *SSHClient) LoadHost(userID, hostID int64) (model.Host, error) {
	var h model.Host
	err := s.DB.QueryRow(`
		SELECT id, user_id, name, group_name, host, port, username, auth_type,
		       encrypted_password, encrypted_private_key, encrypted_passphrase,
		       os_name, os_version, remark, created_at, updated_at
		FROM hosts WHERE id = ? AND user_id = ?`, hostID, userID,
	).Scan(
		&h.ID, &h.UserID, &h.Name, &h.GroupName, &h.Host, &h.Port, &h.Username, &h.AuthType,
		&h.EncryptedPassword, &h.EncryptedPK, &h.EncryptedPass,
		&h.OSName, &h.OSVersion, &h.Remark, &h.CreatedAt, &h.UpdatedAt,
	)
	if err != nil {
		return model.Host{}, err
	}
	return h, nil
}

func (s *SSHClient) authMethods(h model.Host) ([]ssh.AuthMethod, error) {
	methods := make([]ssh.AuthMethod, 0, 2)

	switch h.AuthType {
	case "password":
		password, err := s.Cipher.Decrypt(h.EncryptedPassword)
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
		privateKey, err := s.Cipher.Decrypt(h.EncryptedPK)
		if err != nil {
			return nil, fmt.Errorf("解密私钥失败: %w", err)
		}
		if strings.TrimSpace(privateKey) == "" {
			return nil, errors.New("该主机未保存私钥")
		}
		passphrase, err := s.Cipher.Decrypt(h.EncryptedPass)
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
		return nil, fmt.Errorf("不支持的身份验证类型: %s", h.AuthType)
	}
	return methods, nil
}

func (s *SSHClient) Dial(ctx context.Context, h model.Host) (*ssh.Client, error) {
	methods, err := s.authMethods(h)
	if err != nil {
		return nil, err
	}

	address := net.JoinHostPort(h.Host, fmt.Sprintf("%d", h.Port))
	dialer := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("连接 %s 超时或失败: %w", address, err)
	}
	if tcpConn, ok := conn.(*net.TCPConn); ok {
		_ = tcpConn.SetKeepAlive(true)
		_ = tcpConn.SetKeepAlivePeriod(30 * time.Second)
	}

	config := &ssh.ClientConfig{
		User:            h.Username,
		Auth:            methods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // hosts are private per-user assets without a managed known_hosts store
		Timeout:         12 * time.Second,
		ClientVersion:   "SSH-2.0-AirConnector",
	}
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("SSH 认证失败: %w", err)
	}
	return ssh.NewClient(sshConn, chans, reqs), nil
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
