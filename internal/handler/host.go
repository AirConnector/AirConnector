package handler

import (
	"database/sql"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	appcrypto "airconnector/internal/crypto"
	"airconnector/internal/model"
	"airconnector/internal/service"
)

type HostHandler struct {
	DB     *sql.DB
	Cipher *appcrypto.AESGCM
	SSH    *service.SSHClient
	Pool   *service.SFTPPool
	Hub    *service.SessionHub
}

var hostKeyFingerprintPattern = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/]{43}$`)

type hostRequest struct {
	Name           string `json:"name"`
	GroupName      string `json:"group_name"`
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Username       string `json:"username"`
	AuthType       string `json:"auth_type"`
	Password       string `json:"password"`
	PrivateKey     string `json:"private_key"`
	Passphrase     string `json:"passphrase"`
	CredentialID   *int64 `json:"credential_id"`
	OSName         string `json:"os_name"`
	OSVersion      string `json:"os_version"`
	Remark         string `json:"remark"`
	PersistSession *bool  `json:"persist_session"`
}

func (h *HostHandler) List(c *gin.Context) {
	user := currentUser(c)
	rows, err := h.DB.Query(`
		SELECT h.id, h.user_id, h.name, h.group_name, h.host, h.port, h.username, h.auth_type,
		       h.encrypted_password, h.encrypted_private_key, h.encrypted_passphrase,
		       h.credential_id, COALESCE(c.name, ''),
		       h.os_name, h.os_version, h.remark, h.host_key_fingerprint, h.persist_session,
		       h.created_at, h.updated_at
		FROM hosts h
		LEFT JOIN credentials c ON c.id = h.credential_id AND c.user_id = h.user_id
		WHERE h.user_id = ? ORDER BY h.group_name ASC, h.name ASC, h.id ASC`, user.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer rows.Close()

	hosts := make([]model.HostResponse, 0)
	for rows.Next() {
		host, err := scanHost(rows)
		if err != nil {
			writeInternalError(c, err)
			return
		}
		hosts = append(hosts, host.Public())
	}
	if err := rows.Err(); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, hosts)
}

func (h *HostHandler) Groups(c *gin.Context) {
	user := currentUser(c)
	rows, err := h.DB.Query(`
		SELECT group_name, COUNT(*) FROM hosts
		WHERE user_id = ? GROUP BY group_name ORDER BY group_name ASC`, user.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer rows.Close()

	type group struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	groups := make([]group, 0)
	for rows.Next() {
		var item group
		if err := rows.Scan(&item.Name, &item.Count); err != nil {
			writeInternalError(c, err)
			return
		}
		groups = append(groups, item)
	}
	c.JSON(http.StatusOK, groups)
}

func (h *HostHandler) Get(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	host, err := h.SSH.LoadHost(user.ID, id)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, host.Public())
}

func (h *HostHandler) Create(c *gin.Context) {
	var req hostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	user := currentUser(c)
	if err := normalizeHostRequest(&req); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.applyCredentialBinding(&req, user.ID); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.CredentialID == nil {
		if req.AuthType == "password" && req.Password == "" {
			writeError(c, http.StatusBadRequest, "密码认证需要填写密码")
			return
		}
		if req.AuthType == "key" && strings.TrimSpace(req.PrivateKey) == "" {
			writeError(c, http.StatusBadRequest, "密钥认证需要填写私钥")
			return
		}
	}

	encPassword, err := h.Cipher.Encrypt(req.Password)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	encKey, err := h.Cipher.Encrypt(req.PrivateKey)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	encPassphrase, err := h.Cipher.Encrypt(req.Passphrase)
	if err != nil {
		writeInternalError(c, err)
		return
	}

	persistSession := true
	if req.PersistSession != nil {
		persistSession = *req.PersistSession
	}
	result, err := h.DB.Exec(`
		INSERT INTO hosts (
			user_id, name, group_name, host, port, username, auth_type,
			encrypted_password, encrypted_private_key, encrypted_passphrase,
			credential_id, os_name, os_version, remark, persist_session
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		user.ID, req.Name, req.GroupName, req.Host, req.Port, req.Username, req.AuthType,
		encPassword, encKey, encPassphrase, nullableID(req.CredentialID),
		req.OSName, req.OSVersion, req.Remark, persistSession,
	)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	id, _ := result.LastInsertId()
	host, err := h.SSH.LoadHost(user.ID, id)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusCreated, host.Public())
}

