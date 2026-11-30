<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { Collection, Files, Monitor, RefreshRight } from '@element-plus/icons-vue'
import { useTabsStore, type WorkspaceTab } from '@/stores/tabs'
import { displayHost } from '@/utils/format'
import CommandSidebar from './CommandSidebar.vue'
import TerminalPane from './TerminalPane.vue'
import SftpPane from './SftpPane.vue'
import type { OSInfo } from '@/types'

const props = defineProps<{
  tab: WorkspaceTab
  active: boolean
}>()

const tabsStore = useTabsStore()
const terminalRef = ref<InstanceType<typeof TerminalPane>>()
const sftpRef = ref<InstanceType<typeof SftpPane>>()
const mode = ref(props.tab.mode)
const storedSidebarState = localStorage.getItem('airconnector.sidebar.collapsed')
const sidebarCollapsed = ref(storedSidebarState === '1' || (storedSidebarState === null && window.innerWidth <= 900))
const connectionStatus = ref<'connecting' | 'connected' | 'disconnected' | 'error'>('connecting')
const osName = ref(props.tab.osName || props.tab.host.os_name || '')
const osVersion = ref(props.tab.osVersion || props.tab.host.os_version || '')
const prettyName = ref(props.tab.prettyName || '')

const terminalVisible = computed(() => props.active && mode.value === 'terminal')
const sftpVisible = computed(() => props.active && mode.value === 'sftp')
const sidebarVisible = computed(() => mode.value === 'terminal')
const endpoint = computed(() => displayHost(props.tab.host.host, props.tab.host.port))

const connectionLabel = computed(() => {
  switch (connectionStatus.value) {
    case 'connected':
      return 'LIVE'
    case 'connecting':
      return 'CONNECTING'
    case 'error':
      return 'ERROR'
    default:
      return 'OFFLINE'
  }
})

watch(
  () => props.tab.mode,
  (value) => {
    mode.value = value
  },
)

watch(
  () => [props.tab.osName, props.tab.osVersion],
  ([name, version]) => {
    if (name) osName.value = name
    if (version) osVersion.value = version
  },
)

watch(sidebarCollapsed, (value) => {
  localStorage.setItem('airconnector.sidebar.collapsed', value ? '1' : '0')
  window.setTimeout(() => terminalRef.value?.fit(), 220)
})

async function setMode(next: 'terminal' | 'sftp') {
  if (mode.value === next) return
  mode.value = next
  tabsStore.setMode(props.tab.key, next)
  await nextTick()
  if (next === 'terminal') {
    setTimeout(() => terminalRef.value?.fit(), 30)
  } else {
    setTimeout(() => sftpRef.value?.refresh(), 30)
  }
}

function handleOSInfo(info: OSInfo) {
  osName.value = info.os_name
  osVersion.value = info.os_version
  prettyName.value = info.pretty_name
  tabsStore.updateOS(props.tab.key, info.os_name, info.os_version, info.pretty_name)
  tabsStore.updateHost(props.tab.key, {
    ...props.tab.host,
    os_name: info.os_name,
    os_version: info.os_version,
  })
}

function executeCommand(content: string) {
  if (mode.value !== 'terminal') void setMode('terminal')
  terminalRef.value?.sendCommand(content)
}

function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value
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

      <div class="session-identity">
        <span class="connection-state" :class="connectionStatus">
          <i />
          {{ connectionLabel }}
        </span>
        <span class="identity-divider" />
        <span class="identity-host">{{ tab.host.name }}</span>
        <span class="identity-endpoint mono">{{ tab.host.username }}@{{ endpoint }}</span>
      </div>

      <div class="session-actions">
        <span v-if="osName" class="detected-os">
          <span class="os-dot" />
          {{ osName }} {{ osVersion }}
          <el-tooltip v-if="prettyName" :content="prettyName" placement="bottom">
            <span class="os-info">?</span>
          </el-tooltip>
        </span>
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
          <button
            type="button"
            class="tool-button"
            @click="mode === 'terminal' ? terminalRef?.reconnect() : sftpRef?.refresh()"
          >
            <el-icon><RefreshRight /></el-icon>
          </button>
        </el-tooltip>
      </div>
    </header>

    <div class="session-body">
      <div class="primary-pane">
        <TerminalPane
          ref="terminalRef"
          v-show="mode === 'terminal'"
          :host="tab.host"
          :visible="terminalVisible"
          @os-info="handleOSInfo"
          @status="connectionStatus = $event"
        />
        <SftpPane
          v-show="mode === 'sftp'"
          ref="sftpRef"
          :host="tab.host"
          :visible="sftpVisible"
          @open-terminal="setMode('terminal')"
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

.connection-state.error {
  color: #bf5860;
}

.connection-state.error i {
  background: #d8626b;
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
}
</style>
