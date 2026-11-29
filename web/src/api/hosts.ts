import { api } from './client'
import type { Host, HostGroup, HostPayload, OSInfo } from '@/types'

export const hostsApi = {
  async list() {
    const { data } = await api.get<Host[]>('/hosts')
    return data
  },
  async groups() {
    const { data } = await api.get<HostGroup[]>('/hosts/groups')
    return data
  },
  async get(id: number) {
    const { data } = await api.get<Host>(`/hosts/${id}`)
    return data
  },
  async create(payload: HostPayload) {
    const { data } = await api.post<Host>('/hosts', payload)
    return data
  },
  async update(id: number, payload: HostPayload) {
    const { data } = await api.put<Host>(`/hosts/${id}`, payload)
    return data
  },
  async remove(id: number) {
    const { data } = await api.delete<{ message: string }>(`/hosts/${id}`)
    return data
  },
  async test(id: number) {
    const { data } = await api.post<{ ok: boolean; message: string; os_info: OSInfo | null }>(`/hosts/${id}/test`, null, {
      timeout: 25_000,
    })
    return data
  },
}
