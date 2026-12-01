import { computed, markRaw, ref } from 'vue'
import { defineStore } from 'pinia'
import { api, apiError, fetchAccessTicket, isCanceled, sftpDownloadURL } from '@/api/client'
import { sftpApi } from '@/api/sftp'
import type { Host, SFTPEntry, TransferTask } from '@/types'

export interface UploadItem {
  file: File
  relativePath: string
}

const MAX_CONCURRENT = 3
const ACTIVE = new Set(['uploading', 'downloading', 'transferring'])

function uid() {
  if (crypto.randomUUID) return crypto.randomUUID()
  return `${Date.now()}-${Math.random().toString(16).slice(2)}`
}

// Strips path separators and control characters from a server-provided
// filename before it reaches <a download> or the task list.
function sanitizeDownloadFilename(raw?: string): string {
  if (!raw) return ''
  return raw
    .split(/[\\/]/)
    .pop()!
    .replace(/[\x00-\x1f\x7f]/g, '')
    .replace(/^[.]+$/, '')
    .trim()
}

function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 30_000)
}

export const useTransferStore = defineStore('transfers', () => {
  const tasks = ref<TransferTask[]>([])
  const refreshEpoch = ref(0)
  let pumping = false

  const activeCount = computed(() => tasks.value.filter((task) => ACTIVE.has(task.status)).length)

  function tasksForHost(hostId: number) {
    return tasks.value.filter((task) => task.hostId === hostId || task.destHostId === hostId)
  }

  function finishedCount(hostId?: number) {
    return tasks.value.filter(
      (task) => (!hostId || task.hostId === hostId) && ['done', 'error', 'canceled'].includes(task.status),
    ).length
  }

  async function pump() {
    if (pumping) return
    pumping = true
    try {
      for (;;) {
        if (tasks.value.filter((task) => ACTIVE.has(task.status)).length >= MAX_CONCURRENT) break
        const next = tasks.value.find((task) => task.status === 'queued')
        if (!next) break
        void run(next)
      }
    } finally {
      pumping = false
    }
  }

  async function run(task: TransferTask) {
    if (task.direction === 'upload') await runUpload(task)
    else if (task.direction === 'download') await runDownload(task)
    void pump()
  }

  async function runUpload(task: TransferTask) {
    if (!task.file) {
      task.status = 'error'
      task.error = '上传文件已丢失，请重新选择'
      return
    }
    const controller = markRaw(new AbortController())
    task.controller = controller
    task.status = 'uploading'
    task.loaded = 0
    task.total = task.file.size

    const form = new FormData()
    form.append('target_dir', task.targetDir || '.')
    form.append('relative_path', task.relativePath || task.file.name)
    form.append('file', task.file, task.file.name)

    try {
      await api.post(`/sftp/${task.hostId}/upload`, form, {
        timeout: 0,
        signal: controller.signal,
        onUploadProgress: (event) => {
          task.loaded = event.loaded
          if (event.total) task.total = event.total
        },
      })
      const finalSize = task.file.size
      task.total = finalSize
      task.loaded = finalSize
      task.status = 'done'
      refreshEpoch.value++
    } catch (error) {
      if (isCanceled(error) || controller.signal.aborted) {
        task.status = 'canceled'
      } else {
        task.status = 'error'
        task.error = apiError(error)
      }
    } finally {
      task.controller = undefined
      task.file = undefined
    }
  }

  async function runDownload(task: TransferTask) {
    const controller = markRaw(new AbortController())
    task.controller = controller
    task.status = 'downloading'
    task.loaded = 0

    try {
      const response = await api.get(`/sftp/${task.hostId}/download`, {
        params: { path: task.remotePath },
        responseType: 'blob',
        timeout: 0,
        signal: controller.signal,
        onDownloadProgress: (event) => {
          task.loaded = event.loaded
          if (event.total) task.total = event.total
        },
      })
      const blob = response.data as Blob
      task.loaded = blob.size || task.total
      task.total = blob.size || task.total
      task.status = 'done'
      saveBlob(blob, task.name)
    } catch (error) {
      if (isCanceled(error) || controller.signal.aborted) {
        task.status = 'canceled'
      } else {
        task.status = 'error'
        task.error = apiError(error)
      }
    } finally {
      task.controller = undefined
    }
  }

  function enqueueUploads(host: Host, targetDir: string, items: UploadItem[]) {
    const created = items.map<TransferTask>((item) => ({
      id: uid(),
      hostId: host.id,
      hostName: host.name,
      name: item.relativePath || item.file.name,
      direction: 'upload',
      status: 'queued',
      loaded: 0,
      total: item.file.size,
      relativePath: item.relativePath || item.file.name,
      targetDir,
      file: markRaw(item.file),
    }))
    tasks.value.push(...created)
    void pump()
    return created
  }

  function enqueueDownload(host: Host, entry: SFTPEntry) {
    const task: TransferTask = {
      id: uid(),
      hostId: host.id,
      hostName: host.name,
      name: entry.name,
      direction: 'download',
      status: 'queued',
      loaded: 0,
      total: entry.size,
      remotePath: entry.path,
    }
    tasks.value.push(task)
    void pump()
    return task
  }

  function cancel(id: string) {
    const task = tasks.value.find((item) => item.id === id)
    if (!task) return
    if (task.status === 'queued') {
      task.status = 'canceled'
      return
    }
    if (task.direction === 'server' && task.status === 'transferring') {
      void cancelServerTask(task)
      return
    }
    if (ACTIVE.has(task.status)) {
      task.controller?.abort()
    }
  }

  function removeTask(id: string) {
    const task = tasks.value.find((item) => item.id === id)
    if (!task) return
    if (ACTIVE.has(task.status)) task.controller?.abort()
    tasks.value = tasks.value.filter((item) => item.id !== id)
  }

  function clearFinished(hostId?: number) {
    tasks.value = tasks.value.filter(
      (task) =>
        (hostId && task.hostId !== hostId) ||
        ACTIVE.has(task.status) ||
        task.status === 'queued',
    )
  }

  async function enqueueArchiveDownload(host: Host, baseDir: string, names: string[]) {
    let task: TransferTask = {
      id: uid(),
      hostId: host.id,
      hostName: host.name,
      name: `archive-${new Date().toISOString().slice(0, 10)}.tar.gz`,
      direction: 'archive',
      status: 'downloading',
      loaded: 0,
      total: 0,
      targetDir: baseDir,
    }
    tasks.value.push(task)
    task = tasks.value[tasks.value.length - 1]
    const controller = markRaw(new AbortController())
    task.controller = controller
    try {
      const response = await api.post(`/sftp/${host.id}/archive-download`, {
        base_dir: baseDir,
        paths: names,
      }, {
        responseType: 'blob',
        timeout: 0,
        signal: controller.signal,
        onDownloadProgress: (event) => {
          task.loaded = event.loaded
          if (event.total) task.total = event.total
        },
      })
      const blob = response.data as Blob
      const disposition = String(response.headers['content-disposition'] || '')
      const match = /filename="([^"]+)"/.exec(disposition)
      const filename = sanitizeDownloadFilename(match?.[1]) || task.name
      task.name = filename
      task.total = blob.size || task.loaded
      task.loaded = task.total
      task.status = 'done'
      saveBlob(blob, filename)
    } catch (error) {
      if (isCanceled(error) || controller.signal.aborted) task.status = 'canceled'
      else {
        task.status = 'error'
        task.error = apiError(error)
      }
    } finally {
      task.controller = undefined
    }
    return task
  }

  async function enqueueServerTransfer(srcHost: Host, dstHost: Host, srcPath: string, dstDir: string) {
    const result = await sftpApi.startTransfer({
      src_host_id: srcHost.id,
      src_path: srcPath,
      dst_host_id: dstHost.id,
      dst_dir: dstDir,
    })
    const name = srcPath.split('/').filter(Boolean).pop() || srcPath
    let task: TransferTask = {
      id: result.task_id,
      hostId: srcHost.id,
      hostName: srcHost.name,
      destHostId: dstHost.id,
      destHostName: dstHost.name,
      name,
      direction: 'server',
      status: 'transferring',
      loaded: result.task.loaded_bytes || 0,
      total: result.task.total_bytes || 0,
      remotePath: srcPath,
      destDir: dstDir,
    }
    tasks.value.push(task)
    task = tasks.value[tasks.value.length - 1]
    void pollServerTask(task.id)
    return task
  }

  async function pollServerTask(taskId: string) {
    const task = tasks.value.find((item) => item.id === taskId)
    if (!task) return
    await new Promise((resolve) => window.setTimeout(resolve, 900))
    if (!tasks.value.some((item) => item.id === taskId)) return
    try {
      const info = await sftpApi.getTransfer(taskId)
      task.loaded = info.loaded_bytes
      task.total = info.total_bytes
      task.error = info.error
      if (info.status === 'running') {
        task.status = 'transferring'
        void pollServerTask(taskId)
        return
      }
      if (info.status === 'done') {
        task.status = 'done'
        task.loaded = info.total_bytes
        refreshEpoch.value++
      } else if (info.status === 'canceled') {
        task.status = 'canceled'
      } else {
        task.status = 'error'
      }
    } catch (error) {
      task.status = 'error'
      task.error = apiError(error)
    }
  }

  async function cancelServerTask(task: TransferTask) {
    try {
      const info = await sftpApi.cancelTransfer(task.id)
      task.loaded = info.loaded_bytes
      task.total = info.total_bytes
      task.status = info.status === 'canceled' ? 'canceled' : 'transferring'
    } catch (error) {
      task.error = apiError(error)
    }
  }

  async function nativeDownload(hostId: number, path: string) {
    try {
      const ticket = await fetchAccessTicket()
      const link = document.createElement('a')
      link.href = sftpDownloadURL(hostId, path, ticket)
      link.style.display = 'none'
      document.body.appendChild(link)
      link.click()
      link.remove()
    } catch (error) {
      // eslint-disable-next-line no-console
      console.warn('native download ticket failed', error)
    }
  }

  return {
    tasks,
    activeCount,
    refreshEpoch,
    tasksForHost,
    finishedCount,
    enqueueUploads,
    enqueueDownload,
    enqueueArchiveDownload,
    enqueueServerTransfer,
    cancel,
    removeTask,
    clearFinished,
    nativeDownload,
  }
})
