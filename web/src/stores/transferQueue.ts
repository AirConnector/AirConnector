import { computed, markRaw, ref } from 'vue'
import { defineStore } from 'pinia'
import { api, apiError, isCanceled, sftpDownloadURL } from '@/api/client'
import type { Host, SFTPEntry, TransferTask } from '@/types'

export interface UploadItem {
  file: File
  relativePath: string
}

const MAX_CONCURRENT = 3
const ACTIVE = new Set(['uploading', 'downloading'])

function uid() {
  if (crypto.randomUUID) return crypto.randomUUID()
  return `${Date.now()}-${Math.random().toString(16).slice(2)}`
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
    return tasks.value.filter((task) => task.hostId === hostId)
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
    else await runDownload(task)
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

  function nativeDownload(hostId: number, path: string) {
    const link = document.createElement('a')
    link.href = sftpDownloadURL(hostId, path)
    link.style.display = 'none'
    document.body.appendChild(link)
    link.click()
    link.remove()
  }

  return {
    tasks,
    activeCount,
    refreshEpoch,
    tasksForHost,
    finishedCount,
    enqueueUploads,
    enqueueDownload,
    cancel,
    removeTask,
    clearFinished,
    nativeDownload,
  }
})
