package handler

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/ssh"

	appcrypto "airconnector/internal/crypto"
	"airconnector/internal/model"
	"airconnector/internal/service"
)

type CredentialHandler struct {
	DB     *sql.DB
	Cipher *appcrypto.AESGCM
	SSH    *service.SSHClient
	Pool   *service.SFTPPool
}

type credentialRequest struct {
	Name       string `json:"name"`
	AuthType   string `json:"auth_type"`
	Password   string `json:"password"`
	PrivateKey string `json:"private_key"`
	Passphrase string `json:"passphrase"`
}

func (h *CredentialHandler) List(c *gin.Context) {
	user := currentUser(c)
	rows, err := h.DB.Query(`
		SELECT id, user_id, name, auth_type, encrypted_password,
		       encrypted_private_key, encrypted_passphrase, created_at, updated_at
		FROM credentials WHERE user_id = ? ORDER BY name ASC, id ASC`, user.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	defer rows.Close()

	credentials := make([]model.CredentialResponse, 0)
	for rows.Next() {
		credential, err := scanCredential(rows)
		if err != nil {
			writeInternalError(c, err)
			return
		}
		credentials = append(credentials, credential.Public())
	}
	if err := rows.Err(); err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, credentials)
}

func (h *CredentialHandler) Create(c *gin.Context) {
	var req credentialRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if err := normalizeCredentialRequest(&req, false, nil); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	user := currentUser(c)
	credential, err := h.insertCredential(user.ID, req)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusCreated, credential.Public())
}

func (h *CredentialHandler) Update(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	current, err := h.SSH.LoadCredential(user.ID, id)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "凭据不存在")
			return
		}
		writeInternalError(c, err)
		return
	}

	var req credentialRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if err := normalizeCredentialRequest(&req, true, &current); err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}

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
		// A replacement private key without a passphrase must not inherit the
		// previous key's passphrase.
		encPassphrase = ""
	}
	if req.Passphrase != "" {
		encPassphrase, err = h.Cipher.Encrypt(req.Passphrase)
		if err != nil {
			writeInternalError(c, err)
			return
		}
	}
	// Drop ciphertexts that no longer belong to the final auth type so stale
	// secrets do not linger in the vault after a password<->key switch.
	if req.AuthType == "key" {
		encPassword = ""
	} else {
		encKey = ""
		encPassphrase = ""
	}
	if req.AuthType == "password" && encPassword == "" {
		writeError(c, http.StatusBadRequest, "密码凭据需要填写密码")
		return
	}
	if req.AuthType == "key" && encKey == "" {
		writeError(c, http.StatusBadRequest, "密钥凭据需要填写私钥")
		return
	}

	if _, err := h.DB.Exec(`
		UPDATE credentials SET name = ?, auth_type = ?, encrypted_password = ?,
			encrypted_private_key = ?, encrypted_passphrase = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND user_id = ?`,
		req.Name, req.AuthType, encPassword, encKey, encPassphrase, id, user.ID,
	); err != nil {
		writeInternalError(c, err)
		return
	}
	// Hosts bound to this credential keep pooled SFTP connections that were
	// authenticated with the previous secret; drop them so the next operation
	// uses the updated credential.
	if h.Pool != nil {
		rows, queryErr := h.DB.Query(
			"SELECT id FROM hosts WHERE credential_id = ? AND user_id = ?", id, user.ID)
		if queryErr == nil {
			hostIDs := make([]int64, 0)
			for rows.Next() {
				var hostID int64
				if rows.Scan(&hostID) == nil {
					hostIDs = append(hostIDs, hostID)
				}
			}
			rows.Close()
			for _, hostID := range hostIDs {
				h.Pool.Invalidate(user.ID, hostID)
			}
		}
	}
	credential, err := h.SSH.LoadCredential(user.ID, id)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusOK, credential.Public())
}

