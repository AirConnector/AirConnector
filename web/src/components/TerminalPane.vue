<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebLinksAddon } from '@xterm/addon-web-links'
import { SearchAddon } from '@xterm/addon-search'
import {
  ArrowDown,
  ArrowUp,
  Close,
  Connection,
  DataAnalysis,
  RefreshRight,
  Search,
} from '@element-plus/icons-vue'
import { fetchAccessTicket, sshWebSocketURL } from '@/api/client'
import { useTerminalPrefsStore } from '@/stores/terminalPrefs'
import { copyText, readClipboard } from '@/utils/clipboard'
import { displayHost, formatBytes } from '@/utils/format'
import type { Host, OSInfo, SessionBackendMode, TerminalLinkState, TerminalLinkStatus, TerminalMetrics, TerminalSSHState } from '@/types'
import HostKeyMismatchDialog from '@/components/HostKeyMismatchDialog.vue'
import { registerDetachHandler, registerTerminalCloser } from '@/utils/sessionBridge'

const props = defineProps<{
  host: Host
  visible: boolean
  broadcast?: boolean
  sessionKey: string
  sessionId?: string
  attachTmux?: string
}>()

const emit = defineEmits<{
  osInfo: [info: OSInfo]
  status: [status: TerminalLinkStatus]
  data: [data: string]
  focus: []
  session: [sessionId: string]
  sessionOffset: [offset: string]
  sessionMeta: [meta: { mode: SessionBackendMode; tmuxName: string }]
}>()

type ToastState = { text: string; error: boolean } | null

const prefs = useTerminalPrefsStore()
const container = ref<HTMLDivElement>()
const searchInput = ref<HTMLInputElement>()
const wsState = ref<'connecting' | 'connected' | 'reconnecting' | 'failed'>('connecting')
const sshState = ref<TerminalSSHState>('reconnecting')
const sshAttempt = ref(0)
const statusMessage = ref('正在建立 SSH 连接…')
const everConnected = ref(false)
const inputPaused = ref(false)
const sessionMode = ref<SessionBackendMode>('raw')
const tmuxName = ref('')
const sessionMetaReady = ref(false)
const sessionEnded = ref(false)
const toast = ref<ToastState>(null)
const searchOpen = ref(false)
const searchTerm = ref('')
const searchCaseSensitive = ref(false)
const searchRegex = ref(false)
const searchResults = ref('')
const metrics = ref<TerminalMetrics | null>(null)
const metricsEnabled = ref(localStorage.getItem('airconnector.metrics.enabled') !== '0')
const pageVisible = ref(!document.hidden)
const networkOffline = ref(typeof navigator !== 'undefined' && navigator.onLine === false)
const currentSessionId = ref(props.sessionId || '')
const mismatchOpen = ref(false)
const mismatchExpected = ref('')
const mismatchActual = ref('')
const currentAttachTmux = ref(props.attachTmux || '')

let terminal: Terminal | null = null
let fitAddon: FitAddon | null = null
let searchAddon: SearchAddon | null = null
let socket: WebSocket | null = null
let resizeObserver: ResizeObserver | null = null
let fitFrame = 0
let pingTimer = 0
let toastTimer = 0
let manualClose = false
const exitReceived = ref(false)
let unregisterCloser: (() => void) | null = null
let unregisterDetacher: (() => void) | null = null
let pendingInput = ''
let offlineInput = ''
let inputGuardTimer = 0
let inputWindowActive = false
let reconnectTimer = 0
let autoReconnectAttempt = 0
let offsetTimer = 0
let lastOffset = 0n
const reconnectDelays = [300, 500, 1000, 2000, 4000, 5000]
const encoder = new TextEncoder()

const combinedState = computed<TerminalLinkState>(() => {
  if (sessionEnded.value || mismatchOpen.value || wsState.value === 'failed' || sshState.value === 'failed') return 'failed'
  if (wsState.value === 'connected' && sshState.value === 'connected') return 'connected'
  if (!everConnected.value && wsState.value === 'connecting') return 'connecting'
  return 'reconnecting'
})

const statusText = computed(() => {
  if (sessionEnded.value) return '远程会话已结束'
  if (mismatchOpen.value) return 'SSH 主机指纹已变更'
  if (sshState.value === 'failed') return '目标机连接超时'
  if (wsState.value === 'reconnecting') {
    return inputPaused.value ? '网络中断，已暂停输入' : '网络波动，重连中...'
  }
  if (sshState.value === 'reconnecting') {
    return `目标机重连中${sshAttempt.value ? ` (第 ${sshAttempt.value} 次)` : ''}...`
  }
  if (wsState.value === 'connected' && sshState.value === 'connected') return '已连接'
  if (wsState.value === 'failed') return '连接失败'
  return '连接中'
})

const statusTone = computed(() => {
  if (combinedState.value === 'failed') return 'failed'
  if (combinedState.value === 'connected') return 'connected'
  return 'reconnecting'
})

const canRetry = computed(() =>
  !mismatchOpen.value && (sshState.value === 'failed' || wsState.value === 'failed'),
)
const modeLabel = computed(() => {
  if (!sessionMetaReady.value) return ''
  if (sessionMode.value === 'tmux') return 'tmux 持久会话'
  if (sessionMode.value === 'screen') return 'screen 持久会话'
  return '普通会话'
})
const modeHint = computed(() =>
  sessionMode.value === 'raw'
    ? '目标机未安装 tmux/screen，断线后将自动重连并新建 Shell'
    : `会话托管于远端 ${sessionMode.value}${tmuxName.value ? ` · ${tmuxName.value}` : ''}`,
)

watch([combinedState, sshAttempt, statusMessage], () => {
  emit('status', {
    state: combinedState.value,
    wsState: wsState.value,
    sshState: sshState.value,
    attempt: sshAttempt.value,
    message: statusMessage.value,
  })
}, { immediate: true })

