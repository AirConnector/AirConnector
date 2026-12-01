<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  Collection,
  Cpu,
  Monitor,
  Right,
  Search,
} from '@element-plus/icons-vue'
import { hostsApi } from '@/api/hosts'
import { commandsApi } from '@/api/commands'
import { apiError } from '@/api/client'
import { useTabsStore } from '@/stores/tabs'
import { parseCommandTemplate } from '@/utils/commandTemplate'
import { bestFuzzyScore } from '@/utils/fuzzy'
import { executeWorkspaceCommand } from '@/utils/sessionBridge'
import { displayHost } from '@/utils/format'
import CommandParamsDialog from '@/components/CommandParamsDialog.vue'
import type { CommandItem, Host } from '@/types'

type PaletteKind = 'session' | 'host' | 'command'

interface PaletteItem {
  key: string
  kind: PaletteKind
  title: string
  subtitle: string
  meta: string
  score: number
  host?: Host
  tabKey?: string
  command?: CommandItem
  scope?: 'personal' | 'shared'
}

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const router = useRouter()
const tabsStore = useTabsStore()
const query = ref('')
const inputRef = ref<HTMLInputElement>()
const hosts = ref<Host[]>([])
const commands = ref<{ command: CommandItem; scope: 'personal' | 'shared' }[]>([])
const loading = ref(false)
const loadError = ref('')
const activeIndex = ref(0)
const paramsOpen = ref(false)
const pendingContent = ref('')
const pendingTitle = ref('')
let requestSequence = 0

const activeTab = computed(() => tabsStore.activeTab)
const allItems = computed<PaletteItem[]>(() => {
  const result: PaletteItem[] = []
  for (const tab of tabsStore.tabs) {
    result.push({
      key: `session-${tab.key}`,
      kind: 'session',
      title: tab.host.name,
      subtitle: `${tab.host.username}@${displayHost(tab.host.host, tab.host.port)}`,
      meta: tab.mode === 'terminal' ? '已打开会话' : '已打开 SFTP',
      score: bestFuzzyScore(query.value, [tab.host.name, tab.host.host, tab.host.group_name, tab.host.username, 'session']),
      tabKey: tab.key,
    })
  }
  for (const host of hosts.value) {
    result.push({
      key: `host-${host.id}`,
      kind: 'host',
      title: host.name,
      subtitle: `${host.username}@${displayHost(host.host, host.port)}`,
      meta: host.group_name || '主机资产',
      score: bestFuzzyScore(query.value, [host.name, host.host, host.group_name, host.username, 'host']),
      host,
    })
  }
  for (const { command, scope } of commands.value) {
    result.push({
      key: `command-${scope}-${command.id}`,
      kind: 'command',
      title: command.title,
      subtitle: command.content.replace(/\s+/g, ' ').slice(0, 140),
      meta: scope === 'personal' ? '个人指令' : '共享指令',
      score: bestFuzzyScore(query.value, [command.title, command.content, command.description, scope === 'personal' ? '个人' : '共享']),
      command,
      scope,
    })
  }
  return result
})

const visibleItems = computed(() =>
  allItems.value
    .filter((item) => item.score >= 0)
    .sort((left, right) => {
      if (query.value.trim()) {
        if (right.score !== left.score) return right.score - left.score
      } else {
        const priority: Record<PaletteKind, number> = { session: 0, host: 1, command: 2 }
        if (priority[left.kind] !== priority[right.kind]) return priority[left.kind] - priority[right.kind]
      }
      return left.title.localeCompare(right.title, 'zh-CN')
    })
    .slice(0, 60),
)

const groups = computed(() => {
  const labels: Record<PaletteKind, string> = {
    session: '已打开会话',
    host: '主机资产',
    command: '常用指令',
  }
  return (['session', 'host', 'command'] as PaletteKind[])
    .map((kind) => ({
      kind,
      label: labels[kind],
      items: visibleItems.value.filter((item) => item.kind === kind),
    }))
    .filter((group) => group.items.length > 0)
})

const flatItems = computed(() => groups.value.flatMap((group) => group.items))

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    query.value = ''
    activeIndex.value = 0
    void load()
    nextTick(() => inputRef.value?.focus())
  },
)

watch(query, () => {
  activeIndex.value = 0
})

watch(activeIndex, () => {
  void nextTick(() => {
    document.querySelector('.palette-item.active')?.scrollIntoView({ block: 'nearest' })
  })
})

watch(
  () => flatItems.value.length,
  (length) => {
    if (activeIndex.value >= length) activeIndex.value = Math.max(0, length - 1)
  },
)

