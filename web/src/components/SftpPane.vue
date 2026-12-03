<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, ref, watch, type Component } from 'vue'
import {
  NBreadcrumb,
  NBreadcrumbItem,
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NDropdown,
  NIcon,
  NInput,
  NModal,
  NPopover,
  NSelect,
  NSwitch,
  NTooltip,
  type DataTableColumns,
  type DropdownOption,
} from 'naive-ui'
import {
  Archive,
  ArrowRight,
  ArrowUp,
  File,
  FileCode2,
  FileText,
  Download as DownloadIcon,
  Folder,
  FolderOpen,
  FolderPlus,
  Image,
  Link,
  LockKeyhole,
  MoreHorizontal,
  Pencil,
  RefreshCw,
  Search,
  Star,
  TerminalSquare,
  Trash2,
  Upload,
  X,
} from 'lucide-vue-next'
import { sftpApi } from '@/api/sftp'
import { apiError } from '@/api/client'
import { useTransferStore, type UploadItem } from '@/stores/transferQueue'
import { formatBytes, formatDate } from '@/utils/format'
import { dialog, message } from '@/utils/naiveApi'
import FileEditorModal from '@/components/FileEditorModal.vue'
import TransferDrawer from '@/components/TransferDrawer.vue'
import ChmodDialog from '@/components/ChmodDialog.vue'
import CrossTransferDialog from '@/components/CrossTransferDialog.vue'
import FilePreviewDialog from '@/components/FilePreviewDialog.vue'
import LogTailDialog from '@/components/LogTailDialog.vue'
import type { Host, RemoteSearchResult, SFTPBookmark, SFTPEntry } from '@/types'

const props = defineProps<{ host: Host; visible: boolean; collapsed?: boolean }>()
const emit = defineEmits<{ 'open-terminal': [path: string]; 'update:collapsed': [value: boolean] }>()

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
const selectedKeys = ref<string[]>([])
const selectedRows = ref<SFTPEntry[]>([])
const chmodOpen = ref(false)
const chmodEntry = ref<SFTPEntry | null>(null)
const crossOpen = ref(false)
const crossEntry = ref<SFTPEntry | null>(null)
const editorLine = ref(0)
const bookmarks = ref<SFTPBookmark[]>([])
const bookmarkPopover = ref(false)
const searchOpen = ref(false)
const searchQuery = ref('')
const searchMode = ref<'filename' | 'content'>('filename')
const searchLoading = ref(false)
const searchResults = ref<RemoteSearchResult[]>([])
const searchError = ref('')
const searchDrawerOpen = ref(false)
const previewOpen = ref(false)
const previewEntry = ref<SFTPEntry | null>(null)
const tailOpen = ref(false)
const tailEntry = ref<SFTPEntry | null>(null)
const contextMenu = ref({ visible: false, x: 0, y: 0, path: '', entry: null as SFTPEntry | null })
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
const activeTransfers = computed(() => transfer.tasksForHost(props.host.id).filter((task) => ['queued', 'uploading', 'downloading', 'transferring'].includes(task.status)).length)
const totalTransfers = computed(() => transfer.tasksForHost(props.host.id).length)
const canGoUp = computed(() => Boolean(currentPath.value) && currentPath.value !== '/')
const currentBookmark = computed(() => bookmarks.value.find((bookmark) => bookmark.path === currentPath.value) || null)
const tableSort = computed(() => sortOrder.value === 'asc' ? ('ascend' as const) : ('descend' as const))
const searchModeOptions = [{ label: '按文件名', value: 'filename' }, { label: '按内容', value: 'content' }]

function icon(component: Component, size = 14) {
  return h(NIcon, { size }, { default: () => h(component) })
}
function actionButton(component: Component, label: string, onClick: () => void) {
  return h(NTooltip, { placement: 'top' }, {
    trigger: () => h(NButton, { text: true, size: 'small', 'aria-label': label, onClick }, { icon: () => icon(component) }),
    default: () => label,
  })
}
function moreOptions(row: SFTPEntry): DropdownOption[] {
  return [
    ...(row.is_dir ? [{ label: '在此目录打开终端', key: 'terminal', icon: () => icon(TerminalSquare) }] : []),
    ...(!row.is_dir && isArchiveFile(row) ? [{ label: '在线解压', key: 'extract', icon: () => icon(Archive) }] : []),
    { label: '修改权限', key: 'chmod', icon: () => icon(LockKeyhole) },
    { label: '跨服直传', key: 'cross-transfer', icon: () => icon(ArrowRight) },
    ...(isPreviewable(row) ? [{ label: '预览', key: 'preview', icon: () => icon(Image) }] : []),
    ...(!row.is_dir ? [{ label: '实时追踪 (tail -f)', key: 'tail', icon: () => icon(FileText) }] : []),
    ...(!row.is_dir ? [{ type: 'divider' as const, key: 'native-divider' }, { label: '浏览器原生下载', key: 'native-download', icon: () => icon(DownloadIcon) }] : []),
    { label: '重命名 / 移动', key: 'rename', icon: () => icon(Pencil) },
    { type: 'divider' as const, key: 'delete-divider' },
    { label: '删除', key: 'delete', icon: () => icon(Trash2) },
  ]
}
// Narrow side-pane flag: the file pane lives in a fixed-ratio split, so
// secondary columns collapse to keep the name column readable.
const paneHost = ref<HTMLElement | null>(null)
const narrowPane = ref(false)
let paneResizeObserver: ResizeObserver | null = null
onMounted(() => {
  paneResizeObserver = new ResizeObserver((entries) => {
    for (const entry of entries) narrowPane.value = entry.contentRect.width < 420
  })
  if (paneHost.value) paneResizeObserver.observe(paneHost.value)
})
onBeforeUnmount(() => paneResizeObserver?.disconnect())

