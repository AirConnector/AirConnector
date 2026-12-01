import axios, { type AxiosError } from 'axios'

export const TOKEN_KEY = 'airconnector.token'
export const USER_KEY = 'airconnector.user'

// Registered by the auth store so a 401 response resets in-memory state too,
// not only localStorage (which would leave the store "authenticated").
let unauthorizedHandler: (() => void) | null = null

export function onUnauthorized(handler: (() => void) | null) {
  unauthorizedHandler = handler
}

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) || ''
}

export function setStoredToken(token: string) {
  if (token) localStorage.setItem(TOKEN_KEY, token)
  else localStorage.removeItem(TOKEN_KEY)
}

export const api = axios.create({
  baseURL: '/api',
  timeout: 30_000,
})

api.interceptors.request.use((config) => {
  const token = getToken()
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

api.interceptors.response.use(
  (response) => response,
  (error: AxiosError) => {
    const status = error.response?.status
    const isLogin = error.config?.url?.includes('/auth/login')
    if (status === 401 && !isLogin) {
      localStorage.removeItem(TOKEN_KEY)
      localStorage.removeItem(USER_KEY)
      unauthorizedHandler?.()
      if (window.location.pathname !== '/login') {
        const redirect = encodeURIComponent(window.location.pathname + window.location.search)
        window.location.assign(`/login?redirect=${redirect}`)
      }
    }
    return Promise.reject(error)
  },
)

export function apiError(error: unknown): string {
  if (axios.isAxiosError(error)) {
    if (error.code === 'ERR_CANCELED') return '传输已取消'
    const data = error.response?.data as { error?: string; message?: string } | undefined
    if (data?.error) return data.error
    if (data?.message) return data.message
    if (error.code === 'ECONNABORTED') return '请求超时，请稍后重试'
    if (!error.response) return '无法连接服务器，请检查网络'
    return `请求失败 (${error.response.status})`
  }
  if (error instanceof Error) return error.message
  return '发生未知错误'
}

export function isCanceled(error: unknown): boolean {
  return axios.isAxiosError(error) && error.code === 'ERR_CANCELED'
}

export interface AccessTicket {
  ticket: string
  uid: number
}

// fetchTicket exchanges the long-lived JWT for a single-use, 2-minute ticket.
// Browser APIs (WebSocket, <a download>) cannot set headers, and putting the
// JWT itself into a URL would leak the account session via logs/history.
export async function fetchAccessTicket(): Promise<AccessTicket> {
  const { data } = await api.post<AccessTicket>('/auth/ticket')
  if (!data?.ticket) throw new Error('获取一次性凭据失败')
  return data
}

export function sftpDownloadURL(hostId: number, path: string, ticket: AccessTicket): string {
  return `/api/sftp/${hostId}/download?path=${encodeURIComponent(path)}&uid=${ticket.uid}&ticket=${encodeURIComponent(ticket.ticket)}`
}

export function sftpTailURL(hostId: number, path: string, lines: number, ticket: AccessTicket): string {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${protocol}//${window.location.host}/api/ws/sftp/${hostId}/tail?path=${encodeURIComponent(path)}&lines=${lines}&uid=${ticket.uid}&ticket=${encodeURIComponent(ticket.ticket)}`
}

export function sshWebSocketURL(hostId: number, params: URLSearchParams, ticket: AccessTicket): string {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  params.set('uid', String(ticket.uid))
  params.set('ticket', ticket.ticket)
  return `${protocol}//${window.location.host}/api/ws/ssh/${hostId}?${params.toString()}`
}
