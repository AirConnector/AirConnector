<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NIcon, NInput, NModal, NScrollbar, type InputInst } from 'naive-ui'
import { ArrowRight, Cpu, List, Monitor, Search } from 'lucide-vue-next'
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
const inputRef = ref<InputInst>()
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
  <NModal
    :show="modelValue"
    preset="card"
    size="small"
    :bordered="false"
    class="palette-modal"
    :style="{ width: 'min(690px, calc(100vw - 30px))' }"
    :mask-closable="true"
    @update:show="emit('update:modelValue', $event)"
  >
    <div class="palette-panel" @keydown="onKeydown">
      <div class="palette-search">
        <NInput
          ref="inputRef"
          v-model:value="query"
          :bordered="false"
          placeholder="搜索主机、会话或常用指令…"
          autocomplete="off"
          :input-props="{ spellcheck: 'false', 'aria-label': '搜索主机、会话或常用指令' }"
        >
          <template #prefix><NIcon :size="17"><Search /></NIcon></template>
        </NInput>
        <kbd>Esc</kbd>
      </div>

      <NScrollbar class="palette-body">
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
                <NIcon :size="15">
                  <Monitor v-if="item.kind === 'host'" />
                  <Cpu v-else-if="item.kind === 'session'" />
                  <List v-else />
                </NIcon>
              </span>
              <span class="item-copy">
                <strong>{{ item.title }}</strong>
                <small>{{ item.subtitle }}</small>
              </span>
              <span class="item-meta">{{ item.meta }}</span>
              <NIcon class="item-enter" :size="12"><ArrowRight /></NIcon>
            </button>
          </section>
        </template>
      </NScrollbar>

      <footer class="palette-foot">
        <span><kbd>↑</kbd><kbd>↓</kbd> 选择</span>
        <span><kbd>Enter</kbd> 打开 / 执行</span>
        <span><kbd>Esc</kbd> 关闭</span>
        <span v-if="!activeTab" class="palette-hint">暂无活跃终端，仅显示主机与会话</span>
      </footer>
    </div>
  </NModal>

  <CommandParamsDialog
    v-model="paramsOpen"
    :content="pendingContent"
    :command-title="pendingTitle"
    @confirm="confirmParameters"
  />
</template>

<style scoped>
.palette-modal :deep(.n-card__content) { padding: 0; }
.palette-panel {
  max-height: min(680px, 74vh);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border-radius: inherit;
  background: var(--ac-panel);
}
.palette-search {
  height: 57px;
  flex: 0 0 57px;
  padding: 0 16px;
  display: flex;
  align-items: center;
  gap: 10px;
  border-bottom: 1px solid var(--ac-border-soft);
  color: var(--ac-text-secondary);
}
.palette-search .n-input { flex: 1; min-width: 0; font-size: 15px; }
kbd {
  padding: 2px 5px;
  border: 1px solid var(--ac-border);
  border-radius: 4px;
  background: var(--ac-panel-inset);
  color: var(--ac-text-muted);
  font-family: var(--font-mono, monospace);
  font-size: 8px;
}
.palette-body { flex: 1; min-height: 80px; padding: 7px 7px 10px; }
.palette-state {
  min-height: 120px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: var(--ac-text-muted);
  font-size: 10px;
  text-align: center;
}
.palette-state small { color: var(--ac-text-secondary); font-size: 9px; }
.palette-state.error { color: var(--ac-error); }
.palette-state .loading-ring {
  width: 17px;
  height: 17px;
  border: 2px solid var(--ac-border);
  border-top-color: var(--ac-primary);
  border-radius: 50%;
  animation: spin .8s linear infinite;
}
@keyframes spin { to { transform: rotate(360deg); } }
.palette-group { margin-bottom: 5px; }
.palette-group-title {
  padding: 8px 10px 4px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: var(--ac-text-muted);
  font-family: var(--font-mono, monospace);
  font-size: 7px;
  letter-spacing: 0.09em;
}
.palette-group-title b { color: var(--ac-text-secondary); font-weight: 400; }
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
  color: var(--ac-text);
  text-align: left;
  cursor: pointer;
}
.palette-item.active { border-color: var(--ac-border); background: var(--ac-hover); }
.item-icon {
  width: 29px;
  height: 29px;
  flex: 0 0 29px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 7px;
  background: var(--ac-panel-raised);
  color: var(--ac-primary);
}
.item-icon.session { color: var(--ac-success); }
.item-icon.command { color: var(--ac-warning); }
.item-copy { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
.item-copy strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 10.5px; font-weight: 620; }
.item-copy small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ac-text-secondary);
  font-family: var(--font-mono, monospace);
  font-size: 7.5px;
}
.item-meta { flex: 0 0 auto; color: var(--ac-text-muted); font-size: 8px; }
.item-enter { flex: 0 0 auto; color: var(--ac-text-muted); }
.palette-item.active .item-enter { color: var(--ac-primary); }
.palette-foot {
  height: 31px;
  flex: 0 0 31px;
  padding: 0 13px;
  display: flex;
  align-items: center;
  gap: 14px;
  border-top: 1px solid var(--ac-border-soft);
  color: var(--ac-text-muted);
  font-size: 8px;
}
.palette-foot span { display: flex; align-items: center; gap: 3px; }
.palette-hint { margin-left: auto; color: var(--ac-warning); }
</style>
