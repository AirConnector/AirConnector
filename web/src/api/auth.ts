import { api } from './client'
import type { LoginResponse, AuthUser, AuthMode } from '@/types'

export const authApi = {
  async login(username: string, password: string) {
    const { data } = await api.post<LoginResponse>('/auth/login', { username, password })
    return data
  },
  async me() {
    const { data } = await api.get<AuthUser & { auth_mode?: AuthMode }>('/auth/me')
    return data
  },
  async mode() {
    const { data } = await api.get<{ mode: AuthMode }>('/auth/mode')
    return data.mode
  },
  async changePassword(currentPassword: string, newPassword: string) {
    const { data } = await api.post<{ message: string }>('/auth/change-password', {
      current_password: currentPassword,
      new_password: newPassword,
    })
    return data
  },
}
