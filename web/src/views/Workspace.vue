<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { NButton, NDropdown } from 'naive-ui'
import { BookOpen, Play, Plus, X } from 'lucide-vue-next'
import { dialog, message } from '@/utils/naiveApi'
import { useTabsStore } from '@/stores/tabs'
import { hostsApi } from '@/api/hosts'
import { apiError } from '@/api/client'
import { displayHost } from '@/utils/format'
import SessionPane from '@/components/SessionPane.vue'
import { closeTabTerminalSessions, detachTabTerminalSessions } from '@/utils/sessionBridge'

const router = useRouter()
const tabsStore = useTabsStore()
const booting = ref(false)
const contextTab = ref<(typeof tabsStore.tabs)[number] | null>(null)
const contextPosition = ref({ x: 0, y: 0 })
const contextOptions = computed(() => {
  const options = [
    { label: '重新连接', key: 'reconnect' },
    { label: '关闭其他标签', key: 'close-others' },
    { label: '关闭标签', key: 'close' },
  ]
  if (contextTab.value?.sessionMode === 'tmux' || contextTab.value?.sessionMode === 'screen') {
    options.unshift({ label: '后台挂起（保持远端任务运行）', key: 'detach' })
  }
  return options
})

const activeTab = computed(() => tabsStore.activeTab)

function selectTab(key: string) {
  tabsStore.setActive(key)
}

function closeTab(key: string) {
  closeTabTerminalSessions(key)
  tabsStore.close(key)
}

function openTabContextMenu(tab: (typeof tabsStore.tabs)[number], event: MouseEvent) {
  contextTab.value = tab
  contextPosition.value = {
    x: Math.min(event.clientX, window.innerWidth - 260),
    y: Math.min(event.clientY, window.innerHeight - 130),
  }
}

function closeTabContextMenu() {
  contextTab.value = null
}

function detachTab() {
  const tab = contextTab.value
  if (!tab) return
  if (tab.sessionMode === 'tmux' || tab.sessionMode === 'screen') detachTabTerminalSessions(tab.key)
  else closeTabTerminalSessions(tab.key)
  closeTabContextMenu()
  tabsStore.close(tab.key)
}

onBeforeUnmount(closeTabContextMenu)

function handleContextAction(key: string) {
  const tab = contextTab.value
  closeTabContextMenu()
  if (!tab) return
  if (key === 'detach') {
    contextTab.value = tab
    detachTab()
  } else if (key === 'close') closeTab(tab.key)
  else if (key === 'close-others') {
    for (const other of [...tabsStore.tabs]) {
      if (other.key !== tab.key) closeTab(other.key)
    }
  } else if (key === 'reconnect') {
    tabsStore.setActive(tab.key)
    window.dispatchEvent(new CustomEvent('airconnector:reconnect-tab', { detail: tab.key }))
  }
}

async function closeAll() {
  if (!tabsStore.tabs.length) return
  try {
    await new Promise<void>((resolve, reject) => {
    dialog.warning({
      title: '关闭全部标签',
      content: '关闭全部工作标签会终止当前所有 SSH 会话。',
      positiveText: '全部关闭',
      negativeText: '取消',
      onPositiveClick: () => resolve(),
      onNegativeClick: () => reject(new Error('cancel')),
      onClose: () => reject(new Error('cancel')),
    })
  })
    for (const tab of [...tabsStore.tabs]) {
      closeTabTerminalSessions(tab.key)
      tabsStore.close(tab.key)
    }
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') message.error(apiError(error))
  }
}

function goHosts() {
  void router.push('/hosts')
}

onMounted(async () => {
  if (tabsStore.tabs.length && !tabsStore.activeKey) {
    tabsStore.setActive(tabsStore.tabs[0].key)
  }
  const hostID = Number(new URLSearchParams(window.location.search).get('host') || 0)
  if (!hostID) return
  if (tabsStore.tabs.some((tab) => tab.host.id === hostID)) {
    tabsStore.setActive(`host-${hostID}`)
    return
  }
  booting.value = true
  try {
    const host = await hostsApi.get(hostID)
    tabsStore.open(host)
  } catch (error) {
    message.error(apiError(error))
  } finally {
    booting.value = false
  }
})
</script>

