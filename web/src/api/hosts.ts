import { api } from './client'
import type { Host, HostGroup, HostPayload, HostPingResult, OSInfo, SSHConfigImportHost, TmuxSession } from '@/types'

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
  async importSSHConfig(content: string) {
    const { data } = await api.post<{ hosts: SSHConfigImportHost[] }>('/hosts/import-ssh-config', { content })
    return data.hosts
  },
  async ping(hostIds: number[]) {
    const { data } = await api.post<HostPingResult[]>('/hosts/ping', { host_ids: hostIds }, { timeout: 15_000 })
    return data
  },
  async trustHostKey(id: number, fingerprint: string) {
    const { data } = await api.post<{ message: string; host: Host }>(`/hosts/${id}/trust-host-key`, { fingerprint })
    return data
  },
  async tmuxSessions(id: number) {
    const { data } = await api.get<TmuxSession[]>(`/hosts/${id}/tmux-sessions`, { timeout: 15_000 })
    return data
  },
  async deleteTmuxSession(id: number, name: string) {
    const { data } = await api.delete<{ message: string }>(`/hosts/${id}/tmux-sessions/${encodeURIComponent(name)}`)
    return data
  },
}