func (h *CredentialHandler) Delete(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	var references int
	if err := h.DB.QueryRow(
		"SELECT COUNT(*) FROM hosts WHERE credential_id = ? AND user_id = ?", id, user.ID,
	).Scan(&references); err != nil {
		writeInternalError(c, err)
		return
	}
	if references > 0 {
		c.JSON(http.StatusConflict, gin.H{
			"error":            fmt.Sprintf("该凭据仍被 %d 台主机引用，请先解除绑定", references),
			"referenced_hosts": references,
		})
		return
	}
	result, err := h.DB.Exec("DELETE FROM credentials WHERE id = ? AND user_id = ?", id, user.ID)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		writeError(c, http.StatusNotFound, "凭据不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "凭据已删除"})
}

type generateKeyRequest struct {
	Name       string `json:"name"`
	Passphrase string `json:"passphrase"`
}

func (h *CredentialHandler) GenerateKey(c *gin.Context) {
	var req generateKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Ed25519 " + time.Now().Format("20060102-150405")
	}
	if len([]rune(name)) > 120 {
		writeError(c, http.StatusBadRequest, "凭据名称不能超过 120 个字符")
		return
	}
	if strings.ContainsAny(name, "\x00\r\n") {
		writeError(c, http.StatusBadRequest, "凭据名称包含非法字符")
		return
	}
	if len(req.Passphrase) > 256 {
		writeError(c, http.StatusBadRequest, "私钥口令过长")
		return
	}
	privateKey, publicKey, err := service.GenerateEd25519Key(req.Passphrase, name)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	user := currentUser(c)
	credential, err := h.insertCredential(user.ID, credentialRequest{
		Name:       name,
		AuthType:   "key",
		PrivateKey: privateKey,
		Passphrase: req.Passphrase,
	})
	if err != nil {
		writeInternalError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"credential": credential.Public(), "public_key": publicKey})
}

func (h *CredentialHandler) PublicKey(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	credential, err := h.SSH.LoadCredential(user.ID, id)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "凭据不存在")
			return
		}
		writeInternalError(c, err)
		return
	}
	if credential.AuthType != "key" {
		writeError(c, http.StatusBadRequest, "该凭据不是密钥类型")
		return
	}
	signer, err := h.SSH.SignerFromCredential(credential)
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"public_key": service.PublicKeyForSigner(signer, credential.Name),
	})
}

type deployKeyRequest struct {
	CredentialID   *int64 `json:"credential_id"`
	SwitchHost     bool   `json:"switch_host"`
	CredentialName string `json:"credential_name"`
}

func (h *CredentialHandler) DeployKey(c *gin.Context) {
	hostID, ok := pathID(c)
	if !ok {
		return
	}
	user := currentUser(c)
	host, err := h.SSH.LoadHost(user.ID, hostID)
	if err != nil {
		if isNoRows(err) {
			writeError(c, http.StatusNotFound, "主机不存在")
			return
		}
		writeInternalError(c, err)
		return
	}

	effectiveAuth, err := h.SSH.EffectiveAuthType(user.ID, host)
	if err != nil {
		writeInternalError(c, err)
		return
	}
	if effectiveAuth != "password" {
		writeError(c, http.StatusBadRequest, "仅支持为当前使用密码认证的主机部署公钥")
		return
	}

	var req deployKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	var credential model.Credential
	if req.CredentialID != nil && *req.CredentialID > 0 {
		credential, err = h.SSH.LoadCredential(user.ID, *req.CredentialID)
		if err != nil {
			if isNoRows(err) {
				writeError(c, http.StatusNotFound, "目标凭据不存在")
				return
			}
			writeInternalError(c, err)
			return
		}
		if credential.AuthType != "key" {
			writeError(c, http.StatusBadRequest, "目标凭据必须为密钥类型")
			return
		}
	} else {
		name := strings.TrimSpace(req.CredentialName)
		if name == "" {
			name = fmt.Sprintf("%s-ed25519-%s", host.Name, time.Now().Format("20060102-150405"))
		}
		privateKey, _, keyErr := service.GenerateEd25519Key("", name)
		if keyErr != nil {
			writeInternalError(c, keyErr)
			return
		}
		credential, err = h.insertCredential(user.ID, credentialRequest{
			Name:       name,
			AuthType:   "key",
			PrivateKey: privateKey,
		})
		if err != nil {
			writeInternalError(c, err)
			return
		}
	}

	signer, err := h.SSH.SignerFromCredential(credential)
	if err != nil {
		writeError(c, http.StatusBadRequest, err.Error())
		return
	}
	publicKey := service.PublicKeyForSigner(signer, "airconnector:"+credential.Name)

	passwordClient, err := h.SSH.Dial(c.Request.Context(), host)
	if err != nil {
		writeError(c, http.StatusBadGateway, "使用密码建立 SSH 连接失败: "+err.Error())
		return
	}
	defer passwordClient.Close()

	script := fmt.Sprintf(`set -e
umask 077
mkdir -p "$HOME/.ssh"
chmod 700 "$HOME/.ssh"
touch "$HOME/.ssh/authorized_keys"
chmod 600 "$HOME/.ssh/authorized_keys"
KEY=%s
grep -qxF "$KEY" "$HOME/.ssh/authorized_keys" 2>/dev/null || printf '%%s\n' "$KEY" >> "$HOME/.ssh/authorized_keys"
`, service.ShellQuote(publicKey))
	if output, err := service.ExecSSH(c.Request.Context(), passwordClient, script, 20*time.Second); err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		writeError(c, http.StatusBadGateway, "部署公钥失败: "+message)
		return
	}

	credentialID := credential.ID
	verifyHost := host
	verifyHost.AuthType = "key"
	verifyHost.CredentialID = &credentialID
	verifyClient, err := h.SSH.Dial(c.Request.Context(), verifyHost)
	if err != nil {
		writeError(c, http.StatusBadGateway, "公钥已追加，但密钥登录验证失败: "+err.Error())
		return
	}
	_ = verifyClient.Close()

	switched := false
	if req.SwitchHost {
		if _, err := h.DB.Exec(`
			UPDATE hosts SET credential_id = ?, auth_type = 'key', updated_at = CURRENT_TIMESTAMP
			WHERE id = ? AND user_id = ?`, credential.ID, host.ID, user.ID,
		); err != nil {
			writeInternalError(c, err)
			return
		}
		h.Pool.Invalidate(user.ID, host.ID)
		switched = true
	}

	c.JSON(http.StatusOK, gin.H{
		"message":       "公钥部署成功，已通过密钥登录验证",
		"credential":    credential.Public(),
		"public_key":    publicKey,
		"switched_host": switched,
	})
}

