package model

import "time"

type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	Disabled     bool      `json:"disabled"`
	TokenVersion int64     `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Host struct {
	ID                 int64     `json:"id"`
	UserID             int64     `json:"-"`
	Name               string    `json:"name"`
	GroupName          string    `json:"group_name"`
	Host               string    `json:"host"`
	Port               int       `json:"port"`
	Username           string    `json:"username"`
	AuthType           string    `json:"auth_type"`
	EncryptedPassword  string    `json:"-"`
	EncryptedPK        string    `json:"-"`
	EncryptedPass      string    `json:"-"`
	CredentialID       *int64    `json:"credential_id"`
	CredentialName     string    `json:"credential_name"`
	OSName             string    `json:"os_name"`
	OSVersion          string    `json:"os_version"`
	Remark             string    `json:"remark"`
	HostKeyFingerprint string    `json:"host_key_fingerprint"`
	PersistSession     bool      `json:"persist_session"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type HostResponse struct {
	ID                 int64     `json:"id"`
	Name               string    `json:"name"`
	GroupName          string    `json:"group_name"`
	Host               string    `json:"host"`
	Port               int       `json:"port"`
	Username           string    `json:"username"`
	AuthType           string    `json:"auth_type"`
	HasPassword        bool      `json:"has_password"`
	HasPrivateKey      bool      `json:"has_private_key"`
	HasPassphrase      bool      `json:"has_passphrase"`
	CredentialID       *int64    `json:"credential_id"`
	CredentialName     string    `json:"credential_name"`
	OSName             string    `json:"os_name"`
	OSVersion          string    `json:"os_version"`
	Remark             string    `json:"remark"`
	HostKeyFingerprint string    `json:"host_key_fingerprint"`
	PersistSession     bool      `json:"persist_session"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func (h Host) Public() HostResponse {
	return HostResponse{
		ID:                 h.ID,
		Name:               h.Name,
		GroupName:          h.GroupName,
		Host:               h.Host,
		Port:               h.Port,
		Username:           h.Username,
		AuthType:           h.AuthType,
		HasPassword:        h.EncryptedPassword != "",
		HasPrivateKey:      h.EncryptedPK != "",
		HasPassphrase:      h.EncryptedPass != "",
		CredentialID:       h.CredentialID,
		CredentialName:     h.CredentialName,
		OSName:             h.OSName,
		OSVersion:          h.OSVersion,
		Remark:             h.Remark,
		HostKeyFingerprint: h.HostKeyFingerprint,
		PersistSession:     h.PersistSession,
		CreatedAt:          h.CreatedAt,
		UpdatedAt:          h.UpdatedAt,
	}
}

type OSTarget struct {
	ID        int64  `json:"id,omitempty"`
	OSName    string `json:"os_name"`
	OSVersion string `json:"os_version"`
}

type Command struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	IsShared    bool       `json:"is_shared"`
	Title       string     `json:"title"`
	Content     string     `json:"content"`
	Description string     `json:"description"`
	Targets     []OSTarget `json:"targets"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type Credential struct {
	ID                int64     `json:"-"`
	UserID            int64     `json:"-"`
	Name              string    `json:"name"`
	AuthType          string    `json:"auth_type"`
	EncryptedPassword string    `json:"-"`
	EncryptedPK       string    `json:"-"`
	EncryptedPass     string    `json:"-"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type CredentialResponse struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	AuthType      string    `json:"auth_type"`
	HasPassword   bool      `json:"has_password"`
	HasPrivateKey bool      `json:"has_private_key"`
	HasPassphrase bool      `json:"has_passphrase"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (c Credential) Public() CredentialResponse {
	return CredentialResponse{
		ID:            c.ID,
		Name:          c.Name,
		AuthType:      c.AuthType,
		HasPassword:   c.EncryptedPassword != "",
		HasPrivateKey: c.EncryptedPK != "",
		HasPassphrase: c.EncryptedPass != "",
		CreatedAt:     c.CreatedAt,
		UpdatedAt:     c.UpdatedAt,
	}
}

type SFTPBookmark struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"-"`
	HostID    int64     `json:"host_id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"created_at"`
}