async function load() {
  const sequence = ++requestSequence
  loading.value = true
  loadError.value = ''
  try {
    const hostList = await hostsApi.list()
    if (sequence !== requestSequence) return
    hosts.value = hostList
    const tab = activeTab.value
    if (!tab) {
      commands.value = []
      return
    }
    const osName = tab.osName || ''
    const osVersion = tab.osVersion || ''
    const [personal, shared] = await Promise.all([
      commandsApi.match('personal', osName, osVersion),
      commandsApi.match('shared', osName, osVersion),
    ])
    if (sequence !== requestSequence) return
    commands.value = [
      ...personal.map((command) => ({ command, scope: 'personal' as const })),
      ...shared.map((command) => ({ command, scope: 'shared' as const })),
    ]
  } catch (error) {
    if (sequence === requestSequence) loadError.value = apiError(error)
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}

function close() {
  emit('update:modelValue', false)
}

function choose(item: PaletteItem) {
  close()
  if (item.kind === 'session' && item.tabKey) {
    tabsStore.setActive(item.tabKey)
    void router.push('/workspace')
    return
  }
  if (item.kind === 'host' && item.host) {
    const tab = tabsStore.open(item.host)
    tabsStore.setActive(tab.key)
    void router.push('/workspace')
    return
  }
  if (item.kind === 'command' && item.command) {
    const tab = activeTab.value
    if (!tab) return
    const parsed = parseCommandTemplate(item.command.content)
    if (parsed.parameters.length > 0) {
      pendingContent.value = item.command.content
      pendingTitle.value = item.command.title
      paramsOpen.value = true
      return
    }
    executeWorkspaceCommand(tab.key, item.command.content)
    void router.push('/workspace')
  }
}

function confirmParameters(command: string) {
  const tab = activeTab.value
  if (!tab) return
  paramsOpen.value = false
  executeWorkspaceCommand(tab.key, command)
  void router.push('/workspace')
}

function move(delta: number) {
  const length = flatItems.value.length
  if (!length) return
  activeIndex.value = (activeIndex.value + delta + length) % length
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'ArrowDown') {
    event.preventDefault()
    move(1)
  } else if (event.key === 'ArrowUp') {
    event.preventDefault()
    move(-1)
  } else if (event.key === 'Enter') {
    event.preventDefault()
    const item = flatItems.value[activeIndex.value]
    if (item) choose(item)
  } else if (event.key === 'Escape') {
    event.preventDefault()
    close()
  }
}
</script>

<template>
  <Teleport to="body">
    <Transition name="palette">
      <div v-if="modelValue" class="palette-layer" @mousedown.self="close">
        <div class="palette-panel" @keydown="onKeydown">
          <div class="palette-search">
            <el-icon><Search /></el-icon>
            <input
              ref="inputRef"
              v-model="query"
              type="text"
              placeholder="搜索主机、会话或常用指令…"
              autocomplete="off"
              spellcheck="false"
            />
            <kbd>Esc</kbd>
          </div>

          <div class="palette-body">
            <div v-if="loading" class="palette-state"><span class="loading-ring" />正在载入命令面板…</div>
            <div v-else-if="loadError" class="palette-state error">{{ loadError }}</div>
            <div v-else-if="!visibleItems.length" class="palette-state">
              没有匹配结果
              <small v-if="!activeTab">打开一个终端会话后可检索常用指令。</small>
            </div>
            <template v-else>
              <section v-for="group in groups" :key="group.kind" class="palette-group">
                <div class="palette-group-title">
                  <span>{{ group.label }}</span>
                  <b>{{ group.items.length }}</b>
                </div>
                <button
                  v-for="item in group.items"
                  :key="item.key"
                  type="button"
                  class="palette-item"
                  :class="{ active: flatItems[activeIndex]?.key === item.key }"
                  @mouseenter="activeIndex = flatItems.findIndex((entry) => entry.key === item.key)"
                  @click="choose(item)"
                >
                  <span class="item-icon" :class="item.kind">
                    <el-icon>
                      <Monitor v-if="item.kind === 'host'" />
                      <Cpu v-else-if="item.kind === 'session'" />
                      <Collection v-else />
                    </el-icon>
                  </span>
                  <span class="item-copy">
                    <strong>{{ item.title }}</strong>
                    <small>{{ item.subtitle }}</small>
                  </span>
                  <span class="item-meta">{{ item.meta }}</span>
                  <el-icon class="item-enter"><Right /></el-icon>
                </button>
              </section>
            </template>
          </div>

          <footer class="palette-foot">
            <span><kbd>↑</kbd><kbd>↓</kbd> 选择</span>
            <span><kbd>Enter</kbd> 打开 / 执行</span>
            <span><kbd>Esc</kbd> 关闭</span>
            <span v-if="!activeTab" class="palette-hint">暂无活跃终端，仅显示主机与会话</span>
          </footer>
        </div>
      </div>
    </Transition>

    <CommandParamsDialog
      v-model="paramsOpen"
      :content="pendingContent"
      :command-title="pendingTitle"
      @confirm="confirmParameters"
    />
  </Teleport>
