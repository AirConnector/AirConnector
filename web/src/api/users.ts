import { api } from './client'
import type { ManagedUser, Role } from '@/types'

export const usersApi = {
  async list() {
    const { data } = await api.get<ManagedUser[]>('/users')
    return data
  },
  async create(payload: { username: string; password: string; role: Role }) {
    const { data } = await api.post<{ id: number; message: string }>('/users', payload)
    return data
  },
  async update(id: number, payload: { role?: Role; disabled?: boolean }) {
    const { data } = await api.put<{ message: string }>(`/users/${id}`, payload)
    return data
  },
  async resetPassword(id: number, password: string) {
    const { data } = await api.post<{ message: string }>(`/users/${id}/password`, { new_password: password })
    return data
  },
  async remove(id: number) {
    const { data } = await api.delete<{ message: string }>(`/users/${id}`)
    return data
  },
}
