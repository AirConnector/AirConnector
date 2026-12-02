<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { NButton, NDrawer, NDrawerContent, NIcon, NInput, NSwitch } from 'naive-ui'
import { Search, Trash2, X } from 'lucide-vue-next'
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
  <NDrawer :show="modelValue" placement="right" width="70%" class="log-tail-drawer" @update:show="emit('update:modelValue', $event)">
    <NDrawerContent :native-scrollbar="false" body-content-style="padding: 0; height: 100%;">
    <div class="tail-shell">
      <header class="tail-head">
        <div class="tail-title">
          <span class="tail-live" :class="status"><i />{{ status === 'live' ? 'LIVE TAIL' : status.toUpperCase() }}</span>
          <div>
            <strong>{{ entry?.name }}</strong>
            <code>{{ entry?.path }}</code>
          </div>
        </div>
        <NButton size="small" class="tail-close" @click="close"><template #icon><NIcon><X /></NIcon></template>关闭</NButton>
      </header>

      <div class="tail-toolbar">
        <NInput v-model:value="keyword" size="small" class="keyword-box" placeholder="高亮关键词，如 ERROR / WARN">
          <template #prefix><NIcon><Search /></NIcon></template>
        </NInput>
        <NSwitch v-model:value="autoScroll" size="small" @update:value="resumeScroll">
          <template #checked>自动滚动</template>
          <template #unchecked>继续滚动</template>
        </NSwitch>
        <NButton size="small" class="tail-action" @click="clearView"><template #icon><NIcon><Trash2 /></NIcon></template>清屏</NButton>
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
    </NDrawerContent>
  </NDrawer>
</template>

<style scoped>
.tail-shell {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: var(--ac-editor-bg);
}

.tail-head {
  height: 58px;
  flex: 0 0 58px;
  padding: 0 14px 0 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-bottom: 1px solid var(--ac-border);
  background: var(--ac-panel);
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
  color: var(--ac-success);
  font-family: var(--font-mono);
  font-size: 7px;
  letter-spacing: 0.1em;
}

.tail-live i {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--ac-success);
}

.tail-live.connecting i {
  background: var(--ac-warning);
  animation: pulse 1s infinite;
}

.tail-live.closed i {
  background: var(--ac-text-muted);
}

.tail-live.error i {
  background: var(--ac-error);
}

@keyframes pulse { 50% { opacity: .3; } }

.tail-title > div {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.tail-title strong {
  color: var(--ac-text);
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 600;
}

.tail-title code {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ac-text-muted);
  font-family: var(--font-mono);
  font-size: 8px;
}

.tail-close {
  height: 27px;
  padding: 0 10px;
  border: 1px solid var(--ac-border);
  border-radius: 5px;
  background: var(--ac-panel-raised);
  color: var(--ac-text-secondary);
  font-size: 9px;
  cursor: pointer;
}

.tail-close:hover {
  color: var(--ac-text);
  border-color: var(--ac-border);
}

.tail-toolbar {
  height: 47px;
  flex: 0 0 47px;
  padding: 0 12px;
  display: flex;
  align-items: center;
  gap: 7px;
  border-bottom: 1px solid var(--ac-border-soft);
  background: var(--ac-panel);
}

.keyword-box {
  flex: 1;
  height: 29px;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 0 9px;
  border: 1px solid var(--ac-border);
  border-radius: 6px;
  background: var(--ac-panel-inset);
  color: var(--ac-text-muted);
}



.tail-action {
  height: 29px;
  padding: 0 8px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid var(--ac-border);
  border-radius: 5px;
  background: var(--ac-panel-inset);
  color: var(--ac-text-secondary);
  font-size: 8.5px;
  cursor: pointer;
}

.tail-action.active {
  border-color: var(--ac-warning);
  color: var(--ac-warning);
}

.tail-error {
  padding: 7px 14px;
  background: var(--ac-panel-raised);
  color: var(--ac-error);
  font-size: 9px;
}

.tail-log {
  flex: 1;
  min-height: 0;
  overflow: auto;
  padding: 9px 13px;
  color: var(--ac-text);
  font-family: var(--font-mono);
  font-size: 9.5px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}

.tail-log mark {
  padding: 1px 2px;
  border-radius: 2px;
  background: var(--ac-panel-raised);
  color: var(--ac-warning);
}

.tail-empty {
  padding-top: 40px;
  color: var(--ac-text-muted);
  text-align: center;
}

.tail-foot {
  height: 27px;
  flex: 0 0 27px;
  padding: 0 12px;
  display: flex;
  align-items: center;
  gap: 10px;
  border-top: 1px solid var(--ac-border-soft);
  background: var(--ac-panel);
  color: var(--ac-text-muted);
  font-size: 7.5px;
}

.tail-foot .mono {
  margin-left: auto;
  font-family: var(--font-mono);
}

.paused-hint {
  color: var(--ac-warning);
}

.end-message {
  color: var(--ac-text-secondary);
}
</style>