<template>
  <div class="workspace-page">
    <div class="workspace-tabbar">
      <div class="tabs-scroll">
        <button
          v-for="tab in tabsStore.tabs"
          :key="tab.key"
          type="button"
          class="workspace-tab"
          :class="{ active: tab.key === tabsStore.activeKey }"
          @click="selectTab(tab.key)"
          @contextmenu.prevent="openTabContextMenu(tab, $event)"
        >
          <span class="tab-link-dot" :class="tab.connectionState || 'connecting'" :title="`链路状态：${tab.connectionState || 'connecting'}`" />
          <span class="tab-status" :class="{ terminal: tab.mode === 'terminal' }">
            <component :is="tab.mode === 'terminal' ? Play : BookOpen" :size="13" />
          </span>
          <span class="tab-copy">
            <strong>{{ tab.host.name }}</strong>
            <small class="mono">{{ tab.host.username }}@{{ displayHost(tab.host.host, tab.host.port) }}</small>
          </span>
          <span class="tab-close" @click.stop="closeTab(tab.key)">
            <X :size="13" />
          </span>
        </button>
        <button type="button" class="tab-add" title="连接新主机" @click="goHosts">
          <Plus :size="16" />
        </button>
      </div>
      <div class="tabbar-right">
        <span v-if="activeTab" class="workspace-mode">
          {{ activeTab.mode === 'terminal' ? 'SSH SESSION' : 'SFTP SESSION' }}
        </span>
        <button v-if="tabsStore.tabs.length > 1" type="button" class="close-all" @click="closeAll">关闭全部</button>
      </div>
    </div>

    <div class="workspace-body">
      <div v-if="!tabsStore.tabs.length && !booting" class="workspace-empty">
        <div class="empty-art">
          <div class="empty-screen">
            <span class="line"><b>&gt;</b> AirConnector connect</span>
            <span class="line dim">waiting for host…</span>
            <span class="line cursor-line"><b>&gt;</b><i /></span>
          </div>
          <span class="orbit one" />
          <span class="orbit two" />
        </div>
        <span class="empty-kicker">NO ACTIVE SESSION</span>
        <h2>打开一个终端会话</h2>
        <p>从主机资产中选择目标服务器，开始 SSH 终端或 SFTP 文件管理。</p>
        <NButton type="primary" size="small" @click="goHosts"><template #icon><Plus :size="14" /></template>选择主机</NButton>
        <div class="empty-features">
          <span><i /> WebSocket PTY</span>
          <span><i /> 系统自动识别</span>
          <span><i /> 凭据加密</span>
        </div>
      </div>

      <div v-else-if="booting" class="workspace-loading">
        <span class="spinner" />
        正在载入主机…
      </div>

      <SessionPane
        v-for="tab in tabsStore.tabs"
        v-show="tab.key === tabsStore.activeKey"
        :key="tab.key"
        :tab="tab"
        :active="tab.key === tabsStore.activeKey"
      />
    </div>

    <NDropdown
      v-if="contextTab"
      trigger="manual"
      placement="bottom-start"
      :show="true"
      :x="contextPosition.x"
      :y="contextPosition.y"
      :options="contextOptions"
      @select="handleContextAction"
      @clickoutside="closeTabContextMenu"
    />
  </div>
</template>

