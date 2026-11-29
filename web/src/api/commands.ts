import { api } from './client'
import type { CommandItem, CommandPayload } from '@/types'

export type CommandScope = 'personal' | 'shared'

export const commandsApi = {
  async list(scope: CommandScope) {
    const { data } = await api.get<CommandItem[]>('/commands', { params: { scope } })
    return data
  },
  async match(scope: CommandScope, osName: string, osVersion: string) {
    const { data } = await api.get<CommandItem[]>('/commands/match', {
      params: {
        scope,
        os_name: osName || undefined,
        os_version: osVersion || undefined,
      },
    })
    return data
  },
  async create(payload: CommandPayload) {
    const { data } = await api.post<CommandItem>('/commands', payload)
    return data
  },
  async update(id: number, payload: CommandPayload) {
    const { data } = await api.put<CommandItem>(`/commands/${id}`, payload)
    return data
  },
  async remove(id: number) {
    const { data } = await api.delete<{ message: string }>(`/commands/${id}`)
    return data
  },
}