const endpoint = computed(() => displayHost(props.host.host, props.host.port))
const memPercent = computed(() => {
  if (!metrics.value || !metrics.value.mem_total_mb) return 0
  return Math.round((metrics.value.mem_used_mb / metrics.value.mem_total_mb) * 100)
})

function loadTone(value: number): string {
  if (value >= 2) return 'danger'
  if (value >= 1) return 'warn'
  return 'ok'
}

function percentTone(value: number): string {
  if (value >= 90) return 'danger'
  if (value >= 75) return 'warn'
  return 'ok'
}

function writeSystemMessage(message: string, color = '33') {
  terminal?.write(`\r\n\x1b[${color}m[AirConnector] ${message}\x1b[0m\r\n`)
}

function showToast(text: string, error = false) {
  toast.value = { text, error }
  window.clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => {
    toast.value = null
  }, 2600)
}

function safeFit() {
  if (!props.visible || !fitAddon || !container.value) return
  if (container.value.clientWidth < 20 || container.value.clientHeight < 20) return
  try {
    fitAddon.fit()
  } catch {
    // The pane can briefly report zero dimensions during tab transitions.
  }
}

function scheduleFit() {
  cancelAnimationFrame(fitFrame)
  fitFrame = requestAnimationFrame(() => {
    safeFit()
    if (props.visible) terminal?.focus()
  })
}

function sendControl(payload: Record<string, unknown>) {
  if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify(payload))
}

function sendResize() {
  if (!terminal) return
  sendControl({ type: 'resize', cols: terminal.cols, rows: terminal.rows })
}

function sendMetricsToggle(enabled: boolean) {
  sendControl({ type: 'metrics_toggle', enabled })
}

function isWritable() {
  return Boolean(socket && socket.readyState === WebSocket.OPEN && wsState.value === 'connected' && sshState.value === 'connected')
}

function publishOffset(force = false) {
  const value = String(lastOffset)
  if (force) {
    window.clearTimeout(offsetTimer)
    offsetTimer = 0
    emit('sessionOffset', value)
    return
  }
  if (offsetTimer) return
  offsetTimer = window.setTimeout(() => {
    offsetTimer = 0
    emit('sessionOffset', String(lastOffset))
  }, 500)
}

function flushOffset() {
  publishOffset(true)
}

function beginInputGuard() {
  if (!everConnected.value || inputWindowActive || inputPaused.value) return
  offlineInput = ''
  inputPaused.value = false
  inputWindowActive = true
  window.clearTimeout(inputGuardTimer)
  inputGuardTimer = window.setTimeout(() => {
    inputWindowActive = false
    offlineInput = ''
    inputPaused.value = true
    statusMessage.value = '网络中断，已暂停输入'
  }, 3000)
}

function flushInputOnOpen() {
  window.clearTimeout(inputGuardTimer)
  inputGuardTimer = 0
  inputWindowActive = false
  inputPaused.value = false
  const queued = pendingInput + offlineInput
  pendingInput = ''
  offlineInput = ''
  if (!queued || !socket || socket.readyState !== WebSocket.OPEN) return
  try {
    socket.send(encoder.encode(queued))
  } catch {
    // The connection can close between onopen and this flush.
  }
}

function sendInput(data: string) {
  // navigator.onLine can go false while the existing WebSocket remains OPEN;
  // Chromium may buffer writes and deliver them after the network returns.
  // Apply the same grace/guard policy even when the socket has not closed yet.
  if (networkOffline.value) {
    if (!everConnected.value) {
      if (pendingInput.length + data.length <= 64 * 1024) pendingInput += data
      return
    }
    if (inputWindowActive && !inputPaused.value) {
      if (offlineInput.length + data.length <= 4096) offlineInput += data
      return
    }
    if (inputPaused.value) return
  }
  if (socket?.readyState === WebSocket.OPEN && wsState.value === 'connected' && sshState.value === 'connected') {
    socket.send(encoder.encode(data))
    return
  }
  if (!everConnected.value) {
    if (pendingInput.length + data.length <= 64 * 1024) pendingInput += data
    return
  }
  if (inputWindowActive && wsState.value === 'reconnecting') {
    if (offlineInput.length + data.length <= 4096) offlineInput += data
    return
  }
  if (wsState.value === 'reconnecting' && inputPaused.value) return
  // While link B is reconnecting, link A is still up but the remote PTY has no
  // stdin. Dropping input is safer than replaying blind keystrokes later.
}

function scheduleReconnect() {
  if (manualClose || exitReceived.value || mismatchOpen.value) return
  if (reconnectTimer) return
  const delay = reconnectDelays[Math.min(autoReconnectAttempt, reconnectDelays.length - 1)]
  autoReconnectAttempt += 1
  reconnectTimer = window.setTimeout(() => {
    reconnectTimer = 0
    connect(true)
  }, delay)
}

function startReconnect() {
  if (manualClose || exitReceived.value || mismatchOpen.value) return
  if (everConnected.value) beginInputGuard()
  wsState.value = 'reconnecting'
  statusMessage.value = inputPaused.value ? '网络中断，已暂停输入' : '网络波动，重连中...'
  scheduleReconnect()
}

function connect(auto = false) {
  void connectWithTicket(auto)
}