func normalizeCredentialRequest(req *credentialRequest, updating bool, current *model.Credential) error {
	req.Name = strings.TrimSpace(req.Name)
	req.AuthType = strings.ToLower(strings.TrimSpace(req.AuthType))
	if req.Name == "" {
		return errString("请填写凭据名称")
	}
	if len([]rune(req.Name)) > 120 {
		return errString("凭据名称不能超过 120 个字符")
	}
	if strings.ContainsAny(req.Name, "\x00\r\n") {
		return errString("凭据名称包含非法字符")
	}
	if req.AuthType != "password" && req.AuthType != "key" {
		return errString("认证方式必须为 password 或 key")
	}
	if len(req.Password) > 4096 {
		return errString("密码过长（最多 4 KB）")
	}
	if len(req.Passphrase) > 4096 {
		return errString("私钥口令过长（最多 4 KB）")
	}
	if len(req.PrivateKey) > 256*1024 {
		return errString("私钥过长（最多 256 KB）")
	}
	if req.AuthType == "password" {
		if req.Password == "" && (!updating || current == nil || current.EncryptedPassword == "") {
			return errString("密码凭据需要填写密码")
		}
	}
	if req.AuthType == "key" {
		if strings.TrimSpace(req.PrivateKey) == "" && (!updating || current == nil || current.EncryptedPK == "") {
			return errString("密钥凭据需要填写私钥")
		}
		key := strings.TrimSpace(req.PrivateKey)
		if key != "" {
			var err error
			if req.Passphrase != "" {
				_, err = ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(req.Passphrase))
			} else {
				_, err = ssh.ParsePrivateKey([]byte(key))
			}
			if err != nil {
				return errString("无法解析私钥: " + err.Error())
			}
		}
	}
	return nil
}

func (h *CredentialHandler) insertCredential(userID int64, req credentialRequest) (model.Credential, error) {
	encPassword, err := h.Cipher.Encrypt(req.Password)
	if err != nil {
		return model.Credential{}, err
	}
	encKey, err := h.Cipher.Encrypt(req.PrivateKey)
	if err != nil {
		return model.Credential{}, err
	}
	encPassphrase, err := h.Cipher.Encrypt(req.Passphrase)
	if err != nil {
		return model.Credential{}, err
	}
	result, err := h.DB.Exec(`
		INSERT INTO credentials (user_id, name, auth_type, encrypted_password,
			encrypted_private_key, encrypted_passphrase)
		VALUES (?, ?, ?, ?, ?, ?)`,
		userID, req.Name, req.AuthType, encPassword, encKey, encPassphrase,
	)
	if err != nil {
		return model.Credential{}, err
	}
	id, _ := result.LastInsertId()
	return h.SSH.LoadCredential(userID, id)
}

func scanCredential(scanner interface{ Scan(...any) error }) (model.Credential, error) {
	var credential model.Credential
	err := scanner.Scan(
		&credential.ID, &credential.UserID, &credential.Name, &credential.AuthType,
		&credential.EncryptedPassword, &credential.EncryptedPK, &credential.EncryptedPass,
		&credential.CreatedAt, &credential.UpdatedAt,
	)
	return credential, err
}
