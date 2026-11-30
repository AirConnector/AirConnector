package handler

import (
	"database/sql"
	"net"
	"net/http"
	"strings"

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
}

type hostRequest struct {
	Name       string `json:"name"`
	GroupName  string `json:"group_name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Username   string `json:"username"`
	AuthType   string `json:"auth_type"`
	Password   string `json:"password"`
	PrivateKey string `json:"private_key"`
	Passphrase string `json:"passphrase"`
	OSName     string `json:"os_name"`
	OSVersion  string `json:"os_version"`
	Remark     string `json:"remark"`
}

func (h *HostHandler) List(c *gin.Context) {
	user := currentUser(c)
	rows, err := h.DB.Query(`
		SELECT id, user_id, name, group_name, host, port, username, auth_type,
		       encrypted_password, encrypted_private_key, encrypted_passphrase,
		       os_name, os_version, remark, created_at, updated_at
		FROM hosts WHERE user_id = ? ORDER BY group_name ASC, name ASC, id ASC`, user.ID)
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
	if err := normalizeHostRequest(&req); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	if req.AuthType == "password" && req.Password == "" {
		writeError(c, http.StatusBadRequest, "密码认证需要填写密码")
		return
	}
	if req.AuthType == "key" && strings.TrimSpace(req.PrivateKey) == "" {
		writeError(c, http.StatusBadRequest, "密钥认证需要填写私钥")
		return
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

	user := currentUser(c)
	result, err := h.DB.Exec(`
		INSERT INTO hosts (
			user_id, name, group_name, host, port, username, auth_type,
			encrypted_password, encrypted_private_key, encrypted_passphrase,
			os_name, os_version, remark
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		user.ID, req.Name, req.GroupName, req.Host, req.Port, req.Username, req.AuthType,
		encPassword, encKey, encPassphrase, req.OSName, req.OSVersion, req.Remark,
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

	// Empty secret inputs deliberately retain the previously stored ciphertext.
	encPassword := current.EncryptedPassword
	encKey := current.EncryptedPK
	encPassphrase := current.EncryptedPass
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

	if req.AuthType == "password" && encPassword == "" {
		writeError(c, http.StatusBadRequest, "密码认证需要填写密码")
		return
	}
	if req.AuthType == "key" && encKey == "" {
		writeError(c, http.StatusBadRequest, "密钥认证需要填写私钥")
		return
	}

	if _, err := h.DB.Exec(`
		UPDATE hosts SET
			name = ?, group_name = ?, host = ?, port = ?, username = ?, auth_type = ?,
			encrypted_password = ?, encrypted_private_key = ?, encrypted_passphrase = ?,
			os_name = ?, os_version = ?, remark = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND user_id = ?`,
		req.Name, req.GroupName, req.Host, req.Port, req.Username, req.AuthType,
		encPassword, encKey, encPassphrase, req.OSName, req.OSVersion, req.Remark,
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
	err := scanner.Scan(
		&host.ID, &host.UserID, &host.Name, &host.GroupName, &host.Host, &port, &host.Username, &host.AuthType,
		&host.EncryptedPassword, &host.EncryptedPK, &host.EncryptedPass,
		&host.OSName, &host.OSVersion, &host.Remark, &host.CreatedAt, &host.UpdatedAt,
	)
	host.Port = port
	return host, err
}
