import { api } from './client'
import type { LoginResponse, AuthUser } from '@/types'

export const authApi = {
  async login(username: string, password: string) {
    const { data } = await api.post<LoginResponse>('/auth/login', { username, password })
    return data
  },
  async me() {
    const { data } = await api.get<AuthUser>('/auth/me')
    return data
  },
  async changePassword(currentPassword: string, newPassword: string) {
    const { data } = await api.post<{ message: string }>('/auth/change-password', {
      current_password: currentPassword,
      new_password: newPassword,
    })
    return data
  },
}
