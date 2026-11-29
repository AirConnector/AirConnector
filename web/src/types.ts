export type Role = 'admin' | 'user'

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
  os_name: string
  os_version: string
  remark: string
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
  os_name: string
  os_version: string
  remark: string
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

export type TransferDirection = 'upload' | 'download'
export type TransferStatus = 'queued' | 'uploading' | 'downloading' | 'done' | 'error' | 'canceled'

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
  file?: File
  controller?: AbortController
}