const columns = computed<DataTableColumns<SFTPEntry>>(() => [
  { type: 'selection', width: narrowPane.value ? 30 : 38 },
  {
    title: '名称', key: 'name', minWidth: narrowPane.value ? 72 : 120, sorter: true, sortOrder: sortBy.value === 'name' ? tableSort.value : false,
    render: (row) => h('div', { class: ['file-cell', { hidden: row.name.startsWith('.') }] }, [
      h('span', { class: ['file-icon', fileTone(row)] }, [icon(fileIcon(row), 15)]),
      h('span', {
        class: ['file-name', { clickable: row.is_dir, symlink: row.is_symlink }],
        onClick: () => onNameClick(row),
      }, row.name),
      row.is_symlink ? h('span', { class: 'symlink-tag' }, 'LINK') : null,
    ]),
  },
  { title: '大小', key: 'size', width: narrowPane.value ? 56 : 64, align: 'right', sorter: !narrowPane.value, sortOrder: sortBy.value === 'size' ? tableSort.value : false, render: (row) => h('span', { class: 'size-cell mono' }, row.is_dir ? '—' : formatBytes(row.size)) },
  ...((narrowPane.value ? [] : [{ title: '权限', key: 'mode', width: 56, render: (row: SFTPEntry) => h('span', { class: 'mode-cell mono' }, row.mode) }] as DataTableColumns<SFTPEntry>)),
  ...((narrowPane.value ? [] : [{ title: '修改时间', key: 'mod_time', width: 110, sorter: true, sortOrder: sortBy.value === 'mod_time' ? tableSort.value : false, render: (row: SFTPEntry) => h('span', { class: 'time-cell' }, formatDate(row.mod_time)) }] as DataTableColumns<SFTPEntry>)),
  {
    title: '操作', key: 'actions', width: narrowPane.value ? 76 : 96,
    render: (row) => h('div', { class: 'file-actions' }, [
      row.is_dir
        ? h(NButton, { text: true, size: 'small', onClick: () => navigate(row.path) }, { default: () => '打开' })
        : [actionButton(DownloadIcon, '下载', () => void download(row)), actionButton(Pencil, '在线编辑', () => openEditor(row))],
      h(NDropdown, { trigger: 'click', size: 'small', options: moreOptions(row), onSelect: (key: string) => handleMore(key, row) }, {
        default: () => h(NButton, { text: true, size: 'small', class: 'more-button', title: '更多操作' }, { icon: () => icon(MoreHorizontal) }),
      }),
    ]),
  },
])
const contextOptions = computed<DropdownOption[]>(() => {
  const row = contextMenu.value.entry
  return [
    { label: '在此目录打开终端', key: 'terminal', icon: () => icon(TerminalSquare) },
    ...(row ? [{ type: 'divider' as const, key: 'context-divider' }] : []),
    ...(row && !row.is_dir && isArchiveFile(row) ? [{ label: '在线解压', key: 'extract', icon: () => icon(Archive) }] : []),
    ...(row && isPreviewable(row) ? [{ label: '预览', key: 'preview', icon: () => icon(Image) }] : []),
    ...(row && !row.is_dir ? [{ label: '实时追踪 (tail -f)', key: 'tail', icon: () => icon(FileText) }] : []),
    ...(row ? [{ label: '修改权限', key: 'chmod', icon: () => icon(LockKeyhole) }, { label: '跨服直传', key: 'cross-transfer', icon: () => icon(ArrowRight) }] : []),
  ]
})

watch(() => props.visible, (visible) => {
  if (visible) {
    void loadBookmarks()
    // Refresh on every entry into SFTP mode, not only on the first mount:
    // remote files may have been uploaded through the API or another pane.
    void load(currentPath.value || '')
  }
}, { immediate: true })
watch(showHidden, (value) => {
  localStorage.setItem('airconnector.sftp.hidden', value ? '1' : '0')
  if (loaded.value) void load(currentPath.value)
})
watch(() => props.host.id, () => {
  loaded.value = false
  entries.value = []
  selectedKeys.value = []
  selectedRows.value = []
  currentPath.value = ''
  bookmarks.value = []
  searchResults.value = []
  searchDrawerOpen.value = false
  if (props.visible) {
    void loadBookmarks()
    void load('')
  }
})
watch(() => transfer.refreshEpoch, () => {
  if (!props.visible) return
  window.clearTimeout(refreshTimer)
  refreshTimer = window.setTimeout(() => {
    if (loaded.value) void load(currentPath.value, true)
  }, 300)
})

