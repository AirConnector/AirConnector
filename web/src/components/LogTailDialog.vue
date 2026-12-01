<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { Delete, RefreshRight, Search } from '@element-plus/icons-vue'
import { fetchAccessTicket, sftpTailURL } from '@/api/client'
import type { SFTPEntry } from '@/types'

const props = defineProps<{
  modelValue: boolean
  hostId: number
  entry: SFTPEntry | null
}>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const lines = ref<string[]>([])
const partial = ref('')
const keyword = ref('')
const autoScroll = ref(true)
const status = ref<'connecting' | 'live' | 'closed' | 'error'>('connecting')
const errorMessage = ref('')
const endMessage = ref('')
const logView = ref<HTMLDivElement>()
let socket: WebSocket | null = null
let decoder = new TextDecoder()
const MAX_LINES = 5000

const displayLines = computed(() => {
  const keywordValue = keyword.value.trim()
  return lines.value.slice(-4000).map((line) => highlightLine(line, keywordValue))
})

function escapeHtml(value: string) {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function escapeRegex(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

function highlightLine(line: string, keywordValue: string) {
  const safe = escapeHtml(line)
  if (!keywordValue) return safe
  const safeKeyword = escapeHtml(keywordValue)
  if (!safeKeyword) return safe
  try {
    return safe.replace(new RegExp(escapeRegex(safeKeyword), 'gi'), '<mark>$&</mark>')
  } catch {
    return safe
  }
}

function appendText(text: string) {
  if (!text) return
  const combined = partial.value + text
  const parts = combined.split('\n')
  partial.value = parts.pop() || ''
  const incoming = parts.map((line) => line.replace(/\r$/, ''))
  if (incoming.length) {
    lines.value.push(...incoming)
    if (lines.value.length > MAX_LINES) lines.value.splice(0, lines.value.length - MAX_LINES)
    if (autoScroll.value) scrollToBottom()
  }
}

function scrollToBottom() {
  void nextTick(() => {
    const element = logView.value
    if (!element) return
    element.scrollTop = element.scrollHeight
  })
}

function onScroll() {
  const element = logView.value
  if (!element) return
  const atBottom = element.scrollHeight - element.scrollTop - element.clientHeight < 24
  if (atBottom) autoScroll.value = true
  else if (autoScroll.value) autoScroll.value = false
}

function resumeScroll() {
  autoScroll.value = !autoScroll.value
  if (autoScroll.value) scrollToBottom()
}

function clearView() {
  lines.value = []
  partial.value = ''
  autoScroll.value = true
}

async function connect() {
  disconnect()
  if (!props.entry) return
  lines.value = []
  partial.value = ''
  errorMessage.value = ''
  autoScroll.value = true
  status.value = 'connecting'
  decoder = new TextDecoder()
  try {
    const ticket = await fetchAccessTicket()
    const current = new WebSocket(sftpTailURL(props.hostId, props.entry.path, 200, ticket))
    socket = current
    current.binaryType = 'arraybuffer'
    current.onopen = () => {
      if (socket !== current) return
      status.value = 'live'
    }
    current.onmessage = (event) => {
      if (socket !== current) return
      if (event.data instanceof ArrayBuffer) {
        appendText(decoder.decode(new Uint8Array(event.data), { stream: true }))
        return
      }
      if (typeof event.data !== 'string') return
      try {
        const message = JSON.parse(event.data) as { type?: string; message?: string }
        if (message.type === 'tail_error') {
          status.value = 'error'
          errorMessage.value = message.message || '日志追踪失败'
        } else if (message.type === 'tail_end') {
          status.value = 'closed'
          endMessage.value = message.message || '日志追踪已结束'
        }
      } catch {
        appendText(event.data)
      }
    }
    current.onerror = () => {
      if (socket !== current) return
      status.value = 'error'
      errorMessage.value = '日志追踪 WebSocket 连接异常'
    }
    current.onclose = () => {
      if (socket !== current) return
      if (partial.value) {
        lines.value.push(partial.value)
        partial.value = ''
      }
      if (status.value !== 'error') status.value = 'closed'
    }
  } catch (error) {
    status.value = 'error'
    errorMessage.value = error instanceof Error ? error.message : '无法建立日志追踪连接'
  }
}

function disconnect() {
  const current = socket
  socket = null
  if (current) {
    current.onclose = null
    current.onerror = null
    current.close(1000, 'tail closed')
  }
  if (partial.value) {
    lines.value.push(partial.value)
    partial.value = ''
  }
}

function close() {
  emit('update:modelValue', false)
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      connect()
      void nextTick(() => scrollToBottom())
    } else {
      disconnect()
    }
  },
)

watch(
  () => [props.hostId, props.entry?.path],
  () => {
    if (props.modelValue) connect()
  },
)

watch(keyword, () => {
  if (autoScroll.value) scrollToBottom()
})

onBeforeUnmount(disconnect)
</script>

