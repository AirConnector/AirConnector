import { api } from './client'

export interface VersionInfo {
  version: string
  commit: string
  build_time: string
}

export const adminApi = {
  async version() {
    const { data } = await api.get<VersionInfo>('/admin/version')
    return data
  },
  async backup() {
    const { data } = await api.get<Blob>('/admin/backup', { responseType: 'blob', timeout: 0 })
    return data
  },
}
