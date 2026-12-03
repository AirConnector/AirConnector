<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { NButton, NButtonGroup, NSelect, NSplit, NTooltip } from 'naive-ui'
import {
  BookOpen,
  Columns2,
  Files,
  Fullscreen as FullScreen,
  RadioTower,
  RefreshCw,
  Rows2,
  Settings2,
  SquareTerminal,
} from 'lucide-vue-next'
import { useTabsStore, type WorkspaceTab } from '@/stores/tabs'
import { hostsApi } from '@/api/hosts'
import { displayHost } from '@/utils/format'
import CommandSidebar from './CommandSidebar.vue'
import TerminalPane from './TerminalPane.vue'
import SftpPane from './SftpPane.vue'
import TerminalAppearanceDialog from './TerminalAppearanceDialog.vue'
import type { Host, OSInfo, SessionBackendMode, TerminalLinkStatus } from '@/types'
import { closeTerminalSession, registerCommandExecutor } from '@/utils/sessionBridge'

type PaneID = 'a' | 'b'
type LayoutMode = 'single' | 'horizontal' | 'vertical'
interface PaneState {
  id: PaneID
  host: Host
  link: TerminalLinkStatus
  mode: SessionBackendMode
  tmuxName: string
  osName: string
  osVersion: string
  prettyName: string
}

const props = defineProps<{
  tab: WorkspaceTab
  active: boolean
}>()

const tabsStore = useTabsStore()
const terminalARef = ref<InstanceType<typeof TerminalPane>>()
const terminalBRef = ref<InstanceType<typeof TerminalPane>>()
const sftpRef = ref<InstanceType<typeof SftpPane>>()
const mode = ref(props.tab.mode)
const layout = ref<LayoutMode>('single')
const focusedPane = ref<PaneID>('a')
const broadcast = ref(false)
const appearanceOpen = ref(false)
const allHosts = ref<Host[]>([])
const storedCommandsState = localStorage.getItem('airconnector.commands.collapsed')
const commandsCollapsed = ref(storedCommandsState === '1' || (storedCommandsState === null && window.innerWidth <= 900))
const storedFilesState = localStorage.getItem('airconnector.files.collapsed')
const filesCollapsed = ref(storedFilesState === '1' || (storedFilesState === null && window.innerWidth <= 900))

function initialPane(id: PaneID, host: Host): PaneState {
  return {
    id,
    host,
    link: {
      state: 'connecting',
      wsState: 'connecting',
      sshState: 'reconnecting',
      attempt: 0,
      message: '正在建立 SSH 连接…',
    },
    mode: 'raw',
    tmuxName: '',
    osName: host.os_name || '',
    osVersion: host.os_version || '',
    prettyName: '',
  }
}

const secondaryHost = tabsStore.tabs.find((tab) => tab.key !== props.tab.key)?.host || props.tab.host
const panes = reactive<Record<PaneID, PaneState>>({
  a: initialPane('a', props.tab.host),
  b: initialPane('b', secondaryHost),
})
let unregisterCommandExecutor: (() => void) | null = null

const isSplit = computed(() => layout.value !== 'single')
const activePane = computed(() => panes[focusedPane.value])
const activeHost = computed(() => activePane.value.host)
const terminalVisible = computed(() => props.active)
const filesVisible = computed(() => props.active)
const commandsVisible = computed(() => props.active)
const endpoint = computed(() => displayHost(activeHost.value.host, activeHost.value.port))
const connectionStatus = computed(() => activePane.value.link.state)
const osName = computed(() => activePane.value.osName)
const osVersion = computed(() => activePane.value.osVersion)
const prettyName = computed(() => activePane.value.prettyName)

const hostOptions = computed(() => {
  const map = new Map<number, Host>()
  for (const tab of tabsStore.tabs) map.set(tab.host.id, tab.host)
  for (const host of allHosts.value) map.set(host.id, host)
  map.set(panes.a.host.id, panes.a.host)
  map.set(panes.b.host.id, panes.b.host)
  return Array.from(map.values()).sort((left, right) => left.name.localeCompare(right.name, 'zh-CN'))
})