<template>
  <el-drawer
    :model-value="modelValue"
    direction="rtl"
    size="760px"
    append-to-body
    :with-header="false"
    class="log-tail-drawer"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="tail-shell">
      <header class="tail-head">
        <div class="tail-title">
          <span class="tail-live" :class="status"><i />{{ status === 'live' ? 'LIVE TAIL' : status.toUpperCase() }}</span>
          <div>
            <strong>{{ entry?.name }}</strong>
            <code>{{ entry?.path }}</code>
          </div>
        </div>
        <button type="button" class="tail-close" @click="close">关闭</button>
      </header>

      <div class="tail-toolbar">
        <div class="keyword-box">
          <el-icon><Search /></el-icon>
          <input v-model="keyword" type="text" placeholder="高亮关键词，如 ERROR / WARN" />
        </div>
        <button type="button" class="tail-action" :class="{ active: !autoScroll }" @click="resumeScroll">
          <el-icon><RefreshRight /></el-icon>
          {{ autoScroll ? '暂停滚动' : '继续滚动' }}
        </button>
        <button type="button" class="tail-action" @click="clearView">
          <el-icon><Delete /></el-icon>
          清屏
        </button>
      </div>

      <div v-if="errorMessage" class="tail-error">{{ errorMessage }}</div>
      <div ref="logView" class="tail-log" @scroll="onScroll">
        <div v-if="!lines.length" class="tail-empty">等待日志输出…</div>
        <div v-for="(line, index) in displayLines" :key="index" class="tail-line" v-html="line" />
      </div>
      <footer class="tail-foot">
        <span>{{ lines.length }} 行 · 最多保留 5000 行</span>
        <span v-if="endMessage" class="end-message">{{ endMessage }}</span>
        <span v-else-if="!autoScroll" class="paused-hint">已暂停自动滚动，向上读历史时不会跳到底部</span>
        <span class="mono">tail -F · 关闭即终止远端进程</span>
      </footer>
    </div>
  </el-drawer>
</template>

<style scoped>
.tail-shell {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #0a1725;
}

.tail-head {
  height: 58px;
  flex: 0 0 58px;
  padding: 0 14px 0 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-bottom: 1px solid #173044;
  background: #0d1d2c;
}

.tail-title {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 12px;
}

.tail-live {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: #48b9a5;
  font-family: var(--font-mono);
  font-size: 7px;
  letter-spacing: 0.1em;
}

.tail-live i {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #3bcfb0;
  box-shadow: 0 0 0 3px rgba(59, 207, 176, 0.1);
}

.tail-live.connecting i {
  background: #d9a74d;
  animation: pulse 1s infinite;
}

.tail-live.closed i {
  background: #728696;
}

.tail-live.error i {
  background: #e2747a;
}

@keyframes pulse { 50% { opacity: .3; } }

.tail-title > div {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.tail-title strong {
  color: #dcebf2;
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 600;
}

.tail-title code {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #607e91;
  font-family: var(--font-mono);
  font-size: 8px;
}

.tail-close {
  height: 27px;
  padding: 0 10px;
  border: 1px solid #294457;
  border-radius: 5px;
  background: #102739;
  color: #8da7b7;
  font-size: 9px;
  cursor: pointer;
}

.tail-close:hover {
  color: #d1e3ec;
  border-color: #3d6577;
}

.tail-toolbar {
  height: 47px;
  flex: 0 0 47px;
  padding: 0 12px;
  display: flex;
  align-items: center;
  gap: 7px;
  border-bottom: 1px solid #13283a;
  background: #0b1a28;
}

.keyword-box {
  flex: 1;
  height: 29px;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 0 9px;
  border: 1px solid #1c3548;
  border-radius: 6px;
  background: #0e2232;
  color: #55798a;
}

.keyword-box input {
  flex: 1;
  min-width: 0;
  border: 0;
  outline: none;
  background: transparent;
  color: #c0d8e2;
  font-family: var(--font-mono);
  font-size: 9px;
}

.keyword-box input::placeholder {
  color: #496b7c;
}

.tail-action {
  height: 29px;
  padding: 0 8px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid #1e3a4c;
  border-radius: 5px;
  background: #0e2232;
  color: #7798a9;
  font-size: 8.5px;
  cursor: pointer;
}

.tail-action.active {
  border-color: #5d4a2a;
  color: #d5ad66;
}

.tail-error {
  padding: 7px 14px;
  background: #2a191d;
  color: #dd9298;
  font-size: 9px;
}

.tail-log {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 9px 13px;
  color: #a9c7d1;
  font-family: var(--font-mono);
  font-size: 9.5px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}

.tail-log mark {
  padding: 1px 2px;
  border-radius: 2px;
  background: #6d5522;
  color: #ffdf91;
}

.tail-empty {
  padding-top: 40px;
  color: #496b7b;
  text-align: center;
}

.tail-foot {
  height: 27px;
  flex: 0 0 27px;
  padding: 0 12px;
  display: flex;
  align-items: center;
  gap: 10px;
  border-top: 1px solid #13283a;
  background: #0b1a28;
  color: #4f7284;
  font-size: 7.5px;
}

.tail-foot .mono {
  margin-left: auto;
  font-family: var(--font-mono);
}

.paused-hint {
  color: #9d8653;
}

.end-message {
  color: #6d8c9c;
}
</style>