async function load(target = currentPath.value, quiet = false) {
  const sequence = ++requestSequence
  if (!quiet) loading.value = true
  errorMessage.value = ''
  try {
    const response = await sftpApi.list(props.host.id, target || '.', showHidden.value, sortBy.value, sortOrder.value)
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
function onSortChange(sorter: { columnKey?: string; key?: string; order: 'ascend' | 'descend' | false } | null) {
  if (!sorter) return
  const prop = String(sorter.columnKey || sorter.key || 'name')
  sortBy.value = prop === 'size' ? 'size' : prop === 'mod_time' ? 'mod_time' : 'name'
  sortOrder.value = sorter.order === 'descend' ? 'desc' : 'asc'
  void load(currentPath.value)
}
function rowProps(row: SFTPEntry) {
  return {
    'data-sftp-path': row.path,
    onDblclick: () => onRowDoubleClick(row),
    onContextmenu: (event: MouseEvent) => onRowContextMenu(row, event),
  }
}
function onRowDoubleClick(entry: SFTPEntry) {
  if (entry.is_dir) navigate(entry.path)
}
function onNameClick(entry: SFTPEntry) {
  if (entry.is_dir) navigate(entry.path)
  else if (entry.is_symlink) void load(entry.path)
  else if (isPreviewable(entry)) openPreview(entry)
  else openEditor(entry)
}
function fileIcon(entry: SFTPEntry) {
  if (entry.is_dir) return Folder
  if (entry.is_symlink) return Link
  const ext = entry.name.split('.').pop()?.toLowerCase() || ''
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg', 'ico'].includes(ext)) return Image
  if (['conf', 'ini', 'yaml', 'yml', 'toml', 'env', 'json'].includes(ext)) return FileText
  if (['sh', 'py', 'go', 'js', 'ts', 'css', 'html', 'xml', 'sql', 'rs', 'java', 'c', 'cpp'].includes(ext)) return FileCode2
  return File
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
function openEditor(entry: SFTPEntry, line = 0) {
  if (entry.is_dir) return
  if (entry.size > 5 * 1024 * 1024) {
    message.warning('文件超过 5 MB，无法在线编辑，请下载后修改。')
    return
  }
  editingEntry.value = entry
  editorLine.value = line
  editorOpen.value = true
}

function confirmAction(type: 'info' | 'warning', title: string, content: string, positiveText: string): Promise<void> {
  return new Promise((resolve, reject) => {
    let settled = false
    const cancel = () => { if (!settled) { settled = true; reject('cancel') } }
    dialog[type]({
      title, content, positiveText, negativeText: '取消',
      positiveButtonProps: type === 'warning' ? { type: 'error' } : undefined,
      onPositiveClick: () => { if (!settled) { settled = true; resolve() } },
      onNegativeClick: cancel, onClose: cancel, onEsc: cancel, onMaskClick: cancel,
    })
  })
}
function promptValue(title: string, content: string, initialValue: string, placeholder: string, validator: (value: string) => string | true): Promise<string> {
  return new Promise((resolve, reject) => {
    let value = initialValue
    let validationError = ''
    let settled = false
    const cancel = () => { if (!settled) { settled = true; reject('cancel') } }
    const instance = dialog.info({
      title,
      content: () => h('div', { class: 'sftp-dialog-prompt' }, [
        h('p', content),
        h(NInput, {
          value, placeholder, size: 'small', autofocus: true, status: validationError ? 'error' : undefined,
          onUpdateValue: (next: string) => { value = next; validationError = '' },
          onKeyup: (event: KeyboardEvent) => { if (event.key === 'Enter') { event.preventDefault(); submit() } },
        }),
        validationError ? h('div', { class: 'sftp-dialog-validation' }, validationError) : null,
      ]),
      positiveText: title === '新建文件夹' ? '创建' : title === '在线解压' ? '开始解压' : '确认',
      negativeText: '取消',
      onPositiveClick: submit,
      onNegativeClick: cancel, onClose: cancel, onEsc: cancel, onMaskClick: cancel,
    })
    function submit() {
      const result = validator(value)
      if (result !== true) { validationError = result; return false }
      if (!settled) { settled = true; resolve(value); instance.destroy() }
      return true
    }
  })
}
async function download(entry: SFTPEntry) {
  if (entry.is_dir) { message.info('暂不支持直接下载目录，请进入目录选择文件。'); return }
  if (entry.size >= 500 * 1024 * 1024) {
    try {
      await confirmAction('info', '使用原生下载', `该文件大小为 ${formatBytes(entry.size)}。为避免浏览器内存占用过高，将通过浏览器原生下载通道直接获取。`, '开始下载')
      transfer.nativeDownload(props.host.id, entry.path)
      return
    } catch { return }
  }
  transfer.enqueueDownload(props.host, entry)
  transferOpen.value = true
}
async function createFolder() {
  if (!loaded.value) return
  try {
    const value = await promptValue('新建文件夹', '输入新目录名称', '', '例如 releases', (input) => {
      if (!input?.trim()) return '目录名称不能为空'
      if (input.includes('/')) return '这里只能输入单级目录名称'
      if (input === '.' || input === '..') return '目录名称不合法'
      return true
    })
    await sftpApi.mkdir(props.host.id, joinRemote(currentPath.value, value.trim()))
    message.success('文件夹已创建')
    await load(currentPath.value)
  } catch (error) { if (error !== 'cancel' && error !== 'close') message.error(apiError(error)) }
}
async function renameEntry(entry: SFTPEntry) {
  try {
    const value = await promptValue('重命名 / 移动', '输入新名称；填写完整路径可同时移动文件。', entry.name, '', (input) => {
      if (!input?.trim()) return '名称不能为空'
      if (input.includes('\u0000')) return '名称不合法'
      return true
    })
    const name = value.trim()
    const target = name.startsWith('/') ? name : joinRemote(currentPath.value, name)
    if (target === entry.path) return
    await sftpApi.rename(props.host.id, entry.path, target)
    message.success('已完成重命名')
    await load(currentPath.value)
  } catch (error) { if (error !== 'cancel' && error !== 'close') message.error(apiError(error)) }
}
async function removeEntry(entry: SFTPEntry) {
  try {
    await confirmAction('warning', entry.is_dir ? '删除目录' : '删除文件', entry.is_dir ? `将递归删除目录「${entry.name}」及其中的所有内容。此操作不可撤销。` : `确认删除文件「${entry.name}」？此操作不可撤销。`, '确认删除')
    await sftpApi.remove(props.host.id, entry.path)
    message.success('已删除')
    await load(currentPath.value)
  } catch (error) { if (error !== 'cancel' && error !== 'close') message.error(apiError(error)) }
}
function handleMore(command: string, entry: SFTPEntry) {
  if (command === 'rename') void renameEntry(entry)
  if (command === 'delete') void removeEntry(entry)
  if (command === 'native-download') transfer.nativeDownload(props.host.id, entry.path)
  if (command === 'extract') void extractEntry(entry)
  if (command === 'chmod') openChmod(entry)
  if (command === 'cross-transfer') openCrossTransfer(entry)
  if (command === 'terminal') emit('open-terminal', currentPath.value)
  if (command === 'archive-selected') void archiveSelected()
  if (command === 'preview') openPreview(entry)
  if (command === 'tail') openTail(entry)
}
function onSelectionChange(keys: (string | number)[], rows: Record<string, unknown>[]) {
  selectedKeys.value = keys.map(String)
  selectedRows.value = rows as unknown as SFTPEntry[]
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
  message.info(`正在打包 ${names.length} 个项目…`)
  void transfer.enqueueArchiveDownload(props.host, currentPath.value, names)
  selectedKeys.value = []
  selectedRows.value = []
}
async function extractEntry(entry: SFTPEntry) {
  try {
    const value = await promptValue('在线解压', '解压到指定目录（必须是绝对路径）', currentPath.value, '/absolute/path', (input) => {
      if (!input?.trim()) return '目标目录不能为空'
      if (!input.trim().startsWith('/')) return '目标目录必须是绝对路径'
      return true
    })
    const result = await sftpApi.extract(props.host.id, entry.path, value.trim())
    message.success(`${result.message}：${result.target_dir}`)
    await load(currentPath.value)
  } catch (error) { if (error !== 'cancel' && error !== 'close') message.error(apiError(error)) }
}
function openChmod(entry: SFTPEntry) { chmodEntry.value = entry; chmodOpen.value = true }
function openCrossTransfer(entry: SFTPEntry) { crossEntry.value = entry; crossOpen.value = true }
function onChmodSaved() { void load(currentPath.value, true) }
function onCrossTransferStarted() { transferOpen.value = true }
function onRowContextMenu(row: SFTPEntry, event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()
  openContextMenu(event, row.is_dir ? row.path : currentPath.value, row)
}
function onBlankContextMenu(event: MouseEvent) { openContextMenu(event, currentPath.value, null) }
function openContextMenu(event: MouseEvent, targetPath: string, entry: SFTPEntry | null) {
  const width = 214
  const height = entry ? 214 : 44
  contextMenu.value = {
    visible: true,
    x: Math.max(8, Math.min(event.clientX, window.innerWidth - width - 8)),
    y: Math.max(8, Math.min(event.clientY, window.innerHeight - height - 8)),
    path: targetPath, entry,
  }
}
function closeContextMenu() { contextMenu.value.visible = false }
function handleContextAction(key: string) {
  const entry = contextMenu.value.entry
  if (key === 'terminal') { if (contextMenu.value.path) emit('open-terminal', contextMenu.value.path) }
  if (key === 'chmod' && entry) openChmod(entry)
  if (key === 'extract' && entry) void extractEntry(entry)
  if (key === 'cross-transfer' && entry) openCrossTransfer(entry)
  if (key === 'preview' && entry) openPreview(entry)
  if (key === 'tail' && entry) openTail(entry)
  closeContextMenu()
}
async function loadBookmarks() {
  try { bookmarks.value = await sftpApi.bookmarks(props.host.id) } catch { bookmarks.value = [] }
}
async function toggleBookmark() {
  if (!currentPath.value) return
  const existing = currentBookmark.value
  try {
    if (existing) {
      await sftpApi.deleteBookmark(props.host.id, existing.id)
      message.success('已取消收藏当前目录')
    } else {
      const name = currentPath.value.split('/').filter(Boolean).pop() || '根目录'
      await sftpApi.createBookmark(props.host.id, name, currentPath.value)
      message.success('已收藏当前目录')
    }
    await loadBookmarks()
  } catch (error) { message.error(apiError(error)) }
}
async function removeBookmark(bookmark: SFTPBookmark) {
  try {
    await sftpApi.deleteBookmark(props.host.id, bookmark.id)
    message.success('书签已删除')
    await loadBookmarks()
  } catch (error) { message.error(apiError(error)) }
}
function openBookmark(bookmark: SFTPBookmark) { bookmarkPopover.value = false; navigate(bookmark.path) }
function toggleSearchPanel() { searchOpen.value = !searchOpen.value; if (!searchOpen.value) searchDrawerOpen.value = false }
async function runRemoteSearch() {
  const query = searchQuery.value.trim()
  if (!query) { message.warning('请输入检索关键词'); return }
  searchLoading.value = true
  searchError.value = ''
  try {
    searchResults.value = await sftpApi.search(props.host.id, { base_dir: currentPath.value || '/', query, mode: searchMode.value, max_results: 100 })
    searchDrawerOpen.value = true
  } catch (error) {
    searchError.value = apiError(error)
    searchResults.value = []
    searchDrawerOpen.value = true
  } finally { searchLoading.value = false }
}
function parentDirectory(target: string): string { return target.slice(0, target.lastIndexOf('/')) || '/' }
function locateSearchResult(result: RemoteSearchResult) { searchDrawerOpen.value = false; navigate(parentDirectory(result.path)) }
function openSearchResult(result: RemoteSearchResult) {
  if (result.is_dir) { searchDrawerOpen.value = false; navigate(result.path); return }
  const entry: SFTPEntry = { name: result.path.split('/').filter(Boolean).pop() || result.path, path: result.path, size: 0, mode: '', mod_time: '', is_dir: false, is_symlink: false }
  openEditor(entry, result.line)
}
function isPreviewable(entry: SFTPEntry) {
  if (entry.is_dir) return false
  const extension = entry.name.toLowerCase().split('.').pop() || ''
  return ['png', 'jpg', 'jpeg', 'gif', 'webp', 'md', 'markdown'].includes(extension)
}
function openPreview(entry: SFTPEntry) { if (!isPreviewable(entry)) return; previewEntry.value = entry; previewOpen.value = true }
function openTail(entry: SFTPEntry) { if (entry.is_dir) return; tailEntry.value = entry; tailOpen.value = true }
function enqueueUploads(items: UploadItem[]) {
  if (!items.length) { message.warning('没有可上传的文件'); return }
  if (!loaded.value) { message.warning('请先等待目录加载完成'); return }
  transfer.enqueueUploads(props.host, currentPath.value, items)
  transferOpen.value = true
  message.success(`已加入 ${items.length} 个上传任务`)
}
function onFilePicked(event: Event) {
  const input = event.target as HTMLInputElement
  const files = Array.from(input.files || [])
  enqueueUploads(files.map((file) => ({ file, relativePath: (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name })))
  input.value = ''
}
function onFolderPicked(event: Event) { onFilePicked(event) }
function entryFromItem(item: DataTransferItem): FSEntry | null {
  const candidate = item as unknown as { webkitGetAsEntry?: () => FSEntry | null }
  return candidate.webkitGetAsEntry?.() || null
}
function readFileEntry(entry: FSEntry): Promise<File> { return new Promise((resolve, reject) => entry.file(resolve, reject)) }
function readDirectory(reader: FSReader): Promise<FSEntry[]> { return new Promise((resolve, reject) => reader.readEntries(resolve, reject)) }
async function walkEntry(entry: FSEntry, relativePath: string, output: UploadItem[]) {
  if (entry.isFile) { output.push({ file: await readFileEntry(entry), relativePath }); return }
  if (!entry.isDirectory) return
  const reader = entry.createReader()
  for (;;) {
    const batch = await readDirectory(reader)
    if (!batch.length) break
    for (const child of batch) await walkEntry(child, `${relativePath}/${child.name}`, output)
  }
}
function onDragEnter(event: DragEvent) {
  if (!event.dataTransfer?.types.includes('Files')) return
  event.preventDefault(); dragDepth++; dragActive.value = true
}
function onDragOver(event: DragEvent) {
  if (!event.dataTransfer?.types.includes('Files')) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy'
}
function onDragLeave(event: DragEvent) {
  event.preventDefault(); dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) dragActive.value = false
}
async function onDrop(event: DragEvent) {
  event.preventDefault(); dragDepth = 0; dragActive.value = false
  const data = event.dataTransfer
  if (!data) return
  const rawEntries = Array.from(data.items || []).map(entryFromItem).filter((entry): entry is FSEntry => Boolean(entry))
  preparingUpload.value = true
  try {
    if (rawEntries.length) {
      const output: UploadItem[] = []
      for (const entry of rawEntries) await walkEntry(entry, entry.name, output)
      enqueueUploads(output)
    } else {
      enqueueUploads(Array.from(data.files || []).map((file) => ({ file, relativePath: (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name })))
    }
  } catch (error) { message.error(`读取拖拽内容失败：${error instanceof Error ? error.message : '未知错误'}`) }
  finally { preparingUpload.value = false }
}
function triggerUpload() { fileInput.value?.click() }
function triggerFolderUpload() { folderInput.value?.click() }
function refresh() {
  if (!loaded.value) { void load(''); return }
  if (props.visible || !loading.value) void load(currentPath.value)
}
function onEditorSaved() { editorLine.value = 0; void load(currentPath.value, true) }
defineExpose({ refresh })
onBeforeUnmount(() => { window.clearTimeout(refreshTimer); closeContextMenu() })
</script>

<template>
  <section ref="paneHost" class="sftp-shell" :class="{ collapsed: props.collapsed, 'narrow-pane': narrowPane }" @dragenter="onDragEnter" @dragover="onDragOver" @dragleave="onDragLeave" @drop="onDrop">
    <!-- Collapsed rail: mirror of the command sidebar rail -->
    <div v-if="props.collapsed" class="files-collapsed-rail">
      <NButton quaternary circle class="rail-button expand" title="展开文件管理" @click="emit('update:collapsed', false)">
        <template #icon><NIcon><FolderOpen /></NIcon></template>
      </NButton>
      <div class="rail-icon"><NIcon><Files /></NIcon></div>
      <div class="rail-text">文件</div>
      <span class="rail-count mono">{{ entries.length }}</span>
      <div class="rail-spacer" />
      <NButton quaternary circle class="rail-button" title="刷新目录" @click="refresh">
        <template #icon><NIcon><RefreshCw /></NIcon></template>
      </NButton>
    </div>
    <template v-else>
    <header class="sftp-header">
      <div class="path-row">
        <NButton quaternary circle size="small" class="path-tool" :disabled="!canGoUp" title="上一级目录" @click="goUp"><template #icon><NIcon><ArrowUp /></NIcon></template></NButton>
        <NButton quaternary circle size="small" class="path-tool" title="刷新目录" @click="refresh"><template #icon><NIcon><RefreshCw /></NIcon></template></NButton>
        <div class="path-divider" />
        <div v-if="!editingPath" class="breadcrumbs">
          <NBreadcrumb>
            <NBreadcrumbItem v-for="(crumb, index) in breadcrumbs" :key="crumb.path" :clickable="index < breadcrumbs.length - 1" @click="navigate(crumb.path)">
              <span class="crumb" :class="{ current: index === breadcrumbs.length - 1 }"><FolderOpen v-if="index === 0" :size="12" />{{ crumb.label }}</span>
            </NBreadcrumbItem>
          </NBreadcrumb>
          <NButton quaternary circle size="small" class="edit-path" title="输入路径跳转" @click="editingPath = true; pathInput = currentPath"><template #icon><NIcon><Pencil /></NIcon></template></NButton>
        </div>
        <div v-else class="path-edit">
          <NInput v-model:value="pathInput" size="small" autofocus placeholder="/var/log" @keyup.enter="submitPath" @keyup.esc="editingPath = false; pathInput = currentPath" />
          <NButton size="small" type="primary" @click="submitPath">跳转</NButton>
          <NButton size="small" @click="editingPath = false; pathInput = currentPath">取消</NButton>
        </div>
        <NButton quaternary circle size="small" class="path-tool bookmark-star" :class="{ favorited: currentBookmark }" :title="currentBookmark ? '取消收藏当前目录' : '收藏当前目录'" @click="toggleBookmark"><template #icon><NIcon><Star :fill="currentBookmark ? 'currentColor' : 'none'" /></NIcon></template></NButton>
        <NPopover v-model:show="bookmarkPopover" placement="bottom-end" trigger="click" style="width: 300px">
          <template #trigger><NButton quaternary circle size="small" class="path-tool" title="目录书签"><template #icon><NIcon><FileText /></NIcon></template></NButton></template>
          <div class="bookmark-panel">
            <div class="bookmark-head"><div><strong>常用目录</strong><small>{{ bookmarks.length }} 个书签</small></div><span>{{ host.name }}</span></div>
            <div v-if="!bookmarks.length" class="bookmark-empty">收藏当前目录后可一键直达。</div>
            <button v-for="bookmark in bookmarks" :key="bookmark.id" type="button" class="bookmark-row" @click="openBookmark(bookmark)">
              <FolderOpen :size="14" /><span><strong>{{ bookmark.name }}</strong><code>{{ bookmark.path }}</code></span>
              <i class="bookmark-remove" title="删除书签" @click.stop="removeBookmark(bookmark)"><X :size="12" /></i>
            </button>
          </div>
        </NPopover>
        <NButton quaternary circle size="small" class="path-tool" :class="{ 'search-active': searchOpen }" title="远端检索" @click="toggleSearchPanel"><template #icon><NIcon><Search /></NIcon></template></NButton>
        <span class="path-meta mono">{{ entries.length }} items</span>
      </div>
      <div class="action-row">
        <div class="location-copy"><span class="location-label">CURRENT DIRECTORY</span><code :title="currentPath">{{ currentPath || '/' }}</code></div>
        <div class="action-group">
          <label class="hidden-toggle"><NSwitch v-model:value="showHidden" size="small" /><span>隐藏文件</span></label><span class="action-divider" />
          <NButton size="small" :disabled="!loaded" @click="createFolder"><template #icon><NIcon><FolderPlus /></NIcon></template>新建文件夹</NButton>
          <NButton size="small" :disabled="!loaded || !selectedRows.length" @click="archiveSelected"><template #icon><NIcon><Archive /></NIcon></template>打包下载{{ selectedRows.length ? ` (${selectedRows.length})` : '' }}</NButton>
          <NButton size="small" :disabled="!loaded || preparingUpload" @click="triggerUpload"><template #icon><NIcon><Upload /></NIcon></template>上传文件</NButton>
          <NButton size="small" type="primary" :loading="preparingUpload" :disabled="!loaded" @click="triggerFolderUpload"><template #icon><NIcon><Upload /></NIcon></template>上传文件夹</NButton>
        </div>
      </div>
      <div v-if="searchOpen" class="sftp-search-row">
        <span class="search-scope-label">在 <code>{{ currentPath || '/' }}</code> 下检索</span>
        <NInput v-model:value="searchQuery" size="small" class="remote-search-input" placeholder="输入关键词" clearable @keyup.enter="runRemoteSearch"><template #prefix><NIcon><Search /></NIcon></template></NInput>
        <NSelect v-model:value="searchMode" size="small" class="search-mode-select" :options="searchModeOptions" />
        <NButton size="small" type="primary" :loading="searchLoading" @click="runRemoteSearch"><template #icon><NIcon><Search /></NIcon></template>检索</NButton>
        <NButton quaternary circle size="small" title="关闭检索" @click="searchOpen = false"><template #icon><NIcon><X /></NIcon></template></NButton>
      </div>
    </header>

    <div class="sftp-table-wrap" @contextmenu.prevent="onBlankContextMenu">
      <NDataTable
        size="small" remote class="sftp-table"
        :columns="columns" :data="entries" :loading="loading" :row-key="(row: SFTPEntry) => row.path"
        :row-props="rowProps" :checked-row-keys="selectedKeys" :scroll-x="narrowPane ? 300 : 450" :header-height="37"
        @update:checked-row-keys="onSelectionChange" @update:sorter="onSortChange"
      >
        <template #empty>
          <div class="sftp-empty">
            <template v-if="errorMessage"><div class="empty-icon error"><X :size="22" /></div><h4>目录读取失败</h4><p>{{ errorMessage }}</p><NButton size="small" @click="load(currentPath || '')"><template #icon><NIcon><RefreshCw /></NIcon></template>重试</NButton></template>
            <template v-else><div class="empty-icon"><FolderOpen :size="22" /></div><h4>这个目录是空的</h4><p>拖入文件或文件夹，或使用右上角的上传按钮。</p><NButton size="small" @click="triggerUpload"><template #icon><NIcon><Upload /></NIcon></template>上传文件</NButton></template>
          </div>
        </template>
      </NDataTable>
    </div>
    <footer class="sftp-footer">
      <div class="footer-left"><span><i class="status-dot" /> SFTP 已连接</span><span class="footer-divider" /><span class="mono">{{ currentPath || '/' }}</span><span class="footer-divider" /><span>{{ entries.length }} 个项目</span></div>
      <div class="footer-right"><span class="footer-hint">双击目录进入 · 拖拽文件夹自动还原结构</span><button type="button" class="transfer-toggle" :class="{ active: activeTransfers }" @click="transferOpen = !transferOpen"><Upload :size="12" />传输队列<span v-if="totalTransfers" class="transfer-count">{{ activeTransfers || totalTransfers }}</span></button></div>
    </footer>
    <TransferDrawer v-model="transferOpen" :host-id="host.id" />
    <NDropdown v-if="contextMenu.visible" trigger="manual" placement="bottom-start" :show="true" :x="contextMenu.x" :y="contextMenu.y" :options="contextOptions" @select="handleContextAction" @clickoutside="closeContextMenu" />
    <ChmodDialog v-model="chmodOpen" :host-id="host.id" :entry="chmodEntry" @saved="onChmodSaved" />
    <CrossTransferDialog v-model="crossOpen" :host="host" :entry="crossEntry" :current-path="currentPath" @started="onCrossTransferStarted" />
    <FilePreviewDialog v-model="previewOpen" :host-id="host.id" :entry="previewEntry" />
    <LogTailDialog v-model="tailOpen" :host-id="host.id" :entry="tailEntry" />

    <NDrawer v-model:show="searchDrawerOpen" placement="right" :width="540" class="sftp-search-drawer">
      <NDrawerContent :native-scrollbar="false" body-content-style="padding: 0; height: 100%;">
        <div class="remote-search-drawer">
          <header class="search-drawer-head"><div><span>REMOTE SEARCH</span><h3>{{ searchMode === 'filename' ? '按文件名检索' : '按内容检索' }}</h3><p><code>{{ searchQuery }}</code> · {{ searchResults.length }} 条结果</p></div><NButton quaternary circle size="small" @click="searchDrawerOpen = false"><template #icon><NIcon><X /></NIcon></template></NButton></header>
          <div v-if="searchError" class="search-drawer-error">{{ searchError }}</div>
          <div v-else-if="!searchResults.length" class="search-drawer-empty">没有匹配结果，可尝试更短的关键词。</div>
          <div v-else class="remote-result-list">
            <article v-for="result in searchResults" :key="`${result.path}:${result.line}`" class="remote-result">
              <button type="button" class="result-main" @click="openSearchResult(result)"><span class="result-icon" :class="{ dir: result.is_dir }"><FolderOpen v-if="result.is_dir" :size="14" /><FileText v-else :size="14" /></span><span class="result-copy"><code>{{ result.path }}</code><small v-if="result.line">第 {{ result.line }} 行</small><p v-if="result.preview">{{ result.preview }}</p></span></button>
              <div class="result-actions"><NButton v-if="result.is_dir" size="small" @click="openSearchResult(result)">打开目录</NButton><template v-else><NButton size="small" @click="locateSearchResult(result)">定位目录</NButton><NButton size="small" type="primary" @click="openSearchResult(result)">在线编辑</NButton></template></div>
            </article>
          </div>
        </div>
      </NDrawerContent>
    </NDrawer>

    <Transition name="drop"><div v-if="dragActive" class="drop-overlay"><div class="drop-card"><div class="drop-icon"><Upload :size="28" /></div><strong>{{ preparingUpload ? '正在读取文件夹结构…' : '释放以上传到当前目录' }}</strong><p>{{ currentPath || '/' }}</p><span>支持多层文件夹 · 自动还原目录结构</span></div></div></Transition>
    <div v-if="preparingUpload" class="prepare-indicator"><span class="loading-ring small" />正在扫描拖拽内容…</div>
    <input ref="fileInput" type="file" multiple hidden @change="onFilePicked" />
    <input ref="folderInput" type="file" webkitdirectory multiple hidden @change="onFolderPicked" />
    <FileEditorModal v-model="editorOpen" :host-id="host.id" :entry="editingEntry" :line="editorLine" @saved="onEditorSaved" />
    </template>
  </section>
</template>

<style scoped>
.sftp-shell { position: relative; flex: 1; min-width: 0; min-height: 0; display: flex; flex-direction: column; background: var(--ac-panel); border: 1px solid var(--ac-border); border-radius: 6px; overflow: hidden; color: var(--ac-text); }
/* Collapsed rail mirrors the command sidebar rail. */
.files-collapsed-rail { height: 100%; display: flex; flex-direction: column; align-items: center; padding: 10px 0; gap: 8px; background: var(--ac-panel-inset); }
.files-collapsed-rail .rail-button.expand { color: var(--ac-primary); }
.rail-icon { color: var(--ac-text-secondary); }
.rail-text { writing-mode: vertical-rl; letter-spacing: .2em; color: var(--ac-text-muted); font-size: 10px; }
.rail-count { color: var(--ac-text-secondary); font-size: 9px; }
.rail-spacer { flex: 1; }
.sftp-header { flex: 0 0 auto; border-bottom: 1px solid var(--ac-border); background: var(--ac-panel-raised); }
.path-row { height: 44px; display: flex; align-items: center; gap: 4px; padding: 0 12px; border-bottom: 1px solid var(--ac-border); }
.path-tool { flex: 0 0 27px; color: var(--ac-text-secondary); }
.path-tool:hover:not(:disabled) { color: var(--ac-primary); background: var(--ac-hover); }
.path-divider { width: 1px; height: 15px; background: var(--ac-border); margin: 0 5px; }
.breadcrumbs { flex: 1; min-width: 0; display: flex; align-items: center; gap: 2px; overflow-x: auto; scrollbar-width: none; }
.breadcrumbs::-webkit-scrollbar { display: none; }
.crumb { display: inline-flex; align-items: center; gap: 4px; color: var(--ac-text-secondary); font-family: var(--font-mono, monospace); font-size: 10px; cursor: pointer; }
.crumb:hover { color: var(--ac-primary); }
.crumb.current { color: var(--ac-text); font-weight: 600; cursor: default; }
.crumb svg { color: var(--ac-primary); }
.edit-path { flex: 0 0 24px; color: var(--ac-text-muted); }
.edit-path:hover { color: var(--ac-primary); }
.path-edit { flex: 1; display: flex; align-items: center; gap: 6px; }
.path-edit .n-input { max-width: 520px; font-family: var(--font-mono, monospace); font-size: 10px; }
.path-meta { flex: 0 0 auto; margin-left: 10px; color: var(--ac-text-muted); font-size: 8px; }
.action-row { min-height: 49px; padding: 9px 10px; display: flex; align-items: center; justify-content: space-between; gap: 14px; flex-wrap: wrap; }
.location-copy { min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.location-label { color: var(--ac-text-muted); font-family: var(--font-mono, monospace); font-size: 7px; letter-spacing: .12em; }
.location-copy code { max-width: 380px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text-secondary); font-family: var(--font-mono, monospace); font-size: 10px; }
.action-group { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.hidden-toggle { display: flex; align-items: center; gap: 6px; color: var(--ac-text-secondary); font-size: 10px; cursor: pointer; }
.action-divider { width: 1px; height: 16px; background: var(--ac-border); margin: 0 2px; }
.sftp-table-wrap { flex: 1; min-height: 0; position: relative; background: var(--ac-panel); }
.sftp-table { font-size: 11px; --n-td-color: var(--ac-panel); --n-th-color: var(--ac-panel-raised); --n-td-color-hover: var(--ac-hover); --n-border-color: var(--ac-border); --n-th-text-color: var(--ac-text-secondary); --n-td-text-color: var(--ac-text); }
.sftp-table :deep(.n-data-table-th) { font-size: 10px; font-weight: 600; }
.sftp-table :deep(.n-data-table-tr) { cursor: default; }
.file-cell { display: flex; align-items: center; gap: 8px; min-width: 0; padding-left: 3px; }
.file-cell.hidden { opacity: .62; }
.file-icon { width: 28px; height: 28px; flex: 0 0 28px; display: inline-flex; align-items: center; justify-content: center; border-radius: 6px; background: var(--ac-panel-raised); color: var(--ac-text-secondary); }
.file-icon.folder { color: var(--ac-primary); }
.file-icon.code { color: var(--ac-accent); }
.file-icon.config { color: var(--ac-warning); }
.file-icon.image { color: var(--ac-accent); }
.file-icon.link { color: var(--ac-text-secondary); }
.file-name { min-width: 0; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text); font-size: 11px; }
.narrow-pane .file-cell { flex-wrap: wrap; }
.narrow-pane .file-name { white-space: normal; word-break: break-all; line-height: 1.3; }
.file-name.clickable { cursor: pointer; }
.file-name.clickable:hover { color: var(--ac-primary); text-decoration: underline; text-underline-offset: 2px; }
.file-name.symlink { color: var(--ac-text-secondary); font-style: italic; }
.symlink-tag { flex: 0 0 auto; padding: 1px 4px; border-radius: 3px; background: var(--ac-panel-raised); color: var(--ac-text-secondary); font-family: var(--font-mono, monospace); font-size: 7px; }
.size-cell, .mode-cell, .time-cell { color: var(--ac-text-secondary); font-size: 9px; }
.mode-cell { color: var(--ac-text-muted); }
.file-actions { display: flex; align-items: center; gap: 2px; }
.file-actions :deep(.n-button) { color: var(--ac-text-secondary); }
.file-actions :deep(.n-button:hover) { color: var(--ac-primary); }
.more-button { width: 24px; }
.sftp-footer { flex: 0 0 31px; height: 31px; white-space: nowrap; overflow: hidden; padding: 0 12px; display: flex; align-items: center; justify-content: space-between; gap: 12px; border-top: 1px solid var(--ac-border); background: var(--ac-panel-raised); color: var(--ac-text-muted); font-size: 8px; }
.footer-left, .footer-right { display: flex; align-items: center; gap: 7px; min-width: 0; }
.footer-left .mono { max-width: 260px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.status-dot { display: inline-block; width: 5px; height: 5px; border-radius: 50%; background: var(--ac-success); }
.footer-divider { width: 1px; height: 8px; background: var(--ac-border); }
.transfer-toggle { display: inline-flex; align-items: center; gap: 5px; height: 22px; padding: 0 7px; border: 1px solid var(--ac-border); border-radius: 5px; background: var(--ac-panel); color: var(--ac-text-secondary); font-size: 9px; cursor: pointer; }
.transfer-toggle:hover, .transfer-toggle.active { border-color: var(--ac-primary); background: var(--ac-hover); color: var(--ac-primary); }
.transfer-count { min-width: 14px; height: 14px; display: inline-flex; align-items: center; justify-content: center; border-radius: 4px; background: var(--ac-primary); color: var(--ac-canvas); font-family: var(--font-mono, monospace); font-size: 8px; }
.sftp-empty { min-height: 230px; padding: 40px 20px; display: flex; flex-direction: column; align-items: center; justify-content: center; text-align: center; }
.empty-icon { width: 46px; height: 46px; display: flex; align-items: center; justify-content: center; margin-bottom: 11px; border-radius: 12px; background: var(--ac-panel-raised); border: 1px solid var(--ac-border); color: var(--ac-primary); }
.empty-icon.error { color: var(--ac-error); }
.sftp-empty h4 { margin: 0; color: var(--ac-text); font-size: 12px; font-weight: 600; }
.sftp-empty p { margin: 6px 0 13px; max-width: 350px; color: var(--ac-text-muted); font-size: 10px; line-height: 1.6; }
.loading-ring { width: 12px; height: 12px; border: 1.5px solid var(--ac-border); border-top-color: var(--ac-primary); border-radius: 50%; animation: spin .8s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
.drop-overlay { position: absolute; z-index: 20; inset: 7px; border-radius: 11px; border: 2px dashed var(--ac-primary); background: var(--ac-panel-raised); opacity: .96; backdrop-filter: blur(5px); display: flex; align-items: center; justify-content: center; pointer-events: none; }
.drop-card { text-align: center; }
.drop-icon { width: 58px; height: 58px; margin: 0 auto 13px; display: flex; align-items: center; justify-content: center; border-radius: 15px; background: var(--ac-hover); color: var(--ac-primary); }
.drop-card strong { display: block; color: var(--ac-text); font-size: 14px; font-weight: 650; }
.drop-card p { margin: 6px 0; color: var(--ac-primary); font-family: var(--font-mono, monospace); font-size: 10px; }
.drop-card span { color: var(--ac-text-secondary); font-size: 10px; }
.prepare-indicator { position: absolute; z-index: 22; right: 15px; bottom: 41px; display: flex; align-items: center; gap: 7px; padding: 7px 10px; border-radius: 7px; border: 1px solid var(--ac-border); background: var(--ac-panel-raised); color: var(--ac-text-secondary); font-size: 9px; }
.drop-enter-active, .drop-leave-active { transition: opacity .15s ease; }
.drop-enter-from, .drop-leave-to { opacity: 0; }
.bookmark-star.favorited { color: var(--ac-warning); }
.path-tool.search-active { background: var(--ac-hover); color: var(--ac-primary); }
.sftp-search-row { min-height: 42px; padding: 7px 12px; display: flex; align-items: center; gap: 7px; border-top: 1px solid var(--ac-border); background: var(--ac-panel); }
.search-scope-label { flex: 0 0 auto; color: var(--ac-text-secondary); font-size: 9px; }
.search-scope-label code { color: var(--ac-text); font-family: var(--font-mono, monospace); font-size: 9px; }
.remote-search-input { width: 230px; }
.search-mode-select { width: 108px; }
.bookmark-panel { margin: -2px; }
.bookmark-head { display: flex; align-items: flex-end; justify-content: space-between; margin-bottom: 7px; padding-bottom: 7px; border-bottom: 1px solid var(--ac-border); }
.bookmark-head strong { display: block; color: var(--ac-text); font-size: 11px; }
.bookmark-head small { display: block; margin-top: 2px; color: var(--ac-text-muted); font-size: 8px; }
.bookmark-head > span { color: var(--ac-text-muted); font-size: 9px; }
.bookmark-empty { padding: 22px 8px; color: var(--ac-text-muted); font-size: 10px; text-align: center; }
.bookmark-row { width: 100%; min-height: 38px; padding: 5px 6px; display: flex; align-items: center; gap: 8px; border: 0; border-radius: 6px; background: transparent; color: var(--ac-primary); text-align: left; cursor: pointer; }
.bookmark-row:hover { background: var(--ac-hover); }
.bookmark-row > span { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.bookmark-row strong { color: var(--ac-text); font-size: 10px; font-weight: 600; }
.bookmark-row code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text-muted); font-family: var(--font-mono, monospace); font-size: 8px; }
.bookmark-remove { width: 22px; height: 22px; display: inline-flex; align-items: center; justify-content: center; border-radius: 4px; color: var(--ac-text-muted); font-style: normal; }
.bookmark-remove:hover { background: var(--ac-hover); color: var(--ac-error); }
.remote-search-drawer { height: 100%; display: flex; flex-direction: column; padding: 18px; background: var(--ac-panel); color: var(--ac-text); }
.search-drawer-head { display: flex; justify-content: space-between; gap: 12px; padding-bottom: 13px; border-bottom: 1px solid var(--ac-border); }
.search-drawer-head > div > span { color: var(--ac-text-muted); font-family: var(--font-mono, monospace); font-size: 8px; letter-spacing: .1em; }
.search-drawer-head h3 { margin: 5px 0 3px; color: var(--ac-text); font-size: 16px; }
.search-drawer-head p { margin: 0; color: var(--ac-text-secondary); font-size: 9px; }
.search-drawer-head code { color: var(--ac-primary); font-family: var(--font-mono, monospace); }
.search-drawer-error { margin-top: 15px; padding: 11px; border-radius: 7px; border: 1px solid var(--ac-error); color: var(--ac-error); font-size: 10px; }
.search-drawer-empty { padding: 50px 10px; color: var(--ac-text-muted); font-size: 11px; text-align: center; }
.remote-result-list { flex: 1; min-height: 0; overflow-y: auto; padding-top: 7px; }
.remote-result { padding: 9px 5px; border-bottom: 1px solid var(--ac-border); }
.result-main { width: 100%; display: flex; gap: 9px; align-items: flex-start; border: 0; background: transparent; color: var(--ac-text); text-align: left; cursor: pointer; }
.result-icon { width: 27px; height: 27px; flex: 0 0 27px; display: inline-flex; align-items: center; justify-content: center; border-radius: 6px; background: var(--ac-panel-raised); color: var(--ac-text-secondary); }
.result-icon.dir { color: var(--ac-primary); }
.result-copy { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.result-copy code { color: var(--ac-text); font-family: var(--font-mono, monospace); font-size: 9px; word-break: break-all; }
.result-copy small { color: var(--ac-warning); font-size: 8px; }
.result-copy p { margin: 2px 0 0; overflow: hidden; color: var(--ac-text-secondary); font-family: var(--font-mono, monospace); font-size: 9px; line-height: 1.55; text-overflow: ellipsis; white-space: nowrap; }
.result-actions { display: flex; justify-content: flex-end; gap: 4px; margin-top: 4px; }
@media (max-width: 850px) { .location-copy, .footer-hint { display: none; } .action-row { justify-content: flex-end; } .footer-left .mono, .footer-left .footer-divider:nth-of-type(2) { display: none; } }
@media (max-width: 600px) { .path-meta, .hidden-toggle, .action-divider { display: none; } .sftp-footer { font-size: 7px; } }
</style>

<style>
.sftp-dialog-prompt p { margin: 0 0 10px; color: var(--ac-text-secondary); font-size: 12px; }
.sftp-dialog-validation { margin-top: 6px; color: var(--ac-error); font-size: 11px; }
</style>
