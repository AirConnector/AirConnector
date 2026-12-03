export type Role = 'admin' | 'user'

export type AuthMode = 'single' | 'multi'

export interface AuthUser {
  id: number
  username: string
  role: Role
  created_at?: string
}

export interface LoginResponse {
  token: string
  expires_at: string
  user: AuthUser
}

export interface Host {
  id: number
  name: string
  group_name: string
  host: string
  port: number
  username: string
  auth_type: 'password' | 'key'
  has_password: boolean
  has_private_key: boolean
  has_passphrase: boolean
  credential_id: number | null
  credential_name: string
  os_name: string
  os_version: string
  remark: string
  host_key_fingerprint: string
  persist_session: boolean
  created_at: string
  updated_at: string
}

export interface HostPayload {
  name: string
  group_name: string
  host: string
  port: number
  username: string
  auth_type: 'password' | 'key'
  password: string
  private_key: string
  passphrase: string
  credential_id: number | null
  os_name: string
  os_version: string
  remark: string
  persist_session: boolean
}

export interface HostGroup {
  name: string
  count: number
}

export interface OSTarget {
  id?: number
  os_name: string
  os_version: string
}

export interface CommandItem {
  id: number
  user_id: number
  is_shared: boolean
  title: string
  content: string
  description: string
  targets: OSTarget[]
  created_at: string
  updated_at: string
}

export interface CommandPayload {
  is_shared: boolean
  title: string
  content: string
  description: string
  targets: OSTarget[]
}

export interface SFTPEntry {
  name: string
  path: string
  size: number
  mode: string
  mod_time: string
  is_dir: boolean
  is_symlink: boolean
}

export interface SFTPListResponse {
  path: string
  entries: SFTPEntry[]
}

export interface SFTPReadResponse {
  path: string
  content: string
  size: number
  mode: string
}

export interface ManagedUser {
  id: number
  username: string
  role: Role
  disabled: boolean
  created_at: string
  updated_at: string
}

export interface OSInfo {
  os_name: string
  os_version: string
  pretty_name: string
}

export type TransferDirection = 'upload' | 'download' | 'archive' | 'server'
export type TransferStatus = 'queued' | 'uploading' | 'downloading' | 'transferring' | 'done' | 'error' | 'canceled'

export interface TransferTask {
  id: string
  hostId: number
  hostName: string
  name: string
  direction: TransferDirection
  status: TransferStatus
  loaded: number
  total: number
  error?: string
  relativePath?: string
  targetDir?: string
  remotePath?: string
  sourceHostId?: number
  destHostId?: number
  destHostName?: string
  destDir?: string
  file?: File
  controller?: AbortController
}

export interface Credential {
  id: number
  name: string
  auth_type: 'password' | 'key'
  has_password: boolean
  has_private_key: boolean
  has_passphrase: boolean
  created_at: string
  updated_at: string
}

export interface CredentialPayload {
  name: string
  auth_type: 'password' | 'key'
  password: string
  private_key: string
  passphrase: string
}

export interface GeneratedKeyResponse {
  credential: Credential
  public_key: string
}

export interface SSHConfigImportHost {
  name: string
  host: string
  port: number
  username: string
}

export interface HostPingResult {
  host_id: number
  online: boolean
  latency_ms: number
  error?: string
}

export interface ServerTransfer {
  id: string
  source_host_id: number
  dest_host_id: number
  source_path: string
  dest_dir: string
  status: 'running' | 'done' | 'error' | 'canceled'
  loaded_bytes: number
  total_bytes: number
  error?: string
  started_at: string
  finished_at?: string
}

export interface TerminalMetrics {
  load: [number, number, number] | number[]
  mem_used_mb: number
  mem_total_mb: number
  disk_percent: number
}


export interface SFTPBookmark {
  id: number
  host_id: number
  name: string
  path: string
  created_at: string
}

export interface RemoteSearchResult {
  path: string
  line: number
  preview: string
  is_dir: boolean
}

export interface RawFileResponse {
  blob: Blob
  contentType: string
}


export type TerminalLinkState = 'connecting' | 'connected' | 'reconnecting' | 'failed'
export type TerminalSSHState = 'connected' | 'reconnecting' | 'failed'

export interface TerminalLinkStatus {
  state: TerminalLinkState
  wsState: 'connecting' | 'connected' | 'reconnecting' | 'failed'
  sshState: TerminalSSHState
  attempt: number
  message: string
}

export type SessionBackendMode = 'tmux' | 'screen' | 'raw'

export interface TmuxSession {
  name: string
  created: number
  attached: boolean
}
