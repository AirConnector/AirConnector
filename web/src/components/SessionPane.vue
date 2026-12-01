<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  Collection,
  Files,
  FullScreen,
  Grid,
  Monitor,
  Operation,
  Promotion,
  RefreshRight,
  Setting,
} from '@element-plus/icons-vue'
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
const storedSidebarState = localStorage.getItem('airconnector.sidebar.collapsed')
const sidebarCollapsed = ref(storedSidebarState === '1' || (storedSidebarState === null && window.innerWidth <= 900))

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
const terminalVisible = computed(() => props.active && mode.value === 'terminal')
const sftpVisible = computed(() => props.active && mode.value === 'sftp')
const sidebarVisible = computed(() => mode.value === 'terminal')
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

watch(sidebarCollapsed, (value) => {
  localStorage.setItem('airconnector.sidebar.collapsed', value ? '1' : '0')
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

async function setMode(next: 'terminal' | 'sftp') {
  if (mode.value === next) return
  mode.value = next
  tabsStore.setMode(props.tab.key, next)
  await nextTick()
  if (next === 'terminal') {
    setTimeout(fitVisibleTerminals, 30)
  } else {
    setTimeout(() => sftpRef.value?.refresh(), 30)
  }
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
  if (mode.value !== 'terminal') await setMode('terminal')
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

function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value
}

function refreshTerminal() {
  if (mode.value === 'sftp') {
    sftpRef.value?.refresh()
    return
  }
  terminalFor(focusedPane.value)?.reconnect()
}

function quoteShell(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`
}

function openTerminalAt(path: string) {
  void setMode('terminal').then(async () => {
    await nextTick()
    const target = isSplit.value
      ? panes[focusedPane.value].host.id === activeHost.value.id
        ? focusedPane.value
        : visiblePaneIDs.value.find((id) => panes[id].host.id === activeHost.value.id) || focusedPane.value
      : 'a'
    terminalFor(target)?.sendRaw(`cd ${quoteShell(path)}\r`)
    terminalFor(target)?.focus()
  })
}
</script>


<template>
  <section class="session-pane" :class="{ active }">
    <header class="session-toolbar">
      <div class="mode-switch">
        <button type="button" :class="{ active: mode === 'terminal' }" @click="setMode('terminal')">
          <el-icon><Monitor /></el-icon>
          <span>终端</span>
        </button>
        <button type="button" :class="{ active: mode === 'sftp' }" @click="setMode('sftp')">
          <el-icon><Files /></el-icon>
          <span>SFTP</span>
        </button>
      </div>

      <div v-if="mode === 'terminal'" class="layout-switch">
        <el-tooltip content="单屏" placement="bottom" :show-after="300">
          <button type="button" :class="{ active: layout === 'single' }" @click="setLayout('single')">
            <el-icon><FullScreen /></el-icon>
          </button>
        </el-tooltip>
        <el-tooltip content="左右分屏" placement="bottom" :show-after="300">
          <button type="button" :class="{ active: layout === 'horizontal' }" @click="setLayout('horizontal')">
            <el-icon><Grid /></el-icon>
          </button>
        </el-tooltip>
        <el-tooltip content="上下分屏" placement="bottom" :show-after="300">
          <button type="button" :class="{ active: layout === 'vertical' }" @click="setLayout('vertical')">
            <el-icon><Operation /></el-icon>
          </button>
        </el-tooltip>
      </div>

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
          v-if="mode === 'terminal' && isSplit"
          type="button"
          class="broadcast-button"
          :class="{ active: broadcast }"
          @click="toggleBroadcast"
        >
          <el-icon><Promotion /></el-icon>
          <span>广播{{ broadcast ? '中' : '' }}</span>
        </button>
        <span v-if="osName" class="detected-os">
          <span class="os-dot" />
          {{ osName }} {{ osVersion }}
          <el-tooltip v-if="prettyName" :content="prettyName" placement="bottom">
            <span class="os-info">?</span>
          </el-tooltip>
        </span>
        <el-tooltip content="终端外观" placement="bottom" :show-after="300">
          <button type="button" class="tool-button" @click="appearanceOpen = true">
            <el-icon><Setting /></el-icon>
          </button>
        </el-tooltip>
        <el-tooltip :content="mode === 'terminal' ? (sidebarCollapsed ? '展开指令面板' : '收起指令面板') : 'SFTP 模式'" placement="bottom">
          <button
            type="button"
            class="tool-button"
            :class="{ on: sidebarVisible && !sidebarCollapsed }"
            :disabled="!sidebarVisible"
            @click="toggleSidebar"
          >
            <el-icon><Collection /></el-icon>
          </button>
        </el-tooltip>
        <el-tooltip content="刷新当前视图" placement="bottom">
          <button type="button" class="tool-button" @click="refreshTerminal">
            <el-icon><RefreshRight /></el-icon>
          </button>
        </el-tooltip>
      </div>
    </header>

    <div class="session-body">
      <div class="primary-pane">
        <div v-show="mode === 'terminal'" class="terminal-layout" :class="layout">
          <div
            class="terminal-pane"
            :class="{ focused: focusedPane === 'a', broadcasting: broadcast && isSplit }"
            @mousedown="setFocusedPane('a')"
          >
            <div v-if="isSplit" class="pane-header">
              <span class="pane-status" :class="panes.a.link.state"><i />{{ panes.a.link.state === 'connected' ? 'LIVE' : panes.a.link.state.toUpperCase() }}</span>
              <el-select
                :model-value="panes.a.host.id"
                size="small"
                class="pane-host-select"
                @change="selectPaneHost('a', Number($event))"
              >
                <el-option
                  v-for="host in hostOptions"
                  :key="host.id"
                  :label="host.name"
                  :value="host.id"
                >
                  <span>{{ host.name }}</span>
                  <span class="option-host mono">{{ host.username }}@{{ displayHost(host.host, host.port) }}</span>
                </el-option>
              </el-select>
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

          <div
            v-if="isSplit"
            class="terminal-pane"
            :class="{ focused: focusedPane === 'b', broadcasting: broadcast }"
            @mousedown="setFocusedPane('b')"
          >
            <div class="pane-header">
              <span class="pane-status" :class="panes.b.link.state"><i />{{ panes.b.link.state === 'connected' ? 'LIVE' : panes.b.link.state.toUpperCase() }}</span>
              <el-select
                :model-value="panes.b.host.id"
                size="small"
                class="pane-host-select"
                @change="selectPaneHost('b', Number($event))"
              >
                <el-option
                  v-for="host in hostOptions"
                  :key="host.id"
                  :label="host.name"
                  :value="host.id"
                >
                  <span>{{ host.name }}</span>
                  <span class="option-host mono">{{ host.username }}@{{ displayHost(host.host, host.port) }}</span>
                </el-option>
              </el-select>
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
        </div>

        <SftpPane
          v-show="mode === 'sftp'"
          ref="sftpRef"
          :key="`sftp-${activeHost.id}`"
          :host="activeHost"
          :visible="sftpVisible"
          @open-terminal="openTerminalAt"
        />
      </div>

      <CommandSidebar
        v-if="sidebarVisible"
        :os-name="osName"
        :os-version="osVersion"
        :pretty-name="prettyName"
        :collapsed="sidebarCollapsed"
        @update:collapsed="sidebarCollapsed = $event"
        @execute="executeCommand"
      />
    </div>

    <TerminalAppearanceDialog v-model="appearanceOpen" />
  </section>
</template>


<style scoped>
.session-pane {
  height: 100%;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.session-toolbar {
  height: 46px;
  flex: 0 0 46px;
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 0 3px 0 4px;
  min-width: 0;
}

.mode-switch {
  display: flex;
  gap: 2px;
  padding: 3px;
  border-radius: 8px;
  background: #e9eff4;
  border: 1px solid #e0e8ef;
}

.mode-switch button {
  height: 28px;
  padding: 0 11px;
  display: flex;
  align-items: center;
  gap: 5px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: #718497;
  font-size: 10.5px;
  font-weight: 550;
  cursor: pointer;
}

.mode-switch button.active {
  color: #1b6156;
  background: #fff;
  box-shadow: 0 2px 6px rgba(17, 44, 66, 0.08);
}

.mode-switch .el-icon {
  font-size: 12px;
}

.session-identity {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.connection-state {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: #9babb8;
  font-family: var(--font-mono);
  font-size: 7px;
  letter-spacing: 0.09em;
}

.connection-state i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #c1cbd4;
}

.connection-state.connected {
  color: #269b85;
}

.connection-state.connected i {
  background: #25b69a;
  box-shadow: 0 0 0 2px rgba(37, 182, 154, 0.1);
}

.connection-state.connecting {
  color: #b08b43;
}

.connection-state.connecting i {
  background: #d5a246;
  animation: pulse 1s ease-in-out infinite;
}

.connection-state.failed {
  color: #bf5860;
}

.connection-state.failed i {
  background: #d8626b;
}

.connection-state.reconnecting {
  color: #b08b43;
}

.connection-state.reconnecting i {
  background: #d5a246;
  animation: pulse 1s ease-in-out infinite;
}

@keyframes pulse {
  50% {
    opacity: 0.35;
  }
}

.identity-divider {
  width: 1px;
  height: 11px;
  background: #dbe4eb;
}

.identity-host {
  color: #43586d;
  font-size: 10.5px;
  font-weight: 600;
  white-space: nowrap;
}

.identity-endpoint {
  color: #96a5b4;
  font-size: 8.5px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.session-actions {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 6px;
}

.layout-switch {
  display: flex;
  align-items: center;
  gap: 1px;
  padding: 2px;
  border: 1px solid #e2eaf0;
  border-radius: 7px;
  background: #f8fafb;
}

.layout-switch button {
  width: 25px;
  height: 24px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: #8294a5;
  cursor: pointer;
  font-size: 11px;
}

.layout-switch button:hover {
  background: #eef5f3;
  color: var(--teal);
}

.layout-switch button.active {
  background: #fff;
  color: #168c78;
  box-shadow: 0 1px 4px rgba(18, 45, 66, 0.08);
}

.broadcast-button {
  height: 27px;
  padding: 0 8px;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid #e6ddc9;
  border-radius: 6px;
  background: #fdfbf6;
  color: #927b51;
  font-size: 8.5px;
  cursor: pointer;
}

.broadcast-button:hover {
  border-color: #e4c78f;
  background: #fcf7eb;
}

.broadcast-button.active {
  border-color: #dfb968;
  background: #fbf1d8;
  color: #9b6e16;
  box-shadow: 0 0 0 3px rgba(217, 168, 71, 0.08);
}

.detected-os {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 25px;
  padding: 0 8px;
  border-radius: 6px;
  background: #edf7f5;
  border: 1px solid #dfefeb;
  color: #4e7d73;
  font-family: var(--font-mono);
  font-size: 8px;
  white-space: nowrap;
}

.os-dot {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #2bb79c;
}

.os-info {
  width: 12px;
  height: 12px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  background: #d8ebe7;
  color: #5f8b81;
  font-size: 7px;
  cursor: help;
}

.tool-button {
  width: 29px;
  height: 29px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid #dfe7ee;
  border-radius: 7px;
  background: #fff;
  color: #7e91a3;
  cursor: pointer;
  font-size: 12px;
}

.tool-button:hover {
  color: var(--teal);
  border-color: #cbe4df;
  background: #f8fcfb;
}

.tool-button.on {
  color: var(--teal);
  border-color: #cfe8e2;
  background: #f4fbf9;
}

.tool-button:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.session-body {
  flex: 1;
  min-height: 0;
  display: flex;
  gap: 9px;
  position: relative;
}

.primary-pane {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.primary-pane > :deep(*) {
  flex: 1;
  min-height: 0;
}

.terminal-layout {
  flex: 1;
  min-height: 0;
  display: grid;
  gap: 8px;
}

.terminal-layout.single {
  grid-template-columns: minmax(0, 1fr);
}

.terminal-layout.horizontal {
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
}

.terminal-layout.vertical {
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: minmax(0, 1fr) minmax(0, 1fr);
}

.terminal-pane {
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 4px;
  border-radius: 12px;
}

.terminal-pane > :deep(.terminal-shell) {
  flex: 1;
  min-height: 0;
}

.pane-header {
  height: 29px;
  flex: 0 0 29px;
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 0 6px;
  border: 1px solid #e2eaf0;
  border-radius: 8px;
  background: #fbfcfd;
  transition: border-color 0.15s ease, background 0.15s ease;
}

.terminal-pane.focused .pane-header {
  border-color: #b8ded7;
  background: #f6fbf9;
}

.terminal-pane.broadcasting .pane-header {
  border-color: #e5c580;
  background: #fdf8ec;
}

.pane-status {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex: 0 0 auto;
  color: #9aa9b6;
  font-family: var(--font-mono);
  font-size: 6.5px;
  letter-spacing: 0.04em;
}

.pane-status i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #c4ced7;
}

.pane-status.connected {
  color: #278f7c;
}

.pane-status.connected i {
  background: #28b69b;
  box-shadow: 0 0 0 2px rgba(40, 182, 155, 0.1);
}

.pane-status.connecting {
  color: #a88645;
}

.pane-status.connecting i {
  background: #d6aa58;
}

.pane-status.failed {
  color: #bd5e66;
}

.pane-status.failed i {
  background: #d86b73;
}

.pane-status.reconnecting {
  color: #ad8642;
}

.pane-status.reconnecting i {
  background: #d7a74e;
  animation: pulse 1s ease-in-out infinite;
}

.pane-host-select {
  width: 150px;
}

.pane-host-select :deep(.el-select__wrapper) {
  min-height: 23px;
  padding: 2px 7px;
  background: #fff;
  box-shadow: 0 0 0 1px #e4ebf0 inset;
  font-size: 9px;
}

.pane-os {
  margin-left: auto;
  padding-right: 4px;
  color: #7da198;
  font-size: 7px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.option-host {
  float: right;
  margin-left: 12px;
  color: #a4b1bc;
  font-size: 8px;
}

@media (max-width: 760px) {
  .session-toolbar {
    gap: 8px;
  }

  .session-identity .identity-endpoint,
  .detected-os,
  .session-identity .identity-divider {
    display: none;
  }

  .mode-switch button {
    padding: 0 8px;
  }

  .mode-switch button span {
    display: none;
  }

  .identity-host {
    max-width: 100px;
    overflow: hidden;
    text-overflow: ellipsis;
    display: block;
  }

  .broadcast-button span {
    display: none;
  }

  .layout-switch button {
    width: 22px;
  }

  .pane-os {
    display: none;
  }

  .pane-host-select {
    flex: 1;
    width: auto;
  }
}

@media (max-width: 900px) {
  .terminal-layout.horizontal {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr) minmax(0, 1fr);
  }
}
</style>