</template>

<style scoped>
.palette-layer {
  position: fixed;
  inset: 0;
  z-index: 120;
  display: flex;
  justify-content: center;
  align-items: flex-start;
  padding-top: min(15vh, 150px);
  background: rgba(7, 20, 31, 0.38);
  backdrop-filter: blur(4px);
}

.palette-panel {
  width: min(690px, calc(100vw - 30px));
  max-height: min(680px, 74vh);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border-radius: 14px;
  border: 1px solid #d8e5ec;
  background: #fff;
  box-shadow: 0 28px 80px rgba(11, 28, 43, 0.28);
}

.palette-search {
  height: 57px;
  flex: 0 0 57px;
  padding: 0 16px;
  display: flex;
  align-items: center;
  gap: 10px;
  border-bottom: 1px solid #edf2f5;
  color: #6a8d8a;
}

.palette-search > .el-icon {
  font-size: 17px;
}

.palette-search input {
  flex: 1;
  min-width: 0;
  height: 100%;
  border: 0;
  outline: none;
  background: transparent;
  color: #2a4356;
  font-size: 15px;
}

.palette-search input::placeholder {
  color: #a2b1bd;
}

kbd {
  padding: 2px 5px;
  border: 1px solid #dce6ec;
  border-radius: 4px;
  background: #f7fafb;
  color: #7f94a4;
  font-family: var(--font-mono);
  font-size: 8px;
}

.palette-body {
  flex: 1;
  min-height: 80px;
  overflow-y: auto;
  padding: 7px 7px 10px;
}

.palette-state {
  min-height: 120px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: #8fa1af;
  font-size: 10px;
  text-align: center;
}

.palette-state small {
  color: #aab6c0;
  font-size: 9px;
}

.palette-state.error {
  color: #bc5a61;
}

.palette-state .loading-ring {
  width: 17px;
  height: 17px;
  border: 2px solid #dce8e6;
  border-top-color: var(--teal);
  border-radius: 50%;
  animation: spin .8s linear infinite;
}

@keyframes spin { to { transform: rotate(360deg); } }

.palette-group {
  margin-bottom: 5px;
}

.palette-group-title {
  padding: 8px 10px 4px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: #9aa9b5;
  font-family: var(--font-mono);
  font-size: 7px;
  letter-spacing: 0.09em;
}

.palette-group-title b {
  color: #b2bdc6;
  font-weight: 400;
}

.palette-item {
  width: 100%;
  min-height: 43px;
  padding: 6px 9px;
  display: flex;
  align-items: center;
  gap: 10px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  color: #40586b;
  text-align: left;
  cursor: pointer;
}

.palette-item.active {
  border-color: #dceeea;
  background: #f3faf8;
}

.item-icon {
  width: 29px;
  height: 29px;
  flex: 0 0 29px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 7px;
  background: #eef5fb;
  color: #5e83b2;
  font-size: 13px;
}

.item-icon.session {
  background: #eaf7f4;
  color: #268f7d;
}

.item-icon.command {
  background: #fbf3e5;
  color: #b07f32;
}

.item-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.item-copy strong {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  font-weight: 620;
}

.item-copy small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #94a4b2;
  font-family: var(--font-mono);
  font-size: 7.5px;
}

.item-meta {
  flex: 0 0 auto;
  color: #a1afba;
  font-size: 8px;
}

.item-enter {
  flex: 0 0 auto;
  color: #c2ccd4;
  font-size: 10px;
}

.palette-item.active .item-enter {
  color: #44a994;
}

.palette-foot {
  height: 31px;
  flex: 0 0 31px;
  padding: 0 13px;
  display: flex;
  align-items: center;
  gap: 14px;
  border-top: 1px solid #edf2f5;
  color: #9baab5;
  font-size: 8px;
}

.palette-foot span {
  display: flex;
  align-items: center;
  gap: 3px;
}

.palette-hint {
  margin-left: auto;
  color: #b4a57f;
}

.palette-enter-active,
.palette-leave-active {
  transition: opacity .16s ease;
}

.palette-enter-active .palette-panel,
.palette-leave-active .palette-panel {
  transition: transform .16s ease, opacity .16s ease;
}

.palette-enter-from,
.palette-leave-to {
  opacity: 0;
}

.palette-enter-from .palette-panel,
.palette-leave-to .palette-panel {
  transform: translateY(-8px) scale(.985);
  opacity: 0;
}
</style>