async function connectWithTicket(auto = false) {
  if (!terminal || manualClose) return
  if (socket && (socket.readyState === WebSocket.CONNECTING)) return
  window.clearTimeout(reconnectTimer)
  reconnectTimer = 0
  if (socket) {
    const previous = socket
    socket = null
    previous.onclose = null
    try {
      previous.close()
    } catch {
      // Already closed.
    }
  }
  wsState.value = auto ? 'reconnecting' : (everConnected.value ? 'reconnecting' : 'connecting')
  statusMessage.value = auto
    ? (inputPaused.value ? '网络中断，已暂停输入' : '网络波动，重连中...')
    : (everConnected.value ? '正在恢复 SSH 链路…' : '正在建立 SSH 连接…')

  const params = new URLSearchParams({
    cols: String(terminal.cols || 120),
    rows: String(terminal.rows || 36),
    last_offset: String(lastOffset),
  })
  if (currentSessionId.value) params.set('session_id', currentSessionId.value)
  if (currentAttachTmux.value) params.set('attach_tmux', currentAttachTmux.value)

  let current: WebSocket
  try {
    // The long-lived JWT never enters the URL: exchange it for a single-use
    // 2-minute ticket right before opening the WebSocket.
    const ticket = await fetchAccessTicket()
    current = new WebSocket(sshWebSocketURL(props.host.id, params, ticket))
    socket = current
  } catch {
    wsState.value = 'failed'
    statusMessage.value = '无法创建 WebSocket 连接'
    writeSystemMessage('无法创建 WebSocket 连接', '31')
    return
  }
  current.binaryType = 'arraybuffer'

  current.onopen = () => {
    if (socket !== current) return
    window.clearTimeout(reconnectTimer)
    reconnectTimer = 0
    autoReconnectAttempt = 0
    everConnected.value = true
    wsState.value = 'connected'
    statusMessage.value = 'SSH 会话已连接'
    flushInputOnOpen()
    terminal?.focus()
    sendResize()
    sendMetricsToggle(props.visible && pageVisible.value && metricsEnabled.value)
    window.clearInterval(pingTimer)
    pingTimer = window.setInterval(() => {
      if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: 'ping' }))
    }, 25_000)
  }

  current.onmessage = (event) => {
    if (socket !== current) return
    if (event.data instanceof ArrayBuffer) {
      const buffer = event.data
      if (buffer.byteLength < 8) return
      const view = new DataView(buffer)
      lastOffset = view.getBigUint64(0, false)
      const payload = new Uint8Array(buffer, 8)
      if (payload.length > 0) terminal?.write(payload)
      publishOffset()
      return
    }
    if (typeof event.data !== 'string') return
    try {
      const message = JSON.parse(event.data) as {
        type: string
        message?: string
        os_name?: string
        os_version?: string
        pretty_name?: string
        load?: number[]
        mem_used_mb?: number
        mem_total_mb?: number
        disk_percent?: number
        session_id?: string
        mode?: SessionBackendMode
        tmux_name?: string
        state?: string
        attempt?: number
        expected?: string
        actual?: string
      }
      if (message.type === 'session_meta' && message.session_id) {
        currentSessionId.value = message.session_id
        currentAttachTmux.value = ''
        sessionMode.value = message.mode || 'raw'
        tmuxName.value = message.tmux_name || ''
        sessionMetaReady.value = true
        sessionEnded.value = false
        emit('session', message.session_id)
        emit('sessionMeta', { mode: sessionMode.value, tmuxName: tmuxName.value })
      } else if (message.type === 'ssh_state') {
        if (message.state === 'connected') {
          sshState.value = 'connected'
          sshAttempt.value = 0
          statusMessage.value = message.message || '目标服务器连接已恢复'
        } else if (message.state === 'failed') {
          sshState.value = 'failed'
          sshAttempt.value = message.attempt || sshAttempt.value
          statusMessage.value = message.message || '目标服务器重连超时'
          metrics.value = null
        } else {
          sshState.value = 'reconnecting'
          sshAttempt.value = message.attempt || 0
          statusMessage.value = message.message || '目标机重连中...'
          metrics.value = null
        }
      } else if (message.type === 'buffer_reset') {
        terminal?.reset()
        lastOffset = 0n
        publishOffset(true)
      } else if (message.type === 'host_key_mismatch') {
        mismatchExpected.value = message.expected || ''
        mismatchActual.value = message.actual || ''
        mismatchOpen.value = true
        wsState.value = 'failed'
        sshState.value = 'failed'
        currentSessionId.value = ''
        emit('session', '')
        statusMessage.value = 'SSH 主机指纹已变更，等待安全确认'
      } else if (message.type === 'os_info' && message.os_name) {
        emit('osInfo', {
          os_name: message.os_name || '',
          os_version: message.os_version || '',
          pretty_name: message.pretty_name || '',
        })
      } else if (message.type === 'metrics') {
        metrics.value = {
          load: message.load || [],
          mem_used_mb: Number(message.mem_used_mb || 0),
          mem_total_mb: Number(message.mem_total_mb || 0),
          disk_percent: Number(message.disk_percent || 0),
        }
      } else if (message.type === 'error') {
        statusMessage.value = message.message || 'SSH 连接失败'
        writeSystemMessage(statusMessage.value, '31')
      } else if (message.type === 'exit') {
        exitReceived.value = true
        sessionEnded.value = true
        wsState.value = 'failed'
        currentSessionId.value = ''
        currentAttachTmux.value = ''
        lastOffset = 0n
        emit('session', '')
        publishOffset(true)
        statusMessage.value = message.message || '远程会话已结束'
        writeSystemMessage(statusMessage.value, '33')
        window.clearTimeout(reconnectTimer)
        window.clearTimeout(inputGuardTimer)
      }
    } catch {
      // Ignore malformed control frames from the network.
    }
  }

  current.onerror = () => {
    if (socket !== current) return
    statusMessage.value = 'WebSocket 连接异常，正在尝试恢复'
  }

  current.onclose = (event) => {
    if (socket !== current) return
    window.clearInterval(pingTimer)
    metrics.value = null
    if (manualClose || exitReceived.value || mismatchOpen.value) return
    if (event.code === 4001 || event.code === 4003 || event.code === 1008) {
      wsState.value = 'failed'
      sshState.value = 'failed'
      statusMessage.value = event.code === 1008
        ? 'SSH 主机指纹校验失败'
        : '登录状态或会话权限已失效'
      return
    }
    startReconnect()
  }
}

