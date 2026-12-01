<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Close, Collection, Plus, VideoPlay } from '@element-plus/icons-vue'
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

async function closeAll() {
  if (!tabsStore.tabs.length) return
  try {
    await ElMessageBox.confirm('关闭全部工作标签会终止当前所有 SSH 会话。', '关闭全部标签', {
      type: 'warning',
      confirmButtonText: '全部关闭',
      cancelButtonText: '取消',
    })
    for (const tab of [...tabsStore.tabs]) {
      closeTabTerminalSessions(tab.key)
      tabsStore.close(tab.key)
    }
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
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
    ElMessage.error(apiError(error))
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
            <el-icon><component :is="tab.mode === 'terminal' ? VideoPlay : Collection" /></el-icon>
          </span>
          <span class="tab-copy">
            <strong>{{ tab.host.name }}</strong>
            <small class="mono">{{ tab.host.username }}@{{ displayHost(tab.host.host, tab.host.port) }}</small>
          </span>
          <span class="tab-close" @click.stop="closeTab(tab.key)">
            <el-icon><Close /></el-icon>
          </span>
        </button>
        <button type="button" class="tab-add" title="连接新主机" @click="goHosts">
          <el-icon><Plus /></el-icon>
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
        <el-button type="primary" :icon="Plus" @click="goHosts">选择主机</el-button>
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

    <Teleport to="body">
      <div v-if="contextTab" class="tab-context-layer" @mousedown="closeTabContextMenu">
        <div class="tab-context-menu" :style="{ left: `${contextPosition.x}px`, top: `${contextPosition.y}px` }" @mousedown.stop>
          <button
            v-if="contextTab.sessionMode === 'tmux' || contextTab.sessionMode === 'screen'"
            type="button"
            @click="detachTab"
          >
            后台挂起（保持远端任务运行）
          </button>
          <button type="button" class="danger" @click="closeTab(contextTab.key); closeTabContextMenu()">关闭标签页</button>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.workspace-page {
  flex: 1;
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
  height: calc(100vh - 132px);
}

.workspace-tabbar {
  height: 42px;
  flex: 0 0 42px;
  display: flex;
  align-items: stretch;
  gap: 10px;
  border-bottom: 1px solid #dfe7ee;
}

.tabs-scroll {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: stretch;
  gap: 3px;
  overflow-x: auto;
  overflow-y: hidden;
  padding-bottom: 1px;
}

.tabs-scroll::-webkit-scrollbar {
  height: 3px;
}

.workspace-tab {
  position: relative;
  flex: 0 0 auto;
  max-width: 270px;
  min-width: 150px;
  height: 38px;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0 9px 0 10px;
  border: 1px solid transparent;
  border-bottom: 0;
  border-radius: 8px 8px 0 0;
  background: transparent;
  color: #7a8da0;
  cursor: pointer;
  text-align: left;
  transition: background 0.15s ease;
}

.workspace-tab:hover {
  background: rgba(255, 255, 255, 0.58);
}

.workspace-tab.active {
  background: #fff;
  border-color: #dfe7ee;
  color: #21374a;
}

.workspace-tab.active::after {
  content: '';
  position: absolute;
  left: 8px;
  right: 8px;
  bottom: -1px;
  height: 2px;
  background: #fff;
}

.workspace-tab.active::before {
  content: '';
  position: absolute;
  left: 0;
  right: 0;
  top: 0;
  height: 2px;
  border-radius: 8px 8px 0 0;
  background: var(--teal);
}

.tab-status {
  width: 23px;
  height: 23px;
  flex: 0 0 23px;
  border-radius: 6px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: #eef2fb;
  color: #667ec5;
  font-size: 9px;
}

.tab-status.terminal {
  background: #eaf7f4;
  color: #138d79;
}

.tab-copy {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.tab-copy strong {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10.5px;
  font-weight: 600;
}

.tab-copy small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #9aa9b7;
  font-size: 7.5px;
}

.tab-close {
  width: 18px;
  height: 18px;
  flex: 0 0 18px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 4px;
  color: #a8b5c1;
  font-size: 9px;
}

.tab-close:hover {
  background: #f2dadd;
  color: #b84850;
}

.tab-add {
  width: 31px;
  flex: 0 0 31px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: #8c9dac;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
  margin: 1px 0 4px;
}

.tab-add:hover {
  background: #eaf3f1;
  color: var(--teal);
}

.tabbar-right {
  flex: 0 0 auto;
  display: flex;
  align-items: center;
  gap: 10px;
  padding-bottom: 2px;
}

.workspace-mode {
  color: #a3b0bc;
  font-family: var(--font-mono);
  font-size: 7.5px;
  letter-spacing: 0.1em;
}

.close-all {
  border: 0;
  background: transparent;
  color: #9aa9b6;
  font-size: 9px;
  cursor: pointer;
}

.close-all:hover {
  color: #bb4b53;
}

.workspace-body {
  flex: 1;
  min-height: 0;
  position: relative;
}

.workspace-empty {
  height: 100%;
  min-height: 420px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  border: 1px dashed #d9e3eb;
  border-radius: 14px;
  background:
    linear-gradient(rgba(34, 74, 99, 0.028) 1px, transparent 1px),
    linear-gradient(90deg, rgba(34, 74, 99, 0.028) 1px, transparent 1px),
    radial-gradient(circle at 50% 40%, rgba(13, 157, 136, 0.035), transparent 34%),
    rgba(255, 255, 255, 0.52);
  background-size:
    30px 30px,
    30px 30px,
    auto,
    auto;
}

.empty-art {
  position: relative;
  width: 190px;
  height: 130px;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 14px;
}

.empty-screen {
  position: relative;
  z-index: 2;
  width: 148px;
  height: 94px;
  padding: 15px 16px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  border-radius: 10px;
  background: #0a1725;
  box-shadow:
    0 22px 45px rgba(10, 26, 41, 0.18),
    0 0 0 1px #173143;
  text-align: left;
  font-family: var(--font-mono);
  font-size: 8px;
}

.empty-screen::before {
  content: '';
  position: absolute;
  top: 7px;
  left: 8px;
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #375566;
  box-shadow:
    8px 0 #375566,
    16px 0 #375566;
}

.line {
  color: #93acbb;
  margin-top: 3px;
}

.line:first-of-type {
  margin-top: 8px;
}

.line b {
  color: #2dd0b4;
  margin-right: 5px;
}

.line.dim {
  color: #4f6c80;
}

.cursor-line {
  display: flex;
  align-items: center;
  gap: 5px;
}

.cursor-line i {
  width: 5px;
  height: 9px;
  background: #9adfd3;
  animation: blink 1.2s steps(1) infinite;
}

@keyframes blink {
  50% {
    opacity: 0.2;
  }
}

.orbit {
  position: absolute;
  border-radius: 50%;
  border: 1px solid #d9e8e5;
}

.orbit.one {
  width: 182px;
  height: 118px;
  transform: rotate(-13deg);
}

.orbit.two {
  width: 130px;
  height: 160px;
  border-style: dashed;
  border-color: #e4dded;
  transform: rotate(28deg);
}

.empty-kicker {
  color: #9aacb9;
  font-family: var(--font-mono);
  font-size: 7.5px;
  letter-spacing: 0.13em;
}

.workspace-empty h2 {
  margin: 9px 0 7px;
  color: #21364a;
  font-size: 20px;
  letter-spacing: -0.035em;
  font-weight: 700;
}

.workspace-empty p {
  margin: 0 0 16px;
  max-width: 380px;
  color: #8495a5;
  font-size: 11px;
  line-height: 1.7;
}

.empty-features {
  display: flex;
  gap: 16px;
  margin-top: 22px;
  color: #a2b0bd;
  font-size: 8.5px;
}

.empty-features span {
  display: flex;
  align-items: center;
  gap: 5px;
}

.empty-features i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #7ecdc0;
}

.workspace-loading {
  height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  color: #8295a6;
  font-size: 11px;
}

.spinner {
  width: 17px;
  height: 17px;
  border: 2px solid #dce7ee;
  border-top-color: var(--teal);
  border-radius: 50%;
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}


.tab-link-dot {
  width: 5px;
  height: 5px;
  flex: 0 0 5px;
  border-radius: 50%;
  background: #b4c1cb;
}

.tab-link-dot.connected {
  background: #24ae92;
  box-shadow: 0 0 0 2px rgba(36, 174, 146, .1);
}

.tab-link-dot.reconnecting {
  background: #d8a445;
  animation: tab-pulse 1.1s ease-in-out infinite;
}

.tab-link-dot.failed {
  background: #d8676e;
}

@keyframes tab-pulse {
  50% { opacity: .3; }
}

.tab-context-layer {
  position: fixed;
  inset: 0;
  z-index: 130;
}

.tab-context-menu {
  position: fixed;
  width: 250px;
  padding: 5px;
  border-radius: 9px;
  border: 1px solid #dce6ed;
  background: #fff;
  box-shadow: 0 18px 48px rgba(16, 35, 51, .2);
}

.tab-context-menu button {
  width: 100%;
  min-height: 31px;
  padding: 5px 9px;
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: #536a7c;
  font-size: 9.5px;
  text-align: left;
  cursor: pointer;
}

.tab-context-menu button:hover {
  background: #f2f9f7;
  color: #178773;
}

.tab-context-menu button.danger:hover {
  background: #fdf0f0;
  color: #b84c53;
}

@media (max-width: 680px) {
  .workspace-page {
    height: calc(100vh - 98px);
  }

  .workspace-mode,
  .close-all {
    display: none;
  }

  .workspace-tab {
    min-width: 128px;
  }

  .tab-copy small {
    display: none;
  }
}
</style>