func (h *HostHandler) Update(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	current, err := h.SSH.LoadHost(user.ID, id)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}

	var req hostRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if err := normalizeHostRequest(&req); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.applyCredentialBinding(&req, user.ID); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}

	// Empty secret inputs deliberately retain the previously stored ciphertext,
	// unless the host now authenticates through a vault credential: the inline
	// ciphertexts are then dropped so stale secrets do not linger in the DB.
	encPassword := current.EncryptedPassword
	encKey := current.EncryptedPK
	encPassphrase := current.EncryptedPass
	if req.CredentialID != nil {
		encPassword = ""
		encKey = ""
		encPassphrase = ""
	}
	if req.Password != "" {
		encPassword, err = h.Cipher.Encrypt(req.Password)
		if err != nil {
			writeInternalError(c, err)
			return
		}
	}
	if req.PrivateKey != "" {
		encKey, err = h.Cipher.Encrypt(req.PrivateKey)
		if err != nil {
			writeInternalError(c, err)
			return
		}
	}
	if req.Passphrase != "" {
		encPassphrase, err = h.Cipher.Encrypt(req.Passphrase)
		if err != nil {
			writeInternalError(c, err)
			return
		}
	}

	if req.CredentialID == nil {
		if req.AuthType == "password" && encPassword == "" {
			writeError(c, http.StatusBadRequest, "密码认证需要填写密码")
			return
		}
		if req.AuthType == "key" && encKey == "" {
			writeError(c, http.StatusBadRequest, "密钥认证需要填写私钥")
			return
		}
	}

	persistSession := current.PersistSession
	if req.PersistSession != nil {
		persistSession = *req.PersistSession
	}
	if _, err := h.DB.Exec(`
		UPDATE hosts SET
			name = ?, group_name = ?, host = ?, port = ?, username = ?, auth_type = ?,
			encrypted_password = ?, encrypted_private_key = ?, encrypted_passphrase = ?,
			credential_id = ?, os_name = ?, os_version = ?, remark = ?, persist_session = ?,
			updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND user_id = ?`,
		req.Name, req.GroupName, req.Host, req.Port, req.Username, req.AuthType,
		encPassword, encKey, encPassphrase, nullableID(req.CredentialID),
		req.OSName, req.OSVersion, req.Remark, persistSession,
		id, user.ID,
	); err != nil {
		writeInternalError(c, err)
		return
	}

	h.Pool.Invalidate(user.ID, id)
	host, err := h.SSH.LoadHost(user.ID, id)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, host.Public())
}

func (h *HostHandler) Delete(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	result, err := h.DB.Exec("DELETE FROM hosts WHERE id = ? AND user_id = ?", id, user.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(c, http.StatusNotFound, "主机不存在")
		return
	}
	h.Pool.Invalidate(user.ID, id)
	if h.Hub != nil {
		h.Hub.CloseByHost(user.ID, id)
	}
	c.JSON(http.StatusOK, gin.H{"message": "主机已删除"})
}

func (h *HostHandler) Test(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	host, err := h.SSH.LoadHost(user.ID, id)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}

	client, err := h.SSH.Dial(c.Request.Context(), host)
	if err != nil {
		var mismatch *service.HostKeyMismatchError
		if errors.As(err, &mismatch) {
			c.JSON(http.StatusConflict, gin.H{
				"error":    "SSH 主机指纹已变更，请确认后信任新指纹",
				"code":     "host_key_mismatch",
				"expected": mismatch.Expected,
				"actual":   mismatch.Actual,
			})
			return
		}
		writeError(c, http.StatusBadGateway, err.Error())
		return
	}
	defer client.Close()

	info, probeErr := service.ProbeOS(client)
	if probeErr != nil {
		c.JSON(http.StatusOK, gin.H{"ok": true, "message": "SSH 连接成功，但系统探测失败", "os_info": nil})
		return
	}
	if _, err := h.DB.Exec(
		"UPDATE hosts SET os_name = ?, os_version = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ? AND user_id = ?",
		info.Name, info.Version, id, user.ID,
	); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "message": "连接成功", "os_info": info})
}

type trustHostKeyRequest struct {
	Fingerprint string `json:"fingerprint"`
}

func (h *HostHandler) TrustHostKey(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	// Check ownership before validating the request body so foreign hosts are
	// indistinguishable from missing hosts (no IDOR oracle).
	if _, err := h.SSH.LoadHost(user.ID, id); err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	var req trustHostKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	fingerprint := strings.TrimSpace(req.Fingerprint)
	if !hostKeyFingerprintPattern.MatchString(fingerprint) {
		writeError(c, http.StatusBadRequest, "指纹格式必须为 SHA256:<base64>")
		return
	}
	result, err := h.DB.Exec(`
		UPDATE hosts SET host_key_fingerprint = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND user_id = ?`, fingerprint, id, user.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(c, http.StatusNotFound, "主机不存在")
		return
	}
	h.Pool.Invalidate(user.ID, id)
	if h.Hub != nil {
		h.Hub.CloseByHost(user.ID, id)
	}
	host, err := h.SSH.LoadHost(user.ID, id)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "已信任新的 SSH 主机指纹", "host": host.Public()})
}