function triggerImmediateReconnect() {
  if (manualClose || wsState.value !== 'reconnecting') return
  window.clearTimeout(reconnectTimer)
  reconnectTimer = 0
  connect(true)
}

function reconnect() {
  if (!terminal) return
  manualClose = false
  exitReceived.value = false
  sessionEnded.value = false
  if (socket) {
    const previous = socket
    socket = null
    previous.onclose = null
    try {
      previous.close()
    } catch {
      // Already closed.
    }
  }
  wsState.value = everConnected.value ? 'reconnecting' : 'connecting'
  statusMessage.value = '正在重新连接 SSH 链路…'
  connect(false)
}

function retryLink() {
  if (socket?.readyState === WebSocket.OPEN && sshState.value === 'failed') {
    sendControl({ type: 'retry_ssh' })
    sshState.value = 'reconnecting'
    sshAttempt.value = 0
    statusMessage.value = '正在重新建立目标机连接…'
    return
  }
  reconnect()
}

async function copySelection(silent = false) {
  if (!terminal) return
  const selection = terminal.getSelection()
  if (!selection) return
  const ok = await copyText(selection)
  if (!silent) {
    if (ok) showToast(`已复制 ${selection.length} 个字符`)
    else showToast('复制失败，请使用 Ctrl+Shift+C', true)
  }
}

async function pasteClipboard() {
  try {
    const text = await readClipboard()
    if (text) {
      terminal?.paste(text)
      terminal?.focus()
    }
  } catch {
    showToast('无法读取剪贴板。请使用 Shift+Insert / Ctrl+Shift+V，或通过 HTTPS 访问。', true)
  }
}

function onMouseUp(event: MouseEvent) {
  if (event.button !== 0 || !terminal?.hasSelection()) return
  window.setTimeout(() => {
    void copySelection()
  }, 0)
}

function onContextMenu(event: MouseEvent) {
  event.preventDefault()
  event.stopPropagation()
  void pasteClipboard()
}

function notifyFocus() {
  emit('focus')
}

function searchOptions() {
  return {
    caseSensitive: searchCaseSensitive.value,
    regex: searchRegex.value,
    decorations: {
      matchBackground: '#4e4520',
      matchBorder: '#d8b85f',
      matchOverviewRuler: '#d8b85f',
      activeMatchBackground: '#8d712c',
      activeMatchBorder: '#ffe08a',
      activeMatchColorOverviewRuler: '#ffe08a',
    },
  }
}

function performSearch(backward = false) {
  if (!searchAddon) return
  if (!searchTerm.value) {
    searchAddon.clearDecorations()
    searchResults.value = ''
    return
  }
  try {
    if (backward) searchAddon.findPrevious(searchTerm.value, searchOptions())
    else searchAddon.findNext(searchTerm.value, searchOptions())
  } catch {
    searchResults.value = '正则无效'
  }
}

function toggleSearch() {
  searchOpen.value = !searchOpen.value
  if (searchOpen.value) {
    const selected = terminal?.getSelection()
    if (selected) searchTerm.value = selected
    nextTick(() => {
      searchInput.value?.focus()
      searchInput.value?.select()
      if (searchTerm.value) performSearch()
    })
  } else {
    closeSearch()
  }
}

function closeSearch() {
  searchOpen.value = false
  searchAddon?.clearDecorations()
  searchResults.value = ''
  terminal?.focus()
}