const connectionLabel = computed(() => {
  switch (connectionStatus.value) {
    case 'connected':
      return 'LIVE'
    case 'connecting':
      return 'CONNECTING'
    case 'reconnecting':
      return 'RECONNECTING'
    default:
      return 'ERROR'
  }
})

const visiblePaneIDs = computed<PaneID[]>(() => (isSplit.value ? ['a', 'b'] : ['a']))
const paneHostOptions = computed(() => hostOptions.value.map((host) => ({ label: host.name, value: host.id })))

watch(
  () => props.tab.mode,
  (value) => {
    mode.value = value
  },
)

watch(
  () => [props.tab.osName, props.tab.osVersion],
  ([name, version]) => {
    if (panes.a.host.id !== props.tab.host.id) return
    if (name) panes.a.osName = name
    if (version) panes.a.osVersion = version
  },
)

watch([commandsCollapsed, filesCollapsed], () => {
  window.setTimeout(fitVisibleTerminals, 220)
})

watch(layout, () => {
  if (!isSplit.value) {
    broadcast.value = false
    focusedPane.value = 'a'
  }
  nextTick(() => window.setTimeout(fitVisibleTerminals, 40))
})

onMounted(() => {
  void loadHosts()
  unregisterCommandExecutor = registerCommandExecutor(props.tab.key, executeCommand)
})

onBeforeUnmount(() => {
  unregisterCommandExecutor?.()
  unregisterCommandExecutor = null
})

async function loadHosts() {
  try {
    allHosts.value = await hostsApi.list()
    if (panes.b.host.id === panes.a.host.id) {
      const alternative = allHosts.value.find((host) => host.id !== panes.a.host.id)
      if (alternative) {
        panes.b.host = alternative
        panes.b.link = { state: 'connecting', wsState: 'connecting', sshState: 'reconnecting', attempt: 0, message: '正在建立 SSH 连接…' }
        panes.b.osName = alternative.os_name || ''
        panes.b.osVersion = alternative.os_version || ''
        panes.b.prettyName = ''
      }
    }
  } catch {
    // The open tabs remain valid fallback options when host listing fails.
  }
}

function terminalFor(id: PaneID) {
  return id === 'a' ? terminalARef.value : terminalBRef.value
}

function fitVisibleTerminals() {
  for (const id of visiblePaneIDs.value) terminalFor(id)?.fit()
}

// Tab mode is kept in the store for session bookkeeping; the three-pane
// layout renders terminal and SFTP side by side, so there is no UI switch.
function setMode(next: 'terminal' | 'sftp') {
  if (mode.value === next) return
  mode.value = next
  tabsStore.setMode(props.tab.key, next)
}

function setLayout(next: LayoutMode) {
  if (next === 'single' && isSplit.value) closeTerminalSession(`${props.tab.key}:b`)
  layout.value = next
  if (next !== 'single') focusedPane.value = 'a'
}

function setFocusedPane(id: PaneID) {
  if (!isSplit.value) {
    focusedPane.value = 'a'
    return
  }
  focusedPane.value = id
}

function handleStatus(id: PaneID, value: TerminalLinkStatus) {
  panes[id].link = value
  if (id === 'a') tabsStore.setConnectionState(props.tab.key, value.state)
}

function handleSessionMeta(id: PaneID, meta: { mode: SessionBackendMode; tmuxName: string }) {
  panes[id].mode = meta.mode
  panes[id].tmuxName = meta.tmuxName
  if (id === 'a') tabsStore.setSessionMeta(props.tab.key, meta.mode, meta.tmuxName)
}

function paneWritable(id: PaneID) {
  const pane = panes[id]
  if (pane.link.state !== 'connected' || pane.link.sshState !== 'connected') return false
  return terminalFor(id)?.isWritable() === true
}

function handleOSInfo(id: PaneID, info: OSInfo) {
  const pane = panes[id]
  pane.osName = info.os_name
  pane.osVersion = info.os_version
  pane.prettyName = info.pretty_name
  const matchingTab = tabsStore.tabs.find((tab) => tab.host.id === pane.host.id)
  if (!matchingTab) return
  tabsStore.updateOS(matchingTab.key, info.os_name, info.os_version, info.pretty_name)
  tabsStore.updateHost(matchingTab.key, {
    ...matchingTab.host,
    os_name: info.os_name,
    os_version: info.os_version,
  })
}

