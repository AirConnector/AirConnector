<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import { WebLinksAddon } from '@xterm/addon-web-links'
import { Connection, RefreshRight } from '@element-plus/icons-vue'
import { getToken } from '@/api/client'
import { copyText, readClipboard } from '@/utils/clipboard'
import { displayHost } from '@/utils/format'
import type { Host, OSInfo } from '@/types'

const props = defineProps<{
  host: Host
  visible: boolean
}>()

const emit = defineEmits<{
  osInfo: [info: OSInfo]
  status: [status: ConnectionStatus]
}>()

type ConnectionStatus = 'connecting' | 'connected' | 'disconnected' | 'error'
type ToastState = { text: string; error: boolean } | null

const container = ref<HTMLDivElement>()
const status = ref<ConnectionStatus>('connecting')
const statusMessage = ref('正在建立 SSH 连接…')
const toast = ref<ToastState>(null)
const reconnectNonce = ref(0)

let terminal: Terminal | null = null
let fitAddon: FitAddon | null = null
let socket: WebSocket | null = null
let resizeObserver: ResizeObserver | null = null
let fitFrame = 0
let pingTimer = 0
let toastTimer = 0
let manualClose = false
let hasConnected = false
const encoder = new TextEncoder()

const statusText = computed(() => {
  switch (status.value) {
    case 'connected':
      return '已连接'
    case 'connecting':
      return '连接中'
    case 'error':
      return '连接失败'
    default:
      return '已断开'
  }
})

const showOverlay = computed(() => status.value === 'error' || status.value === 'disconnected')
const endpoint = computed(() => displayHost(props.host.host, props.host.port))

function writeSystemMessage(message: string, color = '33') {
  terminal?.write(`\r\n\x1b[${color}m[AirConnector] ${message}\x1b[0m\r\n`)
}

function setStatus(next: ConnectionStatus, message = '') {
  status.value = next
  statusMessage.value = message
  emit('status', next)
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

function sendResize() {
  if (!socket || socket.readyState !== WebSocket.OPEN || !terminal) return
  socket.send(JSON.stringify({ type: 'resize', cols: terminal.cols, rows: terminal.rows }))
}

function sendInput(data: string) {
  if (!socket || socket.readyState !== WebSocket.OPEN) return
  socket.send(encoder.encode(data))
}

function connect() {
  if (!terminal) return
  manualClose = false
  socket?.close()
  socket = null
  setStatus('connecting', '正在建立 SSH 连接…')

  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const params = new URLSearchParams({
    token: getToken(),
    cols: String(terminal.cols || 120),
    rows: String(terminal.rows || 36),
  })
  const url = `${protocol}//${window.location.host}/api/ws/ssh/${props.host.id}?${params.toString()}`

  let current: WebSocket
  try {
    current = new WebSocket(url)
    socket = current
  } catch {
    setStatus('error', '无法创建 WebSocket 连接')
    writeSystemMessage('无法创建 WebSocket 连接', '31')
    return
  }
  current.binaryType = 'arraybuffer'

  current.onopen = () => {
    if (socket !== current) return
    hasConnected = true
    setStatus('connected', 'SSH 会话已建立')
    terminal?.focus()
    sendResize()
    window.clearInterval(pingTimer)
    pingTimer = window.setInterval(() => {
      if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: 'ping' }))
    }, 25_000)
  }

  current.onmessage = (event) => {
    if (socket !== current) return
    if (event.data instanceof ArrayBuffer) {
      terminal?.write(new Uint8Array(event.data))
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
      }
      if (message.type === 'os_info' && message.os_name) {
        emit('osInfo', {
          os_name: message.os_name || '',
          os_version: message.os_version || '',
          pretty_name: message.pretty_name || '',
        })
      } else if (message.type === 'error') {
        const text = message.message || 'SSH 连接失败'
        setStatus('error', text)
        writeSystemMessage(text, '31')
      } else if (message.type === 'exit') {
        setStatus('disconnected', message.message || '远程会话已结束')
        writeSystemMessage(message.message || '远程会话已结束', '33')
      }
    } catch {
      // Ignore malformed control frames from the network.
    }
  }

  current.onerror = () => {
    if (socket !== current) return
    if (status.value !== 'disconnected') {
      setStatus('error', 'WebSocket 连接异常，请检查网络或重新登录')
    }
  }

  current.onclose = () => {
    if (socket !== current) return
    window.clearInterval(pingTimer)
    if (manualClose) return
    if (status.value !== 'error' && status.value !== 'disconnected') {
      setStatus('disconnected', hasConnected ? 'SSH 会话已断开' : '无法连接到 SSH 服务')
    }
    if (props.visible) terminal?.focus()
  }
}

