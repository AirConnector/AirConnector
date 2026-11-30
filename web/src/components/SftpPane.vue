<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  ArrowUp,
  Box,
  Close,
  Delete,
  Document,
  Download,
  Edit,
  Files,
  Folder,
  FolderAdd,
  FolderOpened,
  Link,
  Lock,
  Monitor,
  MoreFilled,
  Picture,
  Refresh,
  Right,
  Tickets,
  Upload,
  UploadFilled,
} from '@element-plus/icons-vue'
import { sftpApi } from '@/api/sftp'
import { apiError } from '@/api/client'
import { useTransferStore, type UploadItem } from '@/stores/transferQueue'
import { formatBytes, formatDate } from '@/utils/format'
import FileEditorModal from '@/components/FileEditorModal.vue'
import TransferDrawer from '@/components/TransferDrawer.vue'
import ChmodDialog from '@/components/ChmodDialog.vue'
import CrossTransferDialog from '@/components/CrossTransferDialog.vue'
import type { Host, SFTPEntry } from '@/types'

const props = defineProps<{
  host: Host
  visible: boolean
}>()
const emit = defineEmits<{
  'open-terminal': [path: string]
}>()

interface FSEntry {
  isFile: boolean
  isDirectory: boolean
  name: string
  file: (success: (file: File) => void, failure?: (error: DOMException) => void) => void
  createReader: () => FSReader
}
interface FSReader {
  readEntries: (success: (entries: FSEntry[]) => void, failure?: (error: DOMException) => void) => void
}

const transfer = useTransferStore()
const fileInput = ref<HTMLInputElement>()
const folderInput = ref<HTMLInputElement>()
const pathInput = ref('')
const editingPath = ref(false)
const currentPath = ref('')
const entries = ref<SFTPEntry[]>([])
const loading = ref(false)
const loaded = ref(false)
const errorMessage = ref('')
const showHidden = ref(localStorage.getItem('airconnector.sftp.hidden') === '1')
const sortBy = ref<'name' | 'size' | 'mod_time'>('name')
const sortOrder = ref<'asc' | 'desc'>('asc')
const dragActive = ref(false)
const preparingUpload = ref(false)
const transferOpen = ref(false)
const editorOpen = ref(false)
const editingEntry = ref<SFTPEntry | null>(null)
const tableRef = ref()
const selectedRows = ref<SFTPEntry[]>([])
const chmodOpen = ref(false)
const chmodEntry = ref<SFTPEntry | null>(null)
const crossOpen = ref(false)
const crossEntry = ref<SFTPEntry | null>(null)
const contextMenu = ref({
  visible: false,
  x: 0,
  y: 0,
  path: '',
  entry: null as SFTPEntry | null,
})
let dragDepth = 0
let requestSequence = 0
let refreshTimer = 0

const breadcrumbs = computed(() => {
  if (!currentPath.value) return [{ label: '/', path: '/' }]
  const segments = currentPath.value.split('/').filter(Boolean)
  const items = [{ label: '/', path: '/' }]
  let accumulated = ''
  for (const segment of segments) {
    accumulated += `/${segment}`
    items.push({ label: segment, path: accumulated })
  }
  return items
})

const activeTransfers = computed(
  () => transfer.tasksForHost(props.host.id).filter((task) => ['queued', 'uploading', 'downloading', 'transferring'].includes(task.status)).length,
)
const totalTransfers = computed(() => transfer.tasksForHost(props.host.id).length)
const canGoUp = computed(() => Boolean(currentPath.value) && currentPath.value !== '/')

const tableSort = computed(() => {
  return sortOrder.value === 'asc' ? ('ascending' as const) : ('descending' as const)
})

watch(
  () => props.visible,
  (visible) => {
    if (visible && !loaded.value) {
      void load('')
    }
  },
  { immediate: true },
)

watch(showHidden, (value) => {
  localStorage.setItem('airconnector.sftp.hidden', value ? '1' : '0')
  if (loaded.value) void load(currentPath.value)
})

watch(
  () => props.host.id,
  () => {
    loaded.value = false
    entries.value = []
    currentPath.value = ''
    if (props.visible) void load('')
  },
)

watch(
  () => transfer.refreshEpoch,
  () => {
    if (!props.visible) return
    window.clearTimeout(refreshTimer)
    refreshTimer = window.setTimeout(() => {
      if (loaded.value) void load(currentPath.value, true)
    }, 300)
  },
)