function selectPaneHost(id: PaneID, hostId: number) {
  const host = hostOptions.value.find((item) => item.id === hostId)
  if (!host || panes[id].host.id === host.id) return
  closeTerminalSession(`${props.tab.key}:${id}`)
  if (id === 'a') tabsStore.setSession(props.tab.key, '')
  panes[id].host = host
  panes[id].link = { state: 'connecting', wsState: 'connecting', sshState: 'reconnecting', attempt: 0, message: '正在建立 SSH 连接…' }
  panes[id].osName = host.os_name || ''
  panes[id].osVersion = host.os_version || ''
  panes[id].prettyName = ''
  focusedPane.value = id
  nextTick(() => window.setTimeout(() => terminalFor(id)?.fit(), 50))
}

function toggleBroadcast() {
  if (!isSplit.value) return
  broadcast.value = !broadcast.value
  if (broadcast.value) terminalFor(focusedPane.value)?.focus()
}

function broadcastInput(data: string) {
  if (!broadcast.value || !isSplit.value) return
  for (const id of visiblePaneIDs.value) {
    if (!paneWritable(id)) continue
    terminalFor(id)?.sendRaw(data)
  }
}

async function executeCommand(content: string) {
  const command = content.trimEnd() + '\r'
  await nextTick()
  if (broadcast.value && isSplit.value) {
    for (const id of visiblePaneIDs.value) {
      if (!paneWritable(id)) continue
      terminalFor(id)?.sendRaw(command)
    }
  } else {
    terminalFor(focusedPane.value)?.sendRaw(command)
  }
  terminalFor(focusedPane.value)?.focus()
}

function toggleCommands() {
  commandsCollapsed.value = !commandsCollapsed.value
}

function toggleFiles() {
  filesCollapsed.value = !filesCollapsed.value
}

function refreshTerminal() {
  sftpRef.value?.refresh()
  terminalFor(focusedPane.value)?.reconnect()
}