function reconnect() {
  reconnectNonce.value++
  if (!socket || socket.readyState === WebSocket.CLOSED || socket.readyState === WebSocket.CLOSING) {
    writeSystemMessage('正在重新建立 SSH 会话…', '36')
    connect()
    return
  }
  socket.close()
  window.setTimeout(connect, 120)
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
    return true
  })
}

function createTerminal() {
  if (!container.value) return
  terminal = new Terminal({
    fontFamily: '"JetBrains Mono", "SFMono-Regular", "Cascadia Code", "Noto Sans Mono CJK SC", "Noto Sans CJK SC", Menlo, Consolas, monospace',
    fontSize: 13,
    lineHeight: 1.22,
    letterSpacing: 0,
    cursorBlink: true,
    cursorStyle: 'bar',
    cursorWidth: 2,
    scrollback: 8000,
    allowTransparency: true,
    macOptionIsMeta: true,
    rightClickSelectsWord: false,
    theme: {
      background: '#08131f',
      foreground: '#d3e5ec',
      cursor: '#2ed3b6',
      cursorAccent: '#08131f',
      selectionBackground: '#1d6c6888',
      selectionForeground: '#f5fffd',
      black: '#132637',
      red: '#e56b74',
      green: '#4fd0a5',
      yellow: '#ecc56a',
      blue: '#6ea8e8',
      magenta: '#b89aec',
      cyan: '#4dc8d8',
      white: '#c8dbe5',
      brightBlack: '#587386',
      brightRed: '#f1848c',
      brightGreen: '#71e2ba',
      brightYellow: '#f5d987',
      brightBlue: '#8fbdf2',
      brightMagenta: '#ccb4f6',
      brightCyan: '#73dce9',
      brightWhite: '#f0f9fd',
    },
  })

  fitAddon = new FitAddon()
  terminal.loadAddon(fitAddon)
  terminal.loadAddon(
    new WebLinksAddon((event, uri) => {
      event.preventDefault()
      window.open(uri, '_blank', 'noopener,noreferrer')
    }),
  )
  terminal.open(container.value)
  attachTerminalEvents()

  terminal.onData((data) => sendInput(data))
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
    if (!visible) return
    scheduleFit()
    setTimeout(scheduleFit, 80)
  },
)

watch(
  () => props.host.id,
  () => reconnect(),
)

onMounted(() => {
  createTerminal()
  void document.fonts?.ready.then(() => scheduleFit())
  window.addEventListener('focus', scheduleFit)
})

onBeforeUnmount(() => {
  manualClose = true
  window.clearInterval(pingTimer)
  window.clearTimeout(toastTimer)
  cancelAnimationFrame(fitFrame)
  window.removeEventListener('focus', scheduleFit)
  resizeObserver?.disconnect()
  socket?.close()
  terminal?.dispose()
  socket = null
  terminal = null
  fitAddon = null
})

defineExpose({
  sendCommand(content: string) {
    const normalized = content.trimEnd()
    if (!normalized) return
    terminal?.focus()
    sendInput(`${normalized}\r`)
  },
  focus() {
    terminal?.focus()
  },
  fit: scheduleFit,
  reconnect,
})
</script>