async function load(target = currentPath.value, quiet = false) {
  const sequence = ++requestSequence
  if (!quiet) loading.value = true
  errorMessage.value = ''
  try {
    const response = await sftpApi.list(
      props.host.id,
      target || '.',
      showHidden.value,
      sortBy.value,
      sortOrder.value,
    )
    if (sequence !== requestSequence) return
    entries.value = response.entries
    currentPath.value = response.path
    pathInput.value = response.path
    loaded.value = true
  } catch (error) {
    if (sequence === requestSequence) {
      errorMessage.value = apiError(error)
      if (!loaded.value) entries.value = []
    }
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}

function navigate(target: string) {
  if (!target) return
  editingPath.value = false
  closeContextMenu()
  void load(target)
}

function submitPath() {
  const value = pathInput.value.trim()
  if (!value) {
    pathInput.value = currentPath.value
    editingPath.value = false
    return
  }
  navigate(value)
}

function goUp() {
  if (!canGoUp.value) return
  const parent = currentPath.value.slice(0, currentPath.value.lastIndexOf('/')) || '/'
  navigate(parent)
}

function onSortChange({ prop, order }: { prop: string; order: 'ascending' | 'descending' | null }) {
  sortBy.value = prop === 'size' ? 'size' : prop === 'mod_time' ? 'mod_time' : 'name'
  sortOrder.value = order === 'descending' ? 'desc' : 'asc'
  void load(currentPath.value)
}

function onRowDoubleClick(entry: SFTPEntry) {
  if (entry.is_dir) navigate(entry.path)
}

function onNameClick(entry: SFTPEntry) {
  if (entry.is_dir) navigate(entry.path)
  else if (entry.is_symlink) {
    void load(entry.path).then(() => {
      if (!errorMessage.value) return
    })
  }
}

function fileIcon(entry: SFTPEntry) {
  if (entry.is_dir) return Folder
  if (entry.is_symlink) return Link
  const ext = entry.name.split('.').pop()?.toLowerCase() || ''
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico'].includes(ext)) return Picture
  if (['conf', 'ini', 'yaml', 'yml', 'toml', 'env', 'json'].includes(ext)) return Tickets
  if (['sh', 'py', 'go', 'js', 'ts', 'css', 'html', 'xml', 'sql', 'rs', 'java', 'c', 'cpp'].includes(ext)) return Document
  return Document
}

function fileTone(entry: SFTPEntry) {
  if (entry.is_dir) return 'folder'
  if (entry.is_symlink) return 'link'
  const ext = entry.name.split('.').pop()?.toLowerCase() || ''
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico'].includes(ext)) return 'image'
  if (['conf', 'ini', 'yaml', 'yml', 'toml', 'env', 'json'].includes(ext)) return 'config'
  if (['sh', 'py', 'go', 'js', 'ts', 'css', 'html', 'xml', 'sql'].includes(ext)) return 'code'
  return 'file'
}

function joinRemote(base: string, name: string): string {
  if (name.startsWith('/')) return name
  return `${base.replace(/\/+$/, '')}/${name.replace(/^\/+/, '')}`
}

function openEditor(entry: SFTPEntry) {
  if (entry.is_dir) return
  if (entry.size > 5 * 1024 * 1024) {
    ElMessage.warning('文件超过 5 MB，无法在线编辑，请下载后修改。')
    return
  }
  editingEntry.value = entry
  editorOpen.value = true
}

async function download(entry: SFTPEntry) {
  if (entry.is_dir) {
    ElMessage.info('暂不支持直接下载目录，请进入目录选择文件。')
    return
  }
  if (entry.size >= 500 * 1024 * 1024) {
    try {
      await ElMessageBox.confirm(
        `该文件大小为 ${formatBytes(entry.size)}。为避免浏览器内存占用过高，将通过浏览器原生下载通道直接获取。`,
        '使用原生下载',
        {
          type: 'info',
          confirmButtonText: '开始下载',
          cancelButtonText: '取消',
        },
      )
      transfer.nativeDownload(props.host.id, entry.path)
      return
    } catch {
      return
    }
  }
  transfer.enqueueDownload(props.host, entry)
  transferOpen.value = true
}

async function createFolder() {
  if (!loaded.value) return
  try {
    const { value } = await ElMessageBox.prompt('输入新目录名称', '新建文件夹', {
      confirmButtonText: '创建',
      cancelButtonText: '取消',
      inputPlaceholder: '例如 releases',
      inputValidator: (input) => {
        if (!input?.trim()) return '目录名称不能为空'
        if (input.includes('/')) return '这里只能输入单级目录名称'
        if (input === '.' || input === '..') return '目录名称不合法'
        return true
      },
    })
    const target = joinRemote(currentPath.value, value.trim())
    await sftpApi.mkdir(props.host.id, target)
    ElMessage.success('文件夹已创建')
    await load(currentPath.value)
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

async function renameEntry(entry: SFTPEntry) {
  try {
    const { value } = await ElMessageBox.prompt('输入新名称；填写完整路径可同时移动文件。', '重命名 / 移动', {
      confirmButtonText: '确认',
      cancelButtonText: '取消',
      inputValue: entry.name,
      inputValidator: (input) => {
        if (!input?.trim()) return '名称不能为空'
        if (input.includes('\u0000')) return '名称不合法'
        return true
      },
    })
    const name = value.trim()
    const target = name.startsWith('/') ? name : joinRemote(currentPath.value, name)
    if (target === entry.path) return
    await sftpApi.rename(props.host.id, entry.path, target)
    ElMessage.success('已完成重命名')
    await load(currentPath.value)
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

async function removeEntry(entry: SFTPEntry) {
  try {
    await ElMessageBox.confirm(
      entry.is_dir
        ? `将递归删除目录「${entry.name}」及其中的所有内容。此操作不可撤销。`
        : `确认删除文件「${entry.name}」？此操作不可撤销。`,
      entry.is_dir ? '删除目录' : '删除文件',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消',
        confirmButtonClass: 'el-button--danger',
      },
    )
    await sftpApi.remove(props.host.id, entry.path)
    ElMessage.success('已删除')
    await load(currentPath.value)
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

function handleMore(command: string, entry: SFTPEntry) {
  if (command === 'rename') void renameEntry(entry)
  if (command === 'delete') void removeEntry(entry)
  if (command === 'native-download') {
    transfer.nativeDownload(props.host.id, entry.path)
  }
  if (command === 'extract') void extractEntry(entry)
  if (command === 'chmod') openChmod(entry)
  if (command === 'cross-transfer') openCrossTransfer(entry)
  if (command === 'terminal') emit('open-terminal', currentPath.value)
  if (command === 'archive-selected') void archiveSelected()
}

function onSelectionChange(rows: SFTPEntry[]) {
  selectedRows.value = rows
  closeContextMenu()
}

function isArchiveFile(entry: SFTPEntry) {
  const name = entry.name.toLowerCase()
  return name.endsWith('.tar.gz') || name.endsWith('.tgz') || name.endsWith('.tar') || name.endsWith('.zip')
}

async function archiveSelected() {
  if (!selectedRows.value.length) return
  transferOpen.value = true
  const names = selectedRows.value.map((entry) => entry.name)
  ElMessage.info(`正在打包 ${names.length} 个项目…`)
  void transfer.enqueueArchiveDownload(props.host, currentPath.value, names)
  tableRef.value?.clearSelection()
}

async function extractEntry(entry: SFTPEntry) {
  try {
    const { value } = await ElMessageBox.prompt('解压到指定目录（必须是绝对路径）', '在线解压', {
      confirmButtonText: '开始解压',
      cancelButtonText: '取消',
      inputValue: currentPath.value,
      inputValidator: (input) => {
        if (!input?.trim()) return '目标目录不能为空'
        if (!input.trim().startsWith('/')) return '目标目录必须是绝对路径'
        return true
      },
    })
    const result = await sftpApi.extract(props.host.id, entry.path, value.trim())
    ElMessage.success(`${result.message}：${result.target_dir}`)
    await load(currentPath.value)
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

function openChmod(entry: SFTPEntry) {
  chmodEntry.value = entry
  chmodOpen.value = true
}

function openCrossTransfer(entry: SFTPEntry) {
  crossEntry.value = entry
  crossOpen.value = true
}

function onChmodSaved() {
  void load(currentPath.value, true)
}

function onCrossTransferStarted() {
  transferOpen.value = true
}

function onRowContextMenu(row: SFTPEntry, _column: unknown, event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()
  openContextMenu(event, row.is_dir ? row.path : currentPath.value, row)
}

function onBlankContextMenu(event: MouseEvent) {
  openContextMenu(event, currentPath.value, null)
}

function openContextMenu(event: MouseEvent, targetPath: string, entry: SFTPEntry | null) {
  const width = 214
  const height = entry ? 142 : 44
  contextMenu.value = {
    visible: true,
    x: Math.max(8, Math.min(event.clientX, window.innerWidth - width - 8)),
    y: Math.max(8, Math.min(event.clientY, window.innerHeight - height - 8)),
    path: targetPath,
    entry,
  }
}

function closeContextMenu() {
  contextMenu.value.visible = false
}

function openTerminalHere() {
  if (!contextMenu.value.path) return
  emit('open-terminal', contextMenu.value.path)
  closeContextMenu()
}

function openContextChmod() {
  const entry = contextMenu.value.entry
  closeContextMenu()
  if (entry) openChmod(entry)
}

function openContextExtract() {
  const entry = contextMenu.value.entry
  closeContextMenu()
  if (entry) void extractEntry(entry)
}

function openContextTransfer() {
  const entry = contextMenu.value.entry
  closeContextMenu()
  if (entry) openCrossTransfer(entry)
}


function enqueueUploads(items: UploadItem[]) {
  if (!items.length) {
    ElMessage.warning('没有可上传的文件')
    return
  }
  if (!loaded.value) {
    ElMessage.warning('请先等待目录加载完成')
    return
  }
  transfer.enqueueUploads(props.host, currentPath.value, items)
  transferOpen.value = true
  ElMessage.success(`已加入 ${items.length} 个上传任务`)
}

function onFilePicked(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  enqueueUploads(
    files.map((file) => ({
      file,
      relativePath: (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name,
    })),
  )
  input.value = ''
}

function onFolderPicked(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  enqueueUploads(
    files.map((file) => ({
      file,
      relativePath: (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name,
    })),
  )
  input.value = ''
}

function entryFromItem(item: DataTransferItem): FSEntry | null {
  const candidate = item as unknown as { webkitGetAsEntry?: () => FSEntry | null }
  return candidate.webkitGetAsEntry?.() || null
}

function readFileEntry(entry: FSEntry): Promise<File> {
  return new Promise((resolve, reject) => {
    entry.file(resolve, (error) => reject(error))
  })
}

function readDirectory(reader: FSReader): Promise<FSEntry[]> {
  return new Promise((resolve, reject) => {
    reader.readEntries(resolve, (error) => reject(error))
  })
}

async function walkEntry(entry: FSEntry, relativePath: string, output: UploadItem[]) {
  if (entry.isFile) {
    const file = await readFileEntry(entry)
    output.push({ file, relativePath })
    return
  }
  if (!entry.isDirectory) return
  const reader = entry.createReader()
  for (;;) {
    // readEntries returns at most 100 entries and must be called until empty.
    const batch = await readDirectory(reader)
    if (!batch.length) break
    for (const child of batch) {
      await walkEntry(child, `${relativePath}/${child.name}`, output)
    }
  }
}

function onDragEnter(event: DragEvent) {
  if (!event.dataTransfer?.types.includes('Files')) return
  event.preventDefault()
  dragDepth++
  dragActive.value = true
}

function onDragOver(event: DragEvent) {
  if (!event.dataTransfer?.types.includes('Files')) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy'
}

function onDragLeave(event: DragEvent) {
  event.preventDefault()
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) dragActive.value = false
}

async function onDrop(event: DragEvent) {
  event.preventDefault()
  dragDepth = 0
  dragActive.value = false
  const data = event.dataTransfer
  if (!data) return

  const rawEntries = Array.from(data.items || [])
    .map(entryFromItem)
    .filter((entry): entry is FSEntry => Boolean(entry))

  preparingUpload.value = true
  try {
    if (rawEntries.length) {
      const output: UploadItem[] = []
      for (const entry of rawEntries) {
        await walkEntry(entry, entry.name, output)
      }
      enqueueUploads(output)
    } else {
      enqueueUploads(
        Array.from(data.files || []).map((file) => ({
          file,
          relativePath: (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name,
        })),
      )
    }
  } catch (error) {
    ElMessage.error(`读取拖拽内容失败：${error instanceof Error ? error.message : '未知错误'}`)
  } finally {
    preparingUpload.value = false
  }
}

function triggerUpload() {
  fileInput.value?.click()
}

function triggerFolderUpload() {
  folderInput.value?.click()
}

function refresh() {
  if (!loaded.value) {
    void load('')
    return
  }
  if (props.visible || !loading.value) void load(currentPath.value)
}

function onEditorSaved() {
  void load(currentPath.value, true)
}

defineExpose({ refresh })

onBeforeUnmount(() => {
  window.clearTimeout(refreshTimer)
  closeContextMenu()
})
</script>

<template>
  <section
    class="sftp-shell"
    @dragenter="onDragEnter"
    @dragover="onDragOver"
    @dragleave="onDragLeave"
    @drop="onDrop"
  >
    <header class="sftp-header">
      <div class="path-row">
        <button type="button" class="path-tool" :disabled="!canGoUp" title="上一级目录" @click="goUp">
          <el-icon><ArrowUp /></el-icon>
        </button>
        <button type="button" class="path-tool" title="刷新目录" @click="refresh">
          <el-icon><Refresh /></el-icon>
        </button>
        <div class="path-divider" />

        <div v-if="!editingPath" class="breadcrumbs">
          <template v-for="(crumb, index) in breadcrumbs" :key="crumb.path">
            <button type="button" class="crumb" :class="{ current: index === breadcrumbs.length - 1 }" @click="navigate(crumb.path)">
              <el-icon v-if="index === 0"><FolderOpened /></el-icon>
              {{ crumb.label }}
            </button>
            <span v-if="index < breadcrumbs.length - 1" class="crumb-sep">/</span>
          </template>
          <button type="button" class="edit-path" title="输入路径跳转" @click="editingPath = true; pathInput = currentPath">
            <el-icon><Edit /></el-icon>
          </button>
        </div>
        <div v-else class="path-edit">
          <el-input
            v-model="pathInput"
            size="small"
            autofocus
            placeholder="/var/log"
            @keyup.enter="submitPath"
            @keyup.esc="editingPath = false; pathInput = currentPath"
          />
          <el-button size="small" type="primary" @click="submitPath">跳转</el-button>
          <el-button size="small" @click="editingPath = false; pathInput = currentPath">取消</el-button>
        </div>

        <span class="path-meta mono">{{ entries.length }} items</span>
      </div>

      <div class="action-row">
        <div class="location-copy">
          <span class="location-label">CURRENT DIRECTORY</span>
          <code :title="currentPath">{{ currentPath || '/' }}</code>
        </div>
        <div class="action-group">
          <label class="hidden-toggle">
            <el-switch v-model="showHidden" size="small" />
            <span>隐藏文件</span>
          </label>
          <span class="action-divider" />
          <el-button size="small" :icon="FolderAdd" :disabled="!loaded" @click="createFolder">新建文件夹</el-button>
          <el-button size="small" :icon="Box" :disabled="!loaded || !selectedRows.length" @click="archiveSelected">
            打包下载{{ selectedRows.length ? ` (${selectedRows.length})` : '' }}
          </el-button>
          <el-button size="small" :icon="Upload" :disabled="!loaded || preparingUpload" @click="triggerUpload">上传文件</el-button>
          <el-button
            size="small"
            type="primary"
            :icon="UploadFilled"
            :loading="preparingUpload"
            :disabled="!loaded"
            @click="triggerFolderUpload"
          >
            上传文件夹
          </el-button>
        </div>
      </div>
    </header>

    <div class="sftp-table-wrap" @contextmenu.prevent="onBlankContextMenu">
      <el-table
        ref="tableRef"
        v-loading="loading"
        :data="entries"
        row-key="path"
        height="100%"
        class="sftp-table"
        :default-sort="{ prop: 'name', order: 'ascending' }"
        @sort-change="onSortChange"
        @row-dblclick="onRowDoubleClick"
        @selection-change="onSelectionChange"
        @row-contextmenu="onRowContextMenu"
      >
        <el-table-column type="selection" width="38" />
        <el-table-column prop="name" label="名称" min-width="290" sortable="custom">
          <template #default="{ row }">
            <div class="file-cell" :class="{ hidden: row.name.startsWith('.') }">
              <span class="file-icon" :class="fileTone(row)">
                <el-icon><component :is="fileIcon(row)" /></el-icon>
              </span>
              <span class="file-name" :class="{ clickable: row.is_dir, symlink: row.is_symlink }" @click="onNameClick(row)">
                {{ row.name }}
              </span>
              <span v-if="row.is_symlink" class="symlink-tag">LINK</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="size" label="大小" width="106" sortable="custom" align="right">
          <template #default="{ row }">
            <span class="size-cell mono">{{ row.is_dir ? '—' : formatBytes(row.size) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="权限" width="90">
          <template #default="{ row }">
            <span class="mode-cell mono">{{ row.mode }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="mod_time" label="修改时间" width="165" sortable="custom">
          <template #default="{ row }">
            <span class="time-cell">{{ formatDate(row.mod_time) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="178" fixed="right">
          <template #default="{ row }">
            <div class="file-actions">
              <el-button v-if="row.is_dir" text size="small" @click="navigate(row.path)">打开</el-button>
              <template v-else>
                <el-tooltip content="下载" placement="top">
                  <el-button text size="small" :icon="Download" @click="download(row)" />
                </el-tooltip>
                <el-tooltip content="在线编辑" placement="top">
                  <el-button text size="small" :icon="Edit" @click="openEditor(row)" />
                </el-tooltip>
              </template>
              <el-dropdown trigger="click" @command="handleMore($event, row)">
                <button type="button" class="more-button" title="更多操作">
                  <el-icon><MoreFilled /></el-icon>
                </button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item v-if="row.is_dir" command="terminal">
                      <el-icon><Monitor /></el-icon>在此目录打开终端
                    </el-dropdown-item>
                    <el-dropdown-item v-if="!row.is_dir && isArchiveFile(row)" command="extract">
                      <el-icon><Box /></el-icon>在线解压
                    </el-dropdown-item>
                    <el-dropdown-item command="chmod">
                      <el-icon><Lock /></el-icon>修改权限
                    </el-dropdown-item>
                    <el-dropdown-item command="cross-transfer">
                      <el-icon><Right /></el-icon>跨服直传
                    </el-dropdown-item>
                    <el-dropdown-item v-if="!row.is_dir" command="native-download" divided>
                      <el-icon><Download /></el-icon>浏览器原生下载
                    </el-dropdown-item>
                    <el-dropdown-item command="rename">
                      <el-icon><Edit /></el-icon>重命名 / 移动
                    </el-dropdown-item>
                    <el-dropdown-item command="delete" divided>
                      <el-icon><Delete /></el-icon>删除
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <div class="sftp-empty">
            <template v-if="errorMessage">
              <div class="empty-icon error"><el-icon><Close /></el-icon></div>
              <h4>目录读取失败</h4>
              <p>{{ errorMessage }}</p>
              <el-button size="small" :icon="Refresh" @click="load(currentPath || '')">重试</el-button>
            </template>
            <template v-else-if="loading">
              <span class="loading-ring" />
              <p>正在读取远程目录…</p>
            </template>
            <template v-else>
              <div class="empty-icon"><el-icon><FolderOpened /></el-icon></div>
              <h4>这个目录是空的</h4>
              <p>拖入文件或文件夹，或使用右上角的上传按钮。</p>
              <el-button size="small" :icon="Upload" @click="triggerUpload">上传文件</el-button>
            </template>
          </div>
        </template>
      </el-table>
    </div>

    <footer class="sftp-footer">
      <div class="footer-left">
        <span><i class="status-dot" /> SFTP 已连接</span>
        <span class="footer-divider" />
        <span class="mono">{{ currentPath || '/' }}</span>
        <span class="footer-divider" />
        <span>{{ entries.length }} 个项目</span>
      </div>
      <div class="footer-right">
        <span class="footer-hint">双击目录进入 · 拖拽文件夹自动还原结构</span>
        <button type="button" class="transfer-toggle" :class="{ active: activeTransfers }" @click="transferOpen = !transferOpen">
          <el-icon><Upload /></el-icon>
          传输队列
          <span v-if="totalTransfers" class="transfer-count">{{ activeTransfers || totalTransfers }}</span>
        </button>
      </div>
    </footer>

    <TransferDrawer v-model="transferOpen" :host-id="host.id" />

    <Teleport to="body">
      <div v-if="contextMenu.visible" class="sftp-context-layer" @mousedown="closeContextMenu" @contextmenu.prevent="closeContextMenu">
        <div
          class="sftp-context-menu"
          :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
          @mousedown.stop
        >
          <button type="button" @click="openTerminalHere">
            <el-icon><Monitor /></el-icon>
            <span>在此目录打开终端</span>
            <small>{{ contextMenu.path }}</small>
          </button>
          <template v-if="contextMenu.entry">
            <div class="context-divider" />
            <button v-if="!contextMenu.entry.is_dir && isArchiveFile(contextMenu.entry)" type="button" @click="openContextExtract">
              <el-icon><Box /></el-icon>
              <span>在线解压</span>
            </button>
            <button type="button" @click="openContextChmod">
              <el-icon><Lock /></el-icon>
              <span>修改权限</span>
            </button>
            <button type="button" @click="openContextTransfer">
              <el-icon><Right /></el-icon>
              <span>跨服直传</span>
            </button>
          </template>
        </div>
      </div>
    </Teleport>

    <ChmodDialog v-model="chmodOpen" :host-id="host.id" :entry="chmodEntry" @saved="onChmodSaved" />
    <CrossTransferDialog
      v-model="crossOpen"
      :host="host"
      :entry="crossEntry"
      :current-path="currentPath"
      @started="onCrossTransferStarted"
    />

    <Transition name="drop">
      <div v-if="dragActive" class="drop-overlay">
        <div class="drop-card">
          <div class="drop-icon">
            <el-icon><UploadFilled /></el-icon>
          </div>
          <strong>{{ preparingUpload ? '正在读取文件夹结构…' : '释放以上传到当前目录' }}</strong>
          <p>{{ currentPath || '/' }}</p>
          <span>支持多层文件夹 · 自动还原目录结构</span>
        </div>
      </div>
    </Transition>

    <div v-if="preparingUpload" class="prepare-indicator">
      <span class="loading-ring small" />
      正在扫描拖拽内容…
    </div>

    <input ref="fileInput" type="file" multiple hidden @change="onFilePicked" />
    <input ref="folderInput" type="file" webkitdirectory multiple hidden @change="onFolderPicked" />

    <FileEditorModal
      v-model="editorOpen"
      :host-id="host.id"
      :entry="editingEntry"
      @saved="onEditorSaved"
    />
  </section>
</template>

<style scoped>
.sftp-shell {
  position: relative;
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 12px;
  overflow: hidden;
  box-shadow: var(--shadow-sm);
}

.sftp-header {
  flex: 0 0 auto;
  border-bottom: 1px solid #eaf0f4;
  background: linear-gradient(180deg, #fbfdfd, #fff);
}

.path-row {
  height: 44px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 0 12px;
  border-bottom: 1px solid #f0f4f6;
}

.path-tool {
  width: 27px;
  height: 27px;
  flex: 0 0 27px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: #8496a7;
  cursor: pointer;
  font-size: 12px;
}

.path-tool:hover:not(:disabled) {
  background: #f1f7f6;
  border-color: #e5efec;
  color: var(--teal);
}

.path-tool:disabled {
  opacity: 0.3;
  cursor: not-allowed;
}

.path-divider {
  width: 1px;
  height: 15px;
  background: #e7edf2;
  margin: 0 5px;
}

.breadcrumbs {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 2px;
  overflow-x: auto;
  scrollbar-width: none;
}

.breadcrumbs::-webkit-scrollbar {
  display: none;
}

.crumb {
  flex: 0 0 auto;
  height: 26px;
  padding: 0 7px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: #718497;
  font-family: var(--font-mono);
  font-size: 9.5px;
  cursor: pointer;
}

.crumb:hover {
  background: #f2f7f6;
  color: #287e6f;
}

.crumb.current {
  color: #27495b;
  font-weight: 600;
}

.crumb .el-icon {
  font-size: 11px;
  color: #8db0a8;
}

.crumb-sep {
  color: #cbd5de;
  font-size: 10px;
}

.edit-path {
  flex: 0 0 24px;
  width: 24px;
  height: 24px;
  margin-left: 3px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: #a6b4c1;
  cursor: pointer;
  font-size: 10px;
}

.edit-path:hover {
  background: #f2f7f6;
  color: var(--teal);
}

.path-edit {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 6px;
}

.path-edit :deep(.el-input) {
  max-width: 520px;
}

.path-edit :deep(.el-input__wrapper) {
  font-family: var(--font-mono);
  font-size: 10px;
}

.path-meta {
  flex: 0 0 auto;
  margin-left: 10px;
  color: #a5b3bf;
  font-size: 8px;
}

.action-row {
  min-height: 49px;
  padding: 9px 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  flex-wrap: wrap;
}

.location-copy {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.location-label {
  color: #b0bcc6;
  font-family: var(--font-mono);
  font-size: 6.5px;
  letter-spacing: 0.12em;
}

.location-copy code {
  max-width: 380px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #546a7d;
  font-family: var(--font-mono);
  font-size: 9.5px;
}

.action-group {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.hidden-toggle {
  display: flex;
  align-items: center;
  gap: 6px;
  color: #8495a4;
  font-size: 9px;
  cursor: pointer;
}

.action-divider {
  width: 1px;
  height: 16px;
  background: #e7edf2;
  margin: 0 2px;
}

.action-group :deep(.el-button) {
  font-size: 10px;
}

.sftp-table-wrap {
  flex: 1;
  min-height: 0;
  position: relative;
  background: #fff;
}

.sftp-table {
  --el-table-row-hover-bg-color: #f8fcfb;
  font-size: 11px;
}

.sftp-table :deep(.el-table__inner-wrapper::before) {
  display: none;
}

.sftp-table :deep(.el-table__header th) {
  height: 37px;
  color: #8293a4;
  font-size: 9px;
  font-weight: 600;
  letter-spacing: 0.03em;
  background: #fafcfd;
}

.sftp-table :deep(.el-table__row td) {
  padding: 7px 0;
}

.sftp-table :deep(.el-table__row) {
  cursor: default;
}

.file-cell {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding-left: 3px;
}

.file-cell.hidden {
  opacity: 0.62;
}

.file-icon {
  width: 28px;
  height: 28px;
  flex: 0 0 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  background: #f1f5f8;
  color: #788a9b;
  font-size: 13px;
}

.file-icon.folder {
  background: #eef7f5;
  color: #3c9f8d;
}

.file-icon.code {
  background: #eef2fb;
  color: #6278c4;
}

.file-icon.config {
  background: #fbf5e9;
  color: #b68b3e;
}

.file-icon.image {
  background: #f8eff7;
  color: #a76b9a;
}

.file-icon.link {
  background: #eef4f8;
  color: #6488a2;
}

.file-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #33495c;
  font-size: 10.5px;
}

.file-name.clickable {
  cursor: pointer;
}

.file-name.clickable:hover {
  color: var(--teal);
  text-decoration: underline;
  text-underline-offset: 2px;
}

.file-name.symlink {
  color: #637f95;
  font-style: italic;
}

.symlink-tag {
  flex: 0 0 auto;
  padding: 1px 4px;
  border-radius: 3px;
  background: #edf3f8;
  color: #819aad;
  font-family: var(--font-mono);
  font-size: 6.5px;
}

.size-cell,
.mode-cell {
  color: #7d8fa0;
  font-size: 8.5px;
}

.mode-cell {
  color: #9aa9b6;
}

.time-cell {
  color: #8899a8;
  font-size: 9px;
}

.file-actions {
  display: flex;
  align-items: center;
  gap: 1px;
}

.file-actions :deep(.el-button) {
  font-size: 9.5px;
  color: #6f8497;
}

.file-actions :deep(.el-button:hover) {
  color: var(--teal);
}

.more-button {
  width: 23px;
  height: 23px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: #9ba9b6;
  cursor: pointer;
  font-size: 11px;
}

.more-button:hover {
  background: #f2f6f8;
  color: #637b8e;
}

.sftp-footer {
  flex: 0 0 31px;
  height: 31px;
  padding: 0 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-top: 1px solid #edf2f5;
  background: #fbfcfd;
  color: #9aa8b5;
  font-size: 7.5px;
}

.footer-left,
.footer-right {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.footer-left .mono {
  max-width: 260px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.status-dot {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #2bb79c;
  box-shadow: 0 0 0 2px rgba(43, 183, 156, 0.1);
}

.footer-divider {
  width: 1px;
  height: 8px;
  background: #e0e8ee;
}

.footer-hint {
  color: #b0bbc5;
}

.transfer-toggle {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 22px;
  padding: 0 7px;
  border: 1px solid #e2eaf0;
  border-radius: 5px;
  background: #fff;
  color: #778b9d;
  font-size: 8px;
  cursor: pointer;
}

.transfer-toggle:hover,
.transfer-toggle.active {
  border-color: #cce7e1;
  background: #f5fbf9;
  color: #218d7b;
}

.transfer-count {
  min-width: 14px;
  height: 14px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 4px;
  background: #e4f5f1;
  color: #168675;
  font-family: var(--font-mono);
  font-size: 7px;
}

.sftp-empty {
  min-height: 230px;
  padding: 40px 20px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
}

.empty-icon {
  width: 46px;
  height: 46px;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 11px;
  border-radius: 12px;
  background: #f1f7f5;
  border: 1px solid #e4efeb;
  color: #7fbdb1;
  font-size: 20px;
}

.empty-icon.error {
  background: #fdf2f3;
  border-color: #f1dfe0;
  color: #c66d74;
}

.sftp-empty h4 {
  margin: 0;
  color: #607588;
  font-size: 11.5px;
  font-weight: 600;
}

.sftp-empty p {
  margin: 6px 0 13px;
  max-width: 350px;
  color: #9ba9b6;
  font-size: 9px;
  line-height: 1.6;
}

.loading-ring {
  width: 20px;
  height: 20px;
  border: 2px solid #e2edf0;
  border-top-color: var(--teal);
  border-radius: 50%;
  margin-bottom: 10px;
  animation: spin 0.8s linear infinite;
}

.loading-ring.small {
  width: 12px;
  height: 12px;
  margin: 0;
  border-width: 1.5px;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.drop-overlay {
  position: absolute;
  z-index: 20;
  inset: 7px;
  border-radius: 11px;
  border: 2px dashed #5cc9b5;
  background: rgba(240, 252, 249, 0.92);
  backdrop-filter: blur(5px);
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}

.drop-card {
  text-align: center;
}

.drop-icon {
  width: 58px;
  height: 58px;
  margin: 0 auto 13px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 15px;
  background: #dff6f0;
  color: #15927c;
  font-size: 26px;
  box-shadow: 0 14px 30px rgba(24, 135, 117, 0.12);
}

.drop-card strong {
  display: block;
  color: #22675b;
  font-size: 14px;
  font-weight: 650;
}

.drop-card p {
  margin: 6px 0;
  color: #5b8f85;
  font-family: var(--font-mono);
  font-size: 9px;
}

.drop-card span {
  color: #8aaca5;
  font-size: 9px;
}

.prepare-indicator {
  position: absolute;
  z-index: 22;
  right: 15px;
  bottom: 41px;
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 7px 10px;
  border-radius: 7px;
  border: 1px solid #d8ebe6;
  background: rgba(255, 255, 255, 0.96);
  box-shadow: 0 8px 24px rgba(17, 50, 42, 0.1);
  color: #5c897f;
  font-size: 8.5px;
}

.drop-enter-active,
.drop-leave-active {
  transition: opacity 0.15s ease;
}

.drop-enter-from,
.drop-leave-to {
  opacity: 0;
}

.sftp-context-layer {
  position: fixed;
  inset: 0;
  z-index: 80;
}

.sftp-context-menu {
  position: fixed;
  width: 214px;
  padding: 5px;
  border-radius: 9px;
  border: 1px solid #dfe8ef;
  background: #fff;
  box-shadow: 0 18px 45px rgba(17, 37, 56, 0.2);
  z-index: 81;
}

.sftp-context-menu button {
  width: 100%;
  min-height: 30px;
  padding: 5px 8px;
  display: flex;
  align-items: center;
  gap: 7px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: #5a6f82;
  font-size: 9.5px;
  text-align: left;
  cursor: pointer;
}

.sftp-context-menu button:hover {
  background: #f2f8f6;
  color: #177f6d;
}

.sftp-context-menu button .el-icon {
  color: #78928b;
  font-size: 12px;
}

.sftp-context-menu button small {
  display: none;
}

.context-divider {
  height: 1px;
  margin: 4px 5px;
  background: #edf2f5;
}

@media (max-width: 850px) {
  .location-copy,
  .footer-hint {
    display: none;
  }

  .action-row {
    justify-content: flex-end;
  }

  .footer-left .mono,
  .footer-left .footer-divider:nth-of-type(2) {
    display: none;
  }
}

@media (max-width: 600px) {
  .path-meta,
  .hidden-toggle,
  .action-divider {
    display: none;
  }

  .action-group :deep(.el-button) {
    padding-left: 7px;
    padding-right: 7px;
  }

  .action-group :deep(.el-button span) {
    display: none;
  }

  .sftp-footer {
    font-size: 7px;
  }
}
</style>