function quoteShell(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`
}

function openTerminalAt(path: string) {
  void (async () => {
    await nextTick()
    const target = isSplit.value
      ? panes[focusedPane.value].host.id === activeHost.value.id
        ? focusedPane.value
        : visiblePaneIDs.value.find((id) => panes[id].host.id === activeHost.value.id) || focusedPane.value
      : 'a'
    terminalFor(target)?.sendRaw(`cd ${quoteShell(path)}\r`)
    terminalFor(target)?.focus()
  })()
}
</script>


<template>
  <section class="session-pane" :class="{ active }">
    <header class="session-toolbar">
      <NButtonGroup size="small" class="layout-switch">
        <NTooltip :delay="300"><template #trigger><NButton quaternary :type="layout === 'single' ? 'primary' : 'default'" aria-label="单屏" @click="setLayout('single')"><template #icon><FullScreen :size="14" /></template></NButton></template>单屏</NTooltip>
        <NTooltip :delay="300"><template #trigger><NButton quaternary :type="layout === 'horizontal' ? 'primary' : 'default'" aria-label="左右分屏" @click="setLayout('horizontal')"><template #icon><Columns2 :size="14" /></template></NButton></template>左右分屏</NTooltip>
        <NTooltip :delay="300"><template #trigger><NButton quaternary :type="layout === 'vertical' ? 'primary' : 'default'" aria-label="上下分屏" @click="setLayout('vertical')"><template #icon><Rows2 :size="14" /></template></NButton></template>上下分屏</NTooltip>
      </NButtonGroup>

      <div class="session-identity">
        <span class="connection-state" :class="connectionStatus">
          <i />
          {{ connectionLabel }}
        </span>
        <span class="identity-divider" />
        <span class="identity-host">{{ activeHost.name }}</span>
        <span class="identity-endpoint mono">{{ activeHost.username }}@{{ endpoint }}</span>
      </div>

      <div class="session-actions">
        <button
          v-if="isSplit"
          type="button"
          class="broadcast-button"
          :class="{ active: broadcast }"
          @click="toggleBroadcast"
        >
          <RadioTower :size="14" />
          <span>广播{{ broadcast ? '中' : '' }}</span>
        </button>
        <span v-if="osName" class="detected-os">
          <span class="os-dot" />
          {{ osName }} {{ osVersion }}
          <NTooltip v-if="prettyName"><template #trigger><span class="os-info">?</span></template>{{ prettyName }}</NTooltip>
        </span>
        <NTooltip :delay="300"><template #trigger><NButton quaternary circle size="small" class="tool-button" aria-label="终端外观" @click="appearanceOpen = true"><template #icon><Settings2 :size="15" /></template></NButton></template>终端外观</NTooltip>
        <NTooltip><template #trigger><NButton quaternary circle size="small" class="tool-button" :class="{ on: !commandsCollapsed }" aria-label="快捷指令面板" @click="toggleCommands"><template #icon><BookOpen :size="15" /></template></NButton></template>{{ commandsCollapsed ? '展开快捷指令' : '收起快捷指令' }}</NTooltip>
        <NTooltip><template #trigger><NButton quaternary circle size="small" class="tool-button" :class="{ on: !filesCollapsed }" aria-label="文件管理面板" @click="toggleFiles"><template #icon><Files :size="15" /></template></NButton></template>{{ filesCollapsed ? '展开文件管理' : '收起文件管理' }}</NTooltip>
        <NTooltip><template #trigger><NButton quaternary circle size="small" class="tool-button" aria-label="刷新当前视图" @click="refreshTerminal"><template #icon><RefreshCw :size="15" /></template></NButton></template>刷新当前视图</NTooltip>
      </div>
    </header>

    <div class="session-body">
      <!-- 外层：文件管理(1) | 右侧主区；内层：终端(3) | 快捷指令(1)。两侧均可折叠为窄轨 -->
      <NSplit
        direction="horizontal"
        :default-size="filesCollapsed ? 0.04 : 0.2"
        :watch-props="['defaultSize']"
        :max="filesCollapsed ? 0.04 : 0.32"
        :min="filesCollapsed ? 0.04 : 0.12"
        :disabled="commandsCollapsed"
        class="session-split"
        @update:size="fitVisibleTerminals"
      >
        <template #1>
          <SftpPane
            ref="sftpRef"
            :key="`sftp-${activeHost.id}`"
            :host="activeHost"
            :visible="filesVisible"
            :collapsed="filesCollapsed"
            @update:collapsed="filesCollapsed = $event"
            @open-terminal="openTerminalAt"
          />
        </template>

        <template #2>
          <div class="primary-pane">
            <NSplit
              direction="horizontal"
              :default-size="commandsCollapsed ? 1 : 0.75"
              :watch-props="['defaultSize']"
              :max="commandsCollapsed ? 1 : 0.88"
              :min="commandsCollapsed ? 1 : 0.5"
              :disabled="filesCollapsed"
              class="work-split"
              @update:size="fitVisibleTerminals"
            >
              <template #1>
                <NSplit
                  :direction="layout === 'vertical' ? 'vertical' : 'horizontal'"
                  :default-size="0.5"
                  :disabled="layout === 'single'"
                  class="terminal-layout"
                  :class="layout"
                  @update:size="fitVisibleTerminals"
                >
                  <template #1>
                    <div
                      class="terminal-pane"
                      :class="{ focused: focusedPane === 'a', broadcasting: broadcast && isSplit }"
                      @mousedown="setFocusedPane('a')"
                    >
                      <div v-if="isSplit" class="pane-header">
                        <span class="pane-status" :class="panes.a.link.state"><i />{{ panes.a.link.state === 'connected' ? 'LIVE' : panes.a.link.state.toUpperCase() }}</span>
                        <NSelect
                          :value="panes.a.host.id"
                          size="small"
                          class="pane-host-select"
                          :options="paneHostOptions"
                          @update:value="selectPaneHost('a', Number($event))"
                        />
                        <span v-if="panes.a.osName" class="pane-os mono">{{ panes.a.osName }} {{ panes.a.osVersion }}</span>
                      </div>
                      <TerminalPane
                        ref="terminalARef"
                        :key="`a-${panes.a.host.id}`"
                        :host="panes.a.host"
                        :visible="terminalVisible"
                        :broadcast="broadcast && isSplit"
                        :session-key="`${tab.key}:a`"
                        :session-id="tab.sessionId"
                        :attach-tmux="tab.attachTmux"
                        @os-info="handleOSInfo('a', $event)"
                        @status="handleStatus('a', $event)"
                        @data="broadcastInput"
                        @session="tabsStore.setSession(tab.key, $event)"
                        @session-offset="tabsStore.setSessionOffset(tab.key, $event)"
                        @session-meta="handleSessionMeta('a', $event)"
                        @focus="setFocusedPane('a')"
                      />
                    </div>
                  </template>

                  <template v-if="isSplit" #2>
                    <div
                      class="terminal-pane"
                      :class="{ focused: focusedPane === 'b', broadcasting: broadcast }"
                      @mousedown="setFocusedPane('b')"
                    >
                      <div class="pane-header">
                        <span class="pane-status" :class="panes.b.link.state"><i />{{ panes.b.link.state === 'connected' ? 'LIVE' : panes.b.link.state.toUpperCase() }}</span>
                        <NSelect
                          :value="panes.b.host.id"
                          size="small"
                          class="pane-host-select"
                          :options="paneHostOptions"
                          @update:value="selectPaneHost('b', Number($event))"
                        />
                        <span v-if="panes.b.osName" class="pane-os mono">{{ panes.b.osName }} {{ panes.b.osVersion }}</span>
                      </div>
                      <TerminalPane
                        ref="terminalBRef"
                        :key="`b-${panes.b.host.id}`"
                        :host="panes.b.host"
                        :visible="terminalVisible"
                        :broadcast="broadcast"
                        :session-key="`${tab.key}:b`"
                        @os-info="handleOSInfo('b', $event)"
                        @status="handleStatus('b', $event)"
                        @data="broadcastInput"
                        @session-meta="handleSessionMeta('b', $event)"
                        @focus="setFocusedPane('b')"
                      />
                    </div>
                  </template>
                </NSplit>
              </template>

              <template #2>
                <CommandSidebar
                  v-if="commandsVisible"
                  :os-name="osName"
                  :os-version="osVersion"
                  :pretty-name="prettyName"
                  :collapsed="commandsCollapsed"
                  @update:collapsed="commandsCollapsed = $event"
                  @execute="executeCommand"
                />
              </template>
            </NSplit>
          </div>
        </template>
      </NSplit>
    </div>

    <TerminalAppearanceDialog v-model="appearanceOpen" />
  </section>
</template>


<style scoped>
.session-pane { height: 100%; min-height: 0; display: flex; flex-direction: column; gap: 6px; }
.session-toolbar { height: 36px; flex: 0 0 36px; display: flex; align-items: center; gap: 10px; min-width: 0; }
.session-identity { display: flex; align-items: center; gap: 7px; min-width: 0; }
.connection-state { display: inline-flex; align-items: center; gap: 4px; color: var(--ac-text-muted); font-family: var(--font-mono); font-size: 9px; }
.connection-state i { width: 5px; height: 5px; border-radius: 50%; background: var(--ac-text-muted); }
.connection-state.connected { color: var(--ac-success); }
.connection-state.connected i { background: var(--ac-success); }
.connection-state.connecting, .connection-state.reconnecting { color: var(--ac-warning); }
.connection-state.connecting i, .connection-state.reconnecting i { background: var(--ac-warning); animation: pulse 1s infinite; }
.connection-state.failed { color: var(--ac-error); }
.connection-state.failed i { background: var(--ac-error); }
@keyframes pulse { 50% { opacity: .35; } }
.identity-divider { width: 1px; height: 11px; background: var(--ac-border); }
.identity-host { color: var(--ac-text); font-size: 11px; font-weight: 600; white-space: nowrap; }
.identity-endpoint { color: var(--ac-text-muted); font-size: 10px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.session-actions { margin-left: auto; display: flex; align-items: center; gap: 6px; }
.layout-switch { display: flex; align-items: center; }
.broadcast-button { height: 26px; padding: 0 8px; display: inline-flex; align-items: center; gap: 4px; border: 1px solid var(--ac-border); border-radius: 5px; background: var(--ac-panel); color: var(--ac-text-secondary); font-size: 10px; cursor: pointer; }
.broadcast-button.active { border-color: var(--ac-accent); color: var(--ac-accent); background: color-mix(in srgb, var(--ac-accent) 10%, var(--ac-panel)); }
.detected-os { display: inline-flex; align-items: center; gap: 5px; height: 24px; padding: 0 7px; border-radius: 5px; background: var(--ac-panel); border: 1px solid var(--ac-border); color: var(--ac-text-secondary); font-family: var(--font-mono); font-size: 9px; white-space: nowrap; }
.os-dot { width: 4px; height: 4px; border-radius: 50%; background: var(--ac-success); }
.os-info { width: 12px; height: 12px; display: inline-flex; align-items: center; justify-content: center; border-radius: 50%; background: var(--ac-panel-raised); color: var(--ac-text-secondary); font-size: 8px; cursor: help; }
.tool-button { color: var(--ac-text-secondary); }
.tool-button.on { color: var(--ac-primary); }
.session-body { flex: 1; min-height: 0; display: flex; gap: 8px; position: relative; }
/* Nested splits own the 1:3:1 three-pane ratio; panes stretch children. */
.session-split { flex: 1; min-width: 0; min-height: 0; }
.work-split { flex: 1; min-width: 0; min-height: 0; }
/* Outer NSplit owns the workspace/sidebar ratio; its panes (n-split-pane-1/2)
   must stretch their children (SFTP shell, command sidebar, terminal split). */
.session-body > :deep(.n-split) { flex: 1; min-width: 0; min-height: 0; }
.session-body :deep(.n-split-pane-1),
.session-body :deep(.n-split-pane-2) { display: flex; flex-direction: column; min-width: 0; min-height: 0; overflow: hidden; }
.primary-pane { flex: 1; min-width: 0; min-height: 0; display: flex; flex-direction: column; }
.primary-pane > :deep(*) { flex: 1; min-height: 0; }
.terminal-layout { flex: 1; min-height: 0; }
.terminal-layout :deep(.n-split-pane-1),
.terminal-layout :deep(.n-split-pane-2) { display: flex; flex-direction: column; min-width: 0; min-height: 0; overflow: hidden; }
.terminal-layout :deep(.n-split-pane-1) > .terminal-pane,
.terminal-layout :deep(.n-split-pane-2) > .terminal-pane { flex: 1; min-height: 0; }
.terminal-pane { min-width: 0; min-height: 0; display: flex; flex-direction: column; gap: 4px; border-radius: 6px; }
.terminal-pane.broadcasting { outline: 2px solid var(--ac-accent); outline-offset: 1px; }
.terminal-pane > :deep(.terminal-shell) { flex: 1; min-height: 0; }
.pane-header { height: 28px; flex: 0 0 28px; display: flex; align-items: center; gap: 6px; padding: 0 6px; border: 1px solid var(--ac-border); border-radius: 5px; background: var(--ac-panel); }
.terminal-pane.focused .pane-header { border-color: var(--ac-primary); }
.terminal-pane.broadcasting .pane-header { border-color: var(--ac-accent); }
.pane-status { display: inline-flex; align-items: center; gap: 4px; flex: 0 0 auto; color: var(--ac-text-muted); font-family: var(--font-mono); font-size: 8px; }
.pane-status i { width: 4px; height: 4px; border-radius: 50%; background: var(--ac-text-muted); }
.pane-status.connected { color: var(--ac-success); }
.pane-status.connected i { background: var(--ac-success); }
.pane-status.connecting, .pane-status.reconnecting { color: var(--ac-warning); }
.pane-status.connecting i, .pane-status.reconnecting i { background: var(--ac-warning); }
.pane-status.failed { color: var(--ac-error); }
.pane-status.failed i { background: var(--ac-error); }
.pane-host-select { width: 150px; }
.pane-os { margin-left: auto; color: var(--ac-text-muted); font-size: 9px; white-space: nowrap; }
@media (max-width: 760px) {
  .session-identity .identity-endpoint, .detected-os, .session-identity .identity-divider { display: none; }
  .pane-os { display: none; }
  .pane-host-select { flex: 1; width: auto; }
}
@media (max-width: 900px) {
  .session-identity .identity-endpoint { max-width: 160px; }
}
</style>
