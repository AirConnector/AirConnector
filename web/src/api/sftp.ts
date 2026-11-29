import { api } from './client'
import type { SFTPListResponse, SFTPReadResponse } from '@/types'

export const sftpApi = {
  async list(hostId: number, path: string, showHidden: boolean, sort = 'name', order = 'asc') {
    const { data } = await api.get<SFTPListResponse>(`/sftp/${hostId}/list`, {
      params: { path, show_hidden: showHidden, sort, order },
      timeout: 25_000,
    })
    return data
  },
  async mkdir(hostId: number, path: string) {
    const { data } = await api.post<{ message: string; path: string }>(`/sftp/${hostId}/mkdir`, { path })
    return data
  },
  async rename(hostId: number, oldPath: string, newPath: string) {
    const { data } = await api.post<{ message: string; path: string }>(`/sftp/${hostId}/rename`, {
      old_path: oldPath,
      new_path: newPath,
    })
    return data
  },
  async remove(hostId: number, path: string) {
    const { data } = await api.delete<{ message: string }>(`/sftp/${hostId}/remove`, { params: { path } })
    return data
  },
  async read(hostId: number, path: string) {
    const { data } = await api.get<SFTPReadResponse>(`/sftp/${hostId}/read`, {
      params: { path },
      timeout: 25_000,
    })
    return data
  },
  async write(hostId: number, path: string, content: string) {
    const { data } = await api.put<{ message: string; path: string; size: number }>(`/sftp/${hostId}/write`, {
      path,
      content,
    })
    return data
  },
}