func (h *HostHandler) applyCredentialBinding(req *hostRequest, userID int64) error {
	if req.CredentialID != nil && *req.CredentialID <= 0 {
		req.CredentialID = nil
	}
	if req.CredentialID == nil {
		return nil
	}
	credential, err := h.SSH.LoadCredential(userID, *req.CredentialID)
	if err != nil {
		if isNoRows(err) {
			return errString("凭据不存在")
		}
		return err
	}
	req.AuthType = credential.AuthType
	return nil
}

func nullableID(id *int64) any {
	if id == nil {
		return nil
	}
	return *id
}

type importConfigRequest struct {
	Content string `json:"content"`
}

func (h *HostHandler) ImportSSHConfig(c *gin.Context) {
	var req importConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if len(req.Content) > 1024*1024 {
		writeError(c, http.StatusRequestEntityTooLarge, "配置文件不能超过 1 MB")
		return
	}
	hosts := service.ParseSSHConfig(req.Content)
	c.JSON(http.StatusOK, gin.H{"hosts": hosts})
}

type pingRequest struct {
	HostIDs []int64 `json:"host_ids"`
}

type pingResult struct {
	HostID    int64  `json:"host_id"`
	Online    bool   `json:"online"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

func (h *HostHandler) Ping(c *gin.Context) {
	var req pingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if len(req.HostIDs) == 0 {
		writeError(c, http.StatusBadRequest, "请选择至少一台主机")
		return
	}
	if len(req.HostIDs) > 500 {
		writeError(c, http.StatusBadRequest, "单次最多检测 500 台主机")
		return
	}
	user := currentUser(c)
	seen := make(map[int64]bool, len(req.HostIDs))
	hosts := make([]model.Host, 0, len(req.HostIDs))
	results := make([]pingResult, 0, len(req.HostIDs))
	for _, id := range req.HostIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		host, err := h.SSH.LoadHost(user.ID, id)
		if err != nil {
			results = append(results, pingResult{HostID: id, Error: "主机不存在"})
			continue
		}
		hosts = append(hosts, host)
	}

	semaphore := make(chan struct{}, 20)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, host := range hosts {
		host := host
		wg.Add(1)
		go func() {
			defer wg.Done()
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			start := time.Now()
			address := net.JoinHostPort(host.Host, strconv.Itoa(host.Port))
			conn, err := net.DialTimeout("tcp", address, 2*time.Second)
			latency := time.Since(start).Milliseconds()
			result := pingResult{HostID: host.ID, LatencyMS: latency}
			if err != nil {
				result.Error = "连接失败"
			} else {
				result.Online = true
				_ = conn.Close()
			}
			mu.Lock()
			results = append(results, result)
			mu.Unlock()
		}()
	}
	wg.Wait()
	c.JSON(http.StatusOK, results)
}

func normalizeHostRequest(req *hostRequest) error {
	req.Name = strings.TrimSpace(req.Name)
	req.GroupName = strings.TrimSpace(req.GroupName)
	req.Host = strings.TrimSpace(req.Host)
	req.Username = strings.TrimSpace(req.Username)
	req.AuthType = strings.ToLower(strings.TrimSpace(req.AuthType))
	req.OSName = strings.ToLower(strings.TrimSpace(req.OSName))
	req.OSVersion = strings.TrimSpace(req.OSVersion)
	req.Remark = strings.TrimSpace(req.Remark)

	if req.GroupName == "" {
		req.GroupName = "默认分组"
	}
	if req.Port == 0 {
		req.Port = 22
	}
	if req.Name == "" {
		return errString("请填写主机别名")
	}
	if req.Host == "" {
		return errString("请填写主机地址")
	}
	if strings.ContainsAny(req.Host, " \t\r\n/") {
		return errString("主机地址格式不正确")
	}
	if req.Username == "" {
		return errString("请填写 SSH 用户名")
	}
	if req.Port < 1 || req.Port > 65535 {
		return errString("端口需在 1-65535 之间")
	}
	if req.AuthType != "password" && req.AuthType != "key" {
		return errString("认证方式必须为 password 或 key")
	}
	if net.ParseIP(req.Host) == nil && len(req.Host) > 253 {
		return errString("主机名过长")
	}
	return nil
}

type errString string

func (e errString) Error() string { return string(e) }

// scanHost scans a host row in the canonical column order used across handlers.
func scanHost(scanner interface{ Scan(...any) error }) (model.Host, error) {
	var host model.Host
	var port int
	var credentialID sql.NullInt64
	err := scanner.Scan(
		&host.ID, &host.UserID, &host.Name, &host.GroupName, &host.Host, &port, &host.Username, &host.AuthType,
		&host.EncryptedPassword, &host.EncryptedPK, &host.EncryptedPass,
		&credentialID, &host.CredentialName,
		&host.OSName, &host.OSVersion, &host.Remark, &host.HostKeyFingerprint, &host.PersistSession,
		&host.CreatedAt, &host.UpdatedAt,
	)
	host.Port = port
	if credentialID.Valid {
		id := credentialID.Int64
		host.CredentialID = &id
	}
	return host, err
}