function exportLog() {
  if (!terminal) return
  const buffer = terminal.buffer.active
  const lines: string[] = []
  for (let index = 0; index < buffer.length; index += 1) {
    lines.push(buffer.getLine(index)?.translateToString(true) || '')
  }
  const text = lines.join('\n').replace(/\n+$/, '\n')
  const now = new Date()
  const pad = (value: number) => String(value).padStart(2, '0')
  const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
  const safeHost = props.host.name.replace(/[\\/:*?"<>|\s]+/g, '_').replace(/^_+|_+$/g, '') || 'terminal'
  const blob = new Blob([text], { type: 'text/plain;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${safeHost}-${stamp}.log`
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 30_000)
  showToast(`已导出 ${buffer.length} 行终端日志`)
}

function stopClientTimers() {
  window.clearInterval(pingTimer)
  pingTimer = 0
  window.clearTimeout(reconnectTimer)
  reconnectTimer = 0
  window.clearTimeout(inputGuardTimer)
  inputGuardTimer = 0
}

function closeSession() {
  manualClose = true
  stopClientTimers()
  const activeSocket = socket
  socket = null
  if (activeSocket?.readyState === WebSocket.OPEN) {
    try {
      activeSocket.send(JSON.stringify({ type: 'close' }))
    } catch {
      // The socket may already be closing.
    }
    activeSocket.close(1000, 'tab closed')
  } else {
    activeSocket?.close()
  }
  currentSessionId.value = ''
  currentAttachTmux.value = ''
  pendingInput = ''
  offlineInput = ''
  lastOffset = 0n
  emit('session', '')
  publishOffset(true)
}

function detachSession() {
  manualClose = true
  stopClientTimers()
  const activeSocket = socket
  socket = null
  if (activeSocket?.readyState === WebSocket.OPEN) {
    try {
      activeSocket.send(JSON.stringify({ type: 'detach' }))
    } catch {
      // The socket may already be closing.
    }
    activeSocket.close(1000, 'detached')
  } else {
    activeSocket?.close()
  }
  currentSessionId.value = ''
  currentAttachTmux.value = ''
  pendingInput = ''
  offlineInput = ''
  lastOffset = 0n
  emit('session', '')
  publishOffset(true)
}

function onHostKeyTrusted() {
  mismatchOpen.value = false
  mismatchExpected.value = ''
  mismatchActual.value = ''
  currentSessionId.value = ''
  currentAttachTmux.value = ''
  lastOffset = 0n
  terminal?.reset()
  publishOffset(true)
  manualClose = false
  exitReceived.value = false
  sessionEnded.value = false
  wsState.value = 'connecting'
  statusMessage.value = '正在建立新的 SSH 连接…'
  connect(false)
}

function toggleMetrics() {
  metricsEnabled.value = !metricsEnabled.value
  localStorage.setItem('airconnector.metrics.enabled', metricsEnabled.value ? '1' : '0')
  if (!metricsEnabled.value) metrics.value = null
  sendMetricsToggle(metricsEnabled.value && props.visible && pageVisible.value)
}

function attachTerminalEvents() {
  if (!terminal) return
  terminal.attachCustomKeyEventHandler((event) => {
    if (event.type !== 'keydown') return true
    const modifier = event.ctrlKey || event.metaKey
    if (modifier && event.shiftKey && event.code === 'KeyC') {
      event.preventDefault()
      void copySelection()
      return false
    }
    if (modifier && event.shiftKey && event.code === 'KeyV') {
      event.preventDefault()
      void pasteClipboard()
      return false
    }
    if (modifier && event.shiftKey && event.code === 'KeyF') {
      event.preventDefault()
      toggleSearch()
      return false
    }
    if (modifier && event.code === 'KeyK') {
      event.preventDefault()
      window.dispatchEvent(new CustomEvent('airconnector:open-palette'))
      return false
    }
    if (event.key === 'Escape' && searchOpen.value) {
      event.preventDefault()
      closeSearch()
      return false
    }
    return true
  })
}

function applyPrefs() {
  if (!terminal) return
  terminal.options.fontSize = prefs.fontSize
  terminal.options.theme = { ...prefs.theme }
  scheduleFit()
}

function createTerminal() {
  if (!container.value) return
  terminal = new Terminal({
    fontFamily: '"JetBrains Mono", "SFMono-Regular", "Cascadia Code", "Noto Sans Mono CJK SC", "Noto Sans CJK SC", Menlo, Consolas, monospace',
    fontSize: prefs.fontSize,
    lineHeight: 1.22,
    letterSpacing: 0,
    cursorBlink: true,
    cursorStyle: 'bar',
    cursorWidth: 2,
    scrollback: 8000,
    allowTransparency: true,
    allowProposedApi: true,
    macOptionIsMeta: true,
    rightClickSelectsWord: false,
    theme: { ...prefs.theme },
  })

  fitAddon = new FitAddon()
  searchAddon = new SearchAddon()
  terminal.loadAddon(fitAddon)
  terminal.loadAddon(searchAddon)
  terminal.loadAddon(
    new WebLinksAddon((event, uri) => {
      event.preventDefault()
      window.open(uri, '_blank', 'noopener,noreferrer')
    }),
  )
  searchAddon.onDidChangeResults(({ resultIndex, resultCount }) => {
    searchResults.value = resultCount > 0 ? (resultIndex >= 0 ? `${resultIndex + 1}/${resultCount}` : `${resultCount}+`) : '0/0'
  })
  terminal.open(container.value)
  attachTerminalEvents()

  terminal.onData((data) => {
    if (props.broadcast) emit('data', data)
    else sendInput(data)
  })
  terminal.onResize(() => sendResize())

  terminal.write(
    '\x1b[38;2;46;211;182m╭─ AirConnector secure gateway\x1b[0m\r\n' +
      `\x1b[38;2;88;115;134m│\x1b[0m 正在连接 \x1b[38;2;200;225;236m${props.host.username}@${endpoint.value}\x1b[0m\r\n` +
      '\x1b[38;2;88;115;134m╰─ 正在分配 PTY 与认证凭据…\x1b[0m\r\n\r\n',
  )

  resizeObserver = new ResizeObserver(() => scheduleFit())
  resizeObserver.observe(container.value)
  requestAnimationFrame(() => {
    safeFit()
    connect()
  })
}

watch(
  () => props.visible,
  (visible) => {
    sendMetricsToggle(visible && pageVisible.value && metricsEnabled.value)
    if (!visible) return
    scheduleFit()
    setTimeout(scheduleFit, 80)
  },
)

watch(pageVisible, (visible) => {
  sendMetricsToggle(visible && props.visible && metricsEnabled.value)
})

function onVisibilityChange() {
  pageVisible.value = !document.hidden
  if (document.hidden) flushOffset()
  else if (wsState.value === 'reconnecting') triggerImmediateReconnect()
}

function onOffline() {
  networkOffline.value = true
  if (manualClose || exitReceived.value || mismatchOpen.value) return
  if (everConnected.value) beginInputGuard()
  if (wsState.value === 'connected') {
    wsState.value = 'reconnecting'
    statusMessage.value = '网络中断，正在等待网络恢复…'
  }
}

function onOnline() {
  networkOffline.value = false
  triggerImmediateReconnect()
}

function onPageHide() {
  flushOffset()
}


watch(
  () => props.host.id,
  () => {
    if (currentSessionId.value) closeSession()
    currentSessionId.value = ''
    currentAttachTmux.value = ''
    lastOffset = 0n
    sessionMetaReady.value = false
    terminal?.reset()
    reconnect()
  },
)

watch(
  [() => prefs.fontSize, () => prefs.themeName],
  () => applyPrefs(),
)

onMounted(() => {
  createTerminal()
  unregisterCloser = registerTerminalCloser(props.sessionKey, closeSession)
  unregisterDetacher = registerDetachHandler(props.sessionKey, detachSession)
  void document.fonts?.ready.then(() => scheduleFit())
  window.addEventListener('focus', scheduleFit)
  window.addEventListener('online', onOnline)
  window.addEventListener('offline', onOffline)
  window.addEventListener('pagehide', onPageHide)
  document.addEventListener('visibilitychange', onVisibilityChange)
})

onBeforeUnmount(() => {
  manualClose = true
  flushOffset()
  stopClientTimers()
  window.clearTimeout(toastTimer)
  window.clearTimeout(offsetTimer)
  cancelAnimationFrame(fitFrame)
  window.removeEventListener('focus', scheduleFit)
  window.removeEventListener('online', onOnline)
  window.removeEventListener('offline', onOffline)
  window.removeEventListener('pagehide', onPageHide)
  document.removeEventListener('visibilitychange', onVisibilityChange)
  unregisterCloser?.()
  unregisterCloser = null
  unregisterDetacher?.()
  unregisterDetacher = null
  pendingInput = ''
  offlineInput = ''
  resizeObserver?.disconnect()
  sendMetricsToggle(false)
  socket?.close()
  terminal?.dispose()
  socket = null
  terminal = null
  fitAddon = null
  searchAddon = null
})

defineExpose({
  sendCommand(content: string) {
    const normalized = content.trimEnd()
    if (!normalized) return
    terminal?.focus()
    sendInput(`${normalized}\r`)
  },
  sendRaw(data: string) {
    sendInput(data)
  },
  focus() {
    terminal?.focus()
  },
  fit: scheduleFit,
  reconnect,
  closeSession,
  detachSession,
  isWritable,
})
</script>


<template>
  <div class="terminal-shell" :class="{ 'broadcasting': broadcast }">
    <Transition name="search-panel">
      <div
        v-if="searchOpen"
        class="terminal-search"
        @mousedown.stop
        @click.stop
        @keydown.esc.stop.prevent="closeSearch"
      >
        <el-icon class="search-leading"><Search /></el-icon>
        <input
          ref="searchInput"
          v-model="searchTerm"
          class="search-input"
          type="text"
          placeholder="搜索终端历史"
          autocomplete="off"
          spellcheck="false"
          @input="performSearch()"
          @keydown.enter.prevent="performSearch($event.shiftKey)"
          @keydown.esc.prevent="closeSearch"
        />
        <span class="search-count">{{ searchResults }}</span>
        <button
          type="button"
          class="search-option"
          :class="{ active: searchCaseSensitive }"
          title="区分大小写"
          @click="searchCaseSensitive = !searchCaseSensitive; performSearch()"
        >
          Aa
        </button>
        <button
          type="button"
          class="search-option mono"
          :class="{ active: searchRegex }"
          title="使用正则表达式"
          @click="searchRegex = !searchRegex; performSearch()"
        >
          .*
        </button>
        <span class="search-divider" />
        <button type="button" class="search-nav" title="上一个" @click="performSearch(true)">
          <el-icon><ArrowUp /></el-icon>
        </button>
        <button type="button" class="search-nav" title="下一个" @click="performSearch(false)">
          <el-icon><ArrowDown /></el-icon>
        </button>
        <button type="button" class="search-close" title="关闭搜索" @click="closeSearch">
          <el-icon><Close /></el-icon>
        </button>
      </div>
    </Transition>

    <button v-if="!searchOpen" type="button" class="terminal-export" title="导出终端日志" @click="exportLog">
      <el-icon><Download /></el-icon>
      <span>导出日志</span>
    </button>

    <div
      ref="container"
      class="terminal-host"
      @mouseup="onMouseUp"
      @contextmenu="onContextMenu"
      @mousedown="notifyFocus"
      @focusin="notifyFocus"
    />

    <Transition name="toast">
      <div v-if="toast" class="term-toast" :class="{ error: toast.error }">{{ toast.text }}</div>
    </Transition>

    <div v-if="metricsEnabled" class="metrics-strip">
      <span class="metrics-label"><i /> METRICS</span>
      <span class="metric" :class="loadTone(metrics?.load?.[0] || 0)">
        <b>LOAD</b>
        <span v-if="metrics?.load?.length" class="mono">
          {{ metrics.load.map((item) => item.toFixed(2)).join(' / ') }}
        </span>
        <span v-else class="mono">—</span>
      </span>
      <span class="metric" :class="percentTone(memPercent)">
        <b>MEM</b>
        <span class="mono">
          {{ metrics ? `${formatBytes(metrics.mem_used_mb * 1024 * 1024)} / ${formatBytes(metrics.mem_total_mb * 1024 * 1024)}` : '—' }}
        </span>
      </span>
      <span class="metric" :class="percentTone(metrics?.disk_percent || 0)">
        <b>DISK</b>
        <span class="mono">{{ metrics ? `${metrics.disk_percent}%` : '—' }}</span>
      </span>
      <button type="button" class="metrics-hide" title="隐藏状态条" @click="toggleMetrics">
        <el-icon><Close /></el-icon>
      </button>
    </div>

    <footer class="terminal-status">
      <div class="status-left">
        <span class="connection-dot" :class="statusTone" />
        <span class="status-label" :title="statusMessage">{{ statusText }}</span>
        <button v-if="canRetry" type="button" class="inline-retry" @click="retryLink">
          <el-icon><RefreshRight /></el-icon>
          重试
        </button>
        <span v-if="modeLabel" class="session-mode-badge" :class="sessionMode" :title="modeHint">{{ modeLabel }}</span>
        <span class="status-divider" />
        <span class="endpoint mono">{{ endpoint }}</span>
        <span class="status-divider" />
        <span class="session-user">{{ host.username }}</span>
      </div>
      <div class="status-right">
        <span class="shortcut-hint"><kbd>Ctrl</kbd><kbd>Shift</kbd><kbd>F</kbd> 搜索</span>
        <span class="status-divider" />
        <span class="shortcut-hint"><kbd>Ctrl</kbd><kbd>K</kbd> 命令</span>
        <span class="status-divider" />
        <button
          type="button"
          class="metrics-toggle"
          :class="{ active: metricsEnabled }"
          :title="metricsEnabled ? '隐藏状态监控' : '显示状态监控'"
          @click="toggleMetrics"
        >
          <el-icon><DataAnalysis /></el-icon>
          {{ metricsEnabled ? '监控开启' : '监控' }}
        </button>
        <span class="status-divider" />
        <span>选中即复制 · 右键粘贴</span>
        <span class="reconnect-index mono" :class="statusTone" :title="`链路 A：${wsState}；链路 B：${sshState}`">A/B</span>
      </div>
    </footer>

    <HostKeyMismatchDialog
      v-model="mismatchOpen"
      :host-id="host.id"
      :host-name="host.name"
      :expected="mismatchExpected"
      :actual="mismatchActual"
      @trusted="onHostKeyTrusted"
    />
  </div>
</template>

<style scoped>
.terminal-shell {
  position: relative;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  background: #08131f;
  border-radius: 12px;
  overflow: hidden;
  border: 1px solid #102538;
  box-shadow:
    0 18px 48px rgba(7, 19, 31, 0.15),
    inset 0 1px rgba(255, 255, 255, 0.025);
}

.terminal-export {
  position: absolute;
  z-index: 6;
  top: 9px;
  right: 11px;
  height: 25px;
  padding: 0 8px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid #1d3a4b;
  border-radius: 5px;
  background: rgba(10, 27, 40, 0.86);
  color: #6f91a3;
  font-family: var(--font-mono);
  font-size: 7.5px;
  cursor: pointer;
  backdrop-filter: blur(5px);
}

.terminal-export:hover {
  border-color: #2d5d64;
  color: #7ed7c8;
}

.terminal-host {
  flex: 1;
  min-height: 0;
  padding: 12px 13px 5px 15px;
  background:
    radial-gradient(circle at 65% 0%, rgba(25, 185, 161, 0.035), transparent 38%),
    #08131f;
}

.terminal-host :deep(.xterm) {
  height: 100%;
}

.terminal-host :deep(.xterm-viewport) {
  background-color: transparent !important;
}

.terminal-host :deep(.xterm-screen) {
  padding-bottom: 4px;
}

.terminal-status {
  height: 33px;
  flex: 0 0 33px;
  padding: 0 13px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-top: 1px solid #10283a;
  background: #0a1825;
  color: #5f7c8f;
  font-family: var(--font-mono);
  font-size: 8.5px;
  user-select: none;
}

.status-left,
.status-right {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.connection-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #e3ae52;
  box-shadow: 0 0 0 3px rgba(227, 174, 82, 0.08);
}

.connection-dot.connected {
  background: #2ed3b6;
  box-shadow: 0 0 0 3px rgba(46, 211, 182, 0.09);
}

.connection-dot.reconnecting {
  background: #e3ae52;
  animation: connection-breathe 1.2s ease-in-out infinite;
}

.connection-dot.failed {
  background: #ef6c74;
  box-shadow: 0 0 0 3px rgba(239, 108, 116, 0.09);
}

@keyframes connection-breathe {
  50% { opacity: .35; box-shadow: 0 0 0 4px rgba(227, 174, 82, .12); }
}

.status-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.inline-retry {
  height: 18px;
  padding: 0 5px;
  display: inline-flex;
  align-items: center;
  gap: 2px;
  border: 1px solid rgba(239, 108, 116, .35);
  border-radius: 4px;
  background: rgba(239, 108, 116, .1);
  color: #f0a1a6;
  font-size: 7.5px;
  cursor: pointer;
}

.inline-retry:hover {
  background: rgba(239, 108, 116, .2);
}

.session-mode-badge {
  flex: 0 0 auto;
  padding: 2px 4px;
  border-radius: 3px;
  background: #102c28;
  color: #4cb4a1;
  font-size: 7px;
}

.session-mode-badge.raw {
  background: #222b34;
  color: #8b9ba6;
}

.session-mode-badge.screen {
  background: #2b281d;
  color: #baa163;
}

.status-label {
  color: #8ca7b8;
}

.endpoint {
  color: #88a4b6;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.session-user {
  color: #54778c;
}

.status-divider {
  width: 1px;
  height: 10px;
  background: #1b3446;
}

.shortcut-hint {
  display: flex;
  align-items: center;
  gap: 2px;
}

kbd {
  padding: 1px 3px;
  border-radius: 3px;
  border: 1px solid #1d3a4d;
  background: #0d2131;
  color: #7190a3;
  font-family: var(--font-mono);
  font-size: 7px;
}

.reconnect-index {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 16px;
  border-radius: 4px;
  background: #0f2c29;
  color: #3e9e8d;
  font-size: 7px;
  letter-spacing: 0.03em;
}

.reconnect-index.reconnecting {
  background: #2c281b;
  color: #c3a45d;
}

.reconnect-index.failed {
  background: #2d1b1e;
  color: #c8797e;
}

.term-toast {
  position: absolute;
  left: 18px;
  bottom: 66px;
  z-index: 5;
  padding: 8px 12px;
  border-radius: 7px;
  border: 1px solid rgba(46, 211, 182, 0.2);
  background: rgba(10, 37, 41, 0.94);
  color: #9bf0dd;
  font-size: 10px;
  box-shadow: 0 10px 30px rgba(0, 0, 0, 0.28);
  backdrop-filter: blur(8px);
}

.term-toast.error {
  border-color: rgba(239, 108, 116, 0.25);
  background: rgba(47, 22, 29, 0.95);
  color: #f2adb2;
}

.reconnect-bar {
  position: absolute;
  z-index: 7;
  top: 9px;
  left: 50%;
  transform: translateX(-50%);
  display: flex;
  align-items: center;
  gap: 9px;
  width: min(560px, calc(100% - 28px));
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid rgba(239, 145, 90, 0.32);
  background: rgba(31, 27, 22, 0.96);
  box-shadow: 0 12px 30px rgba(0, 0, 0, 0.25);
  backdrop-filter: blur(10px);
}

.reconnect-icon {
  width: 26px;
  height: 26px;
  flex: 0 0 26px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  background: rgba(239, 145, 90, 0.12);
  color: #eea36d;
  font-size: 12px;
}

.reconnect-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.reconnect-copy strong {
  color: #e8d4c1;
  font-size: 9.5px;
  font-weight: 600;
}

.reconnect-copy span {
  color: #927d6d;
  font-size: 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.reconnect-action {
  flex: 0 0 auto;
  height: 25px;
  padding: 0 9px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border-radius: 5px;
  border: 1px solid rgba(239, 157, 100, 0.35);
  background: rgba(239, 145, 90, 0.12);
  color: #edb184;
  font-size: 8.5px;
  cursor: pointer;
}

.reconnect-action:hover {
  background: rgba(239, 145, 90, 0.2);
  color: #ffd2ae;
}

.terminal-search {
  position: absolute;
  z-index: 8;
  top: 9px;
  right: 12px;
  display: flex;
  align-items: center;
  gap: 3px;
  height: 31px;
  padding: 0 6px 0 8px;
  border-radius: 7px;
  border: 1px solid #254458;
  background: rgba(10, 27, 40, 0.97);
  box-shadow: 0 12px 30px rgba(0, 0, 0, 0.28);
  backdrop-filter: blur(10px);
}

.search-leading {
  color: #5f8297;
  font-size: 11px;
}

.search-input {
  width: 165px;
  height: 25px;
  border: 0;
  outline: 0;
  background: transparent;
  color: #c9e0e9;
  font-family: var(--font-mono);
  font-size: 9px;
}

.search-input::placeholder {
  color: #4d6c80;
}

.search-count {
  min-width: 28px;
  color: #5b7d91;
  font-family: var(--font-mono);
  font-size: 7.5px;
  text-align: center;
}

.search-option,
.search-nav,
.search-close {
  height: 22px;
  min-width: 22px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: #658196;
  font-size: 9px;
  cursor: pointer;
}

.search-option.mono {
  font-family: var(--font-mono);
  font-size: 8px;
}

.search-option:hover,
.search-nav:hover,
.search-close:hover {
  background: #153145;
  color: #a6c7d5;
}

.search-option.active {
  background: rgba(46, 211, 182, 0.12);
  color: #54d5bd;
}

.search-divider {
  width: 1px;
  height: 13px;
  background: #1d394b;
  margin: 0 2px;
}

.search-close {
  color: #866b70;
}

.search-close:hover {
  background: #39252a;
  color: #e4949b;
}

.metrics-strip {
  height: 25px;
  flex: 0 0 25px;
  padding: 0 11px;
  display: flex;
  align-items: center;
  gap: 15px;
  border-top: 1px solid #10283a;
  background: #08141f;
  color: #58778b;
  font-family: var(--font-mono);
  font-size: 7.5px;
  user-select: none;
}

.metrics-label {
  display: flex;
  align-items: center;
  gap: 4px;
  color: #3f6272;
  font-size: 6.5px;
  letter-spacing: 0.08em;
}

.metrics-label i {
  width: 3px;
  height: 3px;
  border-radius: 50%;
  background: #2bb79c;
}

.metric {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
}

.metric b {
  color: #466578;
  font-size: 6.5px;
  font-weight: 500;
}

.metric.ok {
  color: #5f9d92;
}

.metric.warn {
  color: #c49b57;
}

.metric.danger {
  color: #dc737a;
}

.metrics-hide {
  margin-left: auto;
  width: 16px;
  height: 16px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 3px;
  background: transparent;
  color: #4e6b7e;
  cursor: pointer;
  font-size: 8px;
}

.metrics-hide:hover {
  background: #142c3b;
  color: #8fb0c0;
}

.metrics-toggle {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 18px;
  padding: 0 5px;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: #5b788b;
  font-family: var(--font-mono);
  font-size: 7px;
  cursor: pointer;
}

.metrics-toggle:hover {
  background: #112939;
  color: #8fb1c1;
}

.metrics-toggle.active {
  color: #4ea998;
}

.broadcasting {
  border-color: rgba(236, 181, 82, 0.6);
  box-shadow:
    0 0 0 1px rgba(236, 181, 82, 0.14),
    0 18px 48px rgba(7, 19, 31, 0.15);
}

.toast-enter-active,
.toast-leave-active {
  transition: all 0.18s ease;
}

.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateY(5px);
}

.reconnect-bar-enter-active,
.reconnect-bar-leave-active,
.search-panel-enter-active,
.search-panel-leave-active {
  transition: opacity 0.16s ease, transform 0.16s ease;
}

.reconnect-bar-enter-from,
.reconnect-bar-leave-to {
  opacity: 0;
  transform: translate(-50%, -5px);
}

.search-panel-enter-from,
.search-panel-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

@media (max-width: 700px) {
  .status-right .shortcut-hint,
  .status-right > .status-divider,
  .status-right > span:not(.reconnect-index) {
    display: none;
  }

  .terminal-host {
    padding: 8px 7px 4px 9px;
  }

  .metrics-strip {
    gap: 8px;
    font-size: 6.5px;
  }

  .metric b {
    display: none;
  }

  .terminal-search {
    right: 6px;
    left: 6px;
  }

  .search-input {
    flex: 1;
    width: auto;
  }
}
</style>