<template>
  <div class="terminal-shell">
    <div ref="container" class="terminal-host" @mouseup="onMouseUp" @contextmenu="onContextMenu" />

    <Transition name="toast">
      <div v-if="toast" class="term-toast" :class="{ error: toast.error }">{{ toast.text }}</div>
    </Transition>

    <Transition name="overlay">
      <div v-if="showOverlay" class="disconnect-overlay">
        <div class="overlay-card">
          <div class="overlay-icon" :class="{ error: status === 'error' }">
            <el-icon><Connection /></el-icon>
          </div>
          <strong>{{ status === 'error' ? 'SSH 连接失败' : '会话已断开' }}</strong>
          <p>{{ statusMessage || '目标主机或网络不可用' }}</p>
          <el-button type="primary" :icon="RefreshRight" size="small" @click="reconnect">重新连接</el-button>
        </div>
      </div>
    </Transition>

    <footer class="terminal-status">
      <div class="status-left">
        <span class="connection-dot" :class="status" />
        <span class="status-label">{{ statusText }}</span>
        <span class="status-divider" />
        <span class="endpoint mono">{{ endpoint }}</span>
        <span class="status-divider" />
        <span class="session-user">{{ host.username }}</span>
      </div>
      <div class="status-right">
        <span class="shortcut-hint"><kbd>Ctrl</kbd><kbd>Shift</kbd><kbd>V</kbd> 粘贴</span>
        <span class="status-divider" />
        <span>选中即复制 · 右键粘贴</span>
        <span class="reconnect-index mono" :title="`重连次数 ${reconnectNonce}`">ssh</span>
      </div>
    </footer>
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

.connection-dot.error {
  background: #ef6c74;
  box-shadow: 0 0 0 3px rgba(239, 108, 116, 0.09);
}

.connection-dot.disconnected {
  background: #657f92;
  box-shadow: none;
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
  width: 22px;
  height: 16px;
  border-radius: 4px;
  background: #0f2c29;
  color: #3e9e8d;
  font-size: 7px;
  letter-spacing: 0.03em;
}

.term-toast {
  position: absolute;
  left: 18px;
  bottom: 48px;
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

.disconnect-overlay {
  position: absolute;
  inset: 0 0 33px;
  z-index: 4;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(5, 15, 25, 0.58);
  backdrop-filter: blur(2.5px);
}

.overlay-card {
  width: min(330px, 82%);
  padding: 24px;
  text-align: center;
  border-radius: 13px;
  border: 1px solid rgba(126, 166, 190, 0.18);
  background: rgba(10, 25, 38, 0.94);
  box-shadow: 0 25px 60px rgba(0, 0, 0, 0.4);
}

.overlay-icon {
  width: 42px;
  height: 42px;
  margin: 0 auto 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 11px;
  background: rgba(46, 211, 182, 0.09);
  border: 1px solid rgba(46, 211, 182, 0.18);
  color: #3bd2b8;
  font-size: 19px;
}

.overlay-icon.error {
  background: rgba(239, 108, 116, 0.09);
  border-color: rgba(239, 108, 116, 0.18);
  color: #ef7c83;
}

.overlay-card strong {
  display: block;
  color: #e5f2f7;
  font-size: 13px;
  font-weight: 650;
}

.overlay-card p {
  margin: 7px 0 15px;
  color: #7893a5;
  font-size: 10.5px;
  line-height: 1.6;
  word-break: break-word;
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

.overlay-enter-active,
.overlay-leave-active {
  transition: opacity 0.16s ease;
}

.overlay-enter-from,
.overlay-leave-to {
  opacity: 0;
}

@media (max-width: 700px) {
  .status-right .shortcut-hint,
  .status-right .status-divider {
    display: none;
  }

  .terminal-host {
    padding: 8px 7px 4px 9px;
  }
}
</style>
