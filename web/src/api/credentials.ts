import { api } from './client'
import type { Credential, CredentialPayload, GeneratedKeyResponse } from '@/types'

export const credentialsApi = {
  async list() {
    const { data } = await api.get<Credential[]>('/credentials')
    return data
  },
  async create(payload: CredentialPayload) {
    const { data } = await api.post<Credential>('/credentials', payload)
    return data
  },
  async update(id: number, payload: CredentialPayload) {
    const { data } = await api.put<Credential>(`/credentials/${id}`, payload)
    return data
  },
  async remove(id: number) {
    const { data } = await api.delete<{ message: string }>(`/credentials/${id}`)
    return data
  },
  async generateKey(name: string, passphrase = '') {
    const { data } = await api.post<GeneratedKeyResponse>('/credentials/generate-key', { name, passphrase })
    return data
  },
  async publicKey(id: number) {
    const { data } = await api.get<{ public_key: string }>(`/credentials/${id}/public-key`)
    return data.public_key
  },
  async deployKey(
    hostId: number,
    payload: { credential_id?: number | null; switch_host: boolean; credential_name?: string },
  ) {
    const { data } = await api.post<{
      message: string
      credential: Credential
      public_key: string
      switched_host: boolean
    }>(`/hosts/${hostId}/deploy-key`, payload, { timeout: 40_000 })
    return data
  },
}