<style scoped>
.workspace-page { height: 100vh; display: flex; flex-direction: column; min-width: 0; background: var(--ac-canvas); }
.workspace-tabbar { height: 36px; flex: 0 0 36px; display: flex; align-items: stretch; border-bottom: 1px solid var(--ac-border); background: var(--ac-panel-inset); }
.tabs-scroll { flex: 1; min-width: 0; display: flex; align-items: stretch; overflow-x: auto; overflow-y: hidden; }
.tabs-scroll::-webkit-scrollbar { height: 3px; }
.workspace-tab { position: relative; flex: 0 0 auto; max-width: 230px; min-width: 130px; height: 36px; display: flex; align-items: center; gap: 7px; padding: 0 8px; border: 0; border-right: 1px solid var(--ac-border-soft); background: transparent; color: var(--ac-text-secondary); cursor: pointer; text-align: left; }
.workspace-tab:hover { background: var(--ac-hover); color: var(--ac-text); }
.workspace-tab.active { background: var(--ac-panel); color: var(--ac-text); box-shadow: inset 0 2px var(--ac-primary); }
.tab-link-dot { width: 6px; height: 6px; flex-shrink: 0; border-radius: 50%; background: var(--ac-warning); }
.tab-link-dot.connected { background: var(--ac-success); }
.tab-link-dot.reconnecting, .tab-link-dot.connecting { background: var(--ac-warning); animation: tab-pulse 1s infinite; }
.tab-link-dot.failed { background: var(--ac-error); }
@keyframes tab-pulse { 50% { opacity: .35; } }
.tab-status { display: flex; color: var(--ac-text-muted); }
.tab-status.terminal { color: var(--ac-primary); }
.tab-copy { min-width: 0; flex: 1; display: flex; flex-direction: column; gap: 1px; }
.tab-copy strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11px; font-weight: 550; }
.tab-copy small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 9px; color: var(--ac-text-muted); }
.tab-close { display: flex; padding: 2px; border-radius: 3px; color: var(--ac-text-muted); }
.tab-close:hover { background: var(--ac-panel-raised); color: var(--ac-error); }
.tab-add { width: 34px; border: 0; background: transparent; color: var(--ac-text-secondary); cursor: pointer; display: grid; place-items: center; }
.tab-add:hover { color: var(--ac-primary); background: var(--ac-hover); }
.tabbar-right { display: flex; align-items: center; gap: 8px; padding: 0 10px; }
.workspace-mode { font: 9px var(--font-mono); letter-spacing: .06em; color: var(--ac-text-muted); }
.close-all { border: 0; background: transparent; color: var(--ac-text-secondary); font-size: 10px; cursor: pointer; }
.close-all:hover { color: var(--ac-error); }
.workspace-body { flex: 1; min-height: 0; padding: 8px; }
.workspace-empty { height: 100%; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 10px; color: var(--ac-text-secondary); }
.workspace-empty h2 { margin: 0; font-size: 18px; color: var(--ac-text); }
.workspace-empty p { margin: 0 0 8px; font-size: 12px; }
.empty-art { margin-bottom: 10px; }
.empty-screen { width: 260px; padding: 14px; border: 1px solid var(--ac-border); border-radius: 6px; background: var(--ac-terminal-bg); font: 11px/1.9 var(--font-mono); }
.empty-screen .line { display: block; }
.empty-screen b { color: var(--ac-primary); }
.empty-screen .dim { color: var(--ac-text-muted); }
.cursor-line i { display: inline-block; width: 6px; height: 12px; margin-left: 4px; background: var(--ac-primary); animation: tab-pulse 1.2s steps(1) infinite; }
.empty-kicker { font: 9px var(--font-mono); letter-spacing: .12em; color: var(--ac-primary); }
.empty-features { display: flex; gap: 14px; margin-top: 12px; font-size: 10px; color: var(--ac-text-muted); }
.empty-features i { display: inline-block; width: 4px; height: 4px; margin-right: 4px; border-radius: 50%; background: var(--ac-success); }
.workspace-loading { height: 100%; display: grid; place-items: center; color: var(--ac-text-secondary); }
.spinner { width: 16px; height: 16px; border: 2px solid var(--ac-border); border-top-color: var(--ac-primary); border-radius: 50%; animation: spin .8s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
</style>
