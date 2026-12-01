import { api } from './client'
import type { RemoteSearchResult, SFTPBookmark, SFTPListResponse, SFTPReadResponse, ServerTransfer } from '@/types'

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
  async archiveDownload(hostId: number, baseDir: string, paths: string[]) {
    const { data } = await api.post<Blob>(`/sftp/${hostId}/archive-download`, {
      base_dir: baseDir,
      paths,
    }, { responseType: 'blob', timeout: 0 })
    return data
  },
  async extract(hostId: number, path: string, targetDir?: string) {
    const { data } = await api.post<{ message: string; target_dir: string; output?: string }>(`/sftp/${hostId}/extract`, {
      path,
      target_dir: targetDir || '',
    }, { timeout: 5 * 60_000 })
    return data
  },
  async chmod(hostId: number, path: string, mode: string, recursive: boolean) {
    const { data } = await api.post<{ message: string; path: string; mode: string; recursive: boolean }>(
      `/sftp/${hostId}/chmod`,
      { path, mode, recursive },
      { timeout: 2 * 60_000 },
    )
    return data
  },
  async startTransfer(payload: { src_host_id: number; src_path: string; dst_host_id: number; dst_dir: string }) {
    const { data } = await api.post<{ task_id: string; task: ServerTransfer }>('/sftp/transfer', payload)
    return data
  },
  async getTransfer(taskId: string) {
    const { data } = await api.get<ServerTransfer>(`/sftp/transfer/${taskId}`)
    return data
  },
  async cancelTransfer(taskId: string) {
    const { data } = await api.post<ServerTransfer>(`/sftp/transfer/${taskId}/cancel`)
    return data
  },
  async bookmarks(hostId: number) {
    const { data } = await api.get<SFTPBookmark[]>(`/sftp/${hostId}/bookmarks`)
    return data
  },
  async createBookmark(hostId: number, name: string, path: string) {
    const { data } = await api.post<SFTPBookmark>(`/sftp/${hostId}/bookmarks`, { name, path })
    return data
  },
  async deleteBookmark(hostId: number, bookmarkId: number) {
    const { data } = await api.delete<{ message: string }>(`/sftp/${hostId}/bookmarks/${bookmarkId}`)
    return data
  },
  async search(hostId: number, payload: { base_dir: string; query: string; mode: 'filename' | 'content'; max_results: number }) {
    const { data } = await api.post<RemoteSearchResult[]>(`/sftp/${hostId}/search`, payload, { timeout: 15_000 })
    return data
  },
  async raw(hostId: number, path: string) {
    const response = await api.get<Blob>(`/sftp/${hostId}/raw`, {
      params: { path },
      responseType: 'blob',
      timeout: 30_000,
    })
    return {
      blob: response.data,
      contentType: String(response.headers['content-type'] || 'application/octet-stream'),
    }
  },
}
