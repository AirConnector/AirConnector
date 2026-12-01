<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowDown, Close, Collection, Connection, Cpu, Download, Key, Menu, Monitor, Setting, SwitchButton, UserFilled } from '@element-plus/icons-vue'
import { useAuthStore } from '@/stores/auth'
import { useTabsStore } from '@/stores/tabs'
import { adminApi, type VersionInfo } from '@/api/admin'
import { ElMessage } from 'element-plus'
import ChangePasswordDialog from './ChangePasswordDialog.vue'
import CommandPalette from './CommandPalette.vue'
import { closeTabTerminalSessions } from '@/utils/sessionBridge'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const tabsStore = useTabsStore()
const sidebarOpen = ref(false)
const passwordOpen = ref(false)
const versionInfo = ref<VersionInfo | null>(null)
const backingUp = ref(false)
const paletteOpen = ref(false)

interface NavItem {
  path: string
  label: string
  en: string
  icon: typeof Monitor
  badge?: number
}

const navItems = computed<NavItem[]>(() => {
  const items: NavItem[] = [
    { path: '/hosts', label: '主机资产', en: 'HOSTS', icon: Monitor },
    { path: '/workspace', label: '终端工作区', en: 'WORKSPACE', icon: Cpu, badge: tabsStore.tabs.length },
    { path: '/commands', label: '常用指令库', en: 'COMMANDS', icon: Collection },
    { path: '/credentials', label: '凭据库', en: 'CREDENTIALS', icon: Key },
  ]
  if (auth.isAdmin) {
    items.push({ path: '/users', label: '用户管理', en: 'USERS', icon: UserFilled })
  }
  return items
})

const pageTitle = computed(() => (typeof route.meta.title === 'string' ? route.meta.title : 'AirConnector'))
const pageSubtitle = computed(() => (typeof route.meta.subtitle === 'string' ? route.meta.subtitle : ''))
const isWorkspace = computed(() => Boolean(route.meta.workspace))
const initial = computed(() => auth.user?.username?.slice(0, 1).toUpperCase() || 'Q')

watch(
  () => route.path,
  () => {
    sidebarOpen.value = false
  },
)

function isActive(path: string) {
  return route.path === path || route.path.startsWith(`${path}/`)
}

function logout() {
  for (const tab of [...tabsStore.tabs]) {
    closeTabTerminalSessions(tab.key)
    tabsStore.close(tab.key)
  }
  auth.logout()
  void router.replace('/login')
}

async function handleAccount(command: string) {
  if (command === 'password') passwordOpen.value = true
  if (command === 'backup') await downloadBackup()
  if (command === 'logout') logout()
}

async function downloadBackup() {
  if (backingUp.value) return
  backingUp.value = true
  try {
    const blob = await adminApi.backup()
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `airconnector-backup-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, '-')}.db`
    link.style.display = 'none'
    document.body.appendChild(link)
    link.click()
    link.remove()
    setTimeout(() => URL.revokeObjectURL(url), 30_000)
    ElMessage.success('数据库备份已下载')
  } catch {
    ElMessage.error('数据库备份下载失败')
  } finally {
    backingUp.value = false
  }
}

function openPalette() {
  paletteOpen.value = true
}

function onGlobalKeydown(event: KeyboardEvent) {
  if ((event.ctrlKey || event.metaKey) && event.code === 'KeyK') {
    event.preventDefault()
    event.stopPropagation()
    openPalette()
  }
}

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown, true)
  window.addEventListener('airconnector:open-palette', openPalette)
  if (!auth.isAdmin) return
  void adminApi.version().then((info) => {
    versionInfo.value = info
  }).catch(() => {
    // Version metadata is optional in development builds.
  })
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown, true)
  window.removeEventListener('airconnector:open-palette', openPalette)
})
</script>

<template>
  <div class="app-shell">
    <div v-if="sidebarOpen" class="mobile-overlay" @click="sidebarOpen = false" />
    <aside class="sidebar" :class="{ open: sidebarOpen }">
      <div class="sidebar-top">
        <RouterLink to="/hosts" class="brand">
          <span class="brand-mark"><span class="prompt">&gt;</span><span class="cursor" /></span>
          <span class="brand-type">
            <strong>Air<span>Connector</span></strong>
            <small>WEBSSH CONTROL</small>
          </span>
        </RouterLink>
        <button class="mobile-close" type="button" aria-label="关闭菜单" @click="sidebarOpen = false">
          <el-icon><Close /></el-icon>
        </button>
      </div>

      <div class="nav-label">工作台</div>
      <nav class="sidebar-nav">
        <RouterLink
          v-for="item in navItems"
          :key="item.path"
          :to="item.path"
          class="nav-item"
          :class="{ active: isActive(item.path) }"
        >
          <span class="nav-icon"><el-icon><component :is="item.icon" /></el-icon></span>
          <span class="nav-copy">
            <span>{{ item.label }}</span>
            <small>{{ item.en }}</small>
          </span>
          <span v-if="item.badge" class="nav-badge">{{ item.badge }}</span>
        </RouterLink>
      </nav>

      <div class="sidebar-spacer" />

      <div class="edge-card">
        <div class="edge-orbit"><span class="dot" />单机模式</div>
        <strong>数据留在你的机器</strong>
        <p>SQLite WAL · AES-256-GCM</p>
        <div class="edge-stats">
          <span><b>1</b> 二进制</span>
          <span><b>0</b> 外部依赖</span>
        </div>
      </div>

      <div class="sidebar-footer">
        <span>AirConnector</span>
        <span v-if="auth.isAdmin">{{ versionInfo?.version || 'dev' }}</span>
        <span v-else>secure</span>
      </div>
    </aside>

    <main class="main-shell">
      <header class="topbar">
        <button class="menu-button" type="button" aria-label="打开菜单" @click="sidebarOpen = true">
          <el-icon><Menu /></el-icon>
        </button>
        <div class="topbar-heading">
          <div class="eyebrow">
            <span class="dot" />
            {{ isWorkspace ? 'LIVE SESSION' : 'CONTROL CENTER' }}
          </div>
          <h1>{{ pageTitle }}</h1>
          <p>{{ pageSubtitle }}</p>
        </div>

        <div class="topbar-actions">
          <div class="secure-pill">
            <el-icon><Connection /></el-icon>
            <span>端到端直连</span>
          </div>
          <el-dropdown trigger="click" @command="handleAccount">
            <button type="button" class="account-button">
              <span class="avatar">{{ initial }}</span>
              <span class="account-copy">
                <strong>{{ auth.user?.username || '—' }}</strong>
                <small>{{ auth.isAdmin ? '管理员' : '普通用户' }}</small>
              </span>
              <el-icon class="chev"><ArrowDown /></el-icon>
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="password">
                  <el-icon><Setting /></el-icon>修改密码
                </el-dropdown-item>
                <el-dropdown-item v-if="auth.isAdmin" command="backup" :disabled="backingUp">
                  <el-icon><Download /></el-icon>{{ backingUp ? '正在备份…' : '下载数据库备份' }}
                </el-dropdown-item>
                <el-dropdown-item command="logout" divided>
                  <el-icon><SwitchButton /></el-icon>退出登录
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </header>

      <section class="view-area" :class="{ workspace: isWorkspace }">
        <RouterView v-slot="{ Component }">
          <Transition name="page" mode="out-in">
            <component :is="Component" />
          </Transition>
        </RouterView>
      </section>
    </main>

    <ChangePasswordDialog v-model="passwordOpen" />
    <CommandPalette v-model="paletteOpen" />
  </div>
</template>

<style scoped>
.app-shell {
  min-height: 100vh;
  display: flex;
  background:
    radial-gradient(circle at 72% -15%, rgba(13, 157, 136, 0.08), transparent 30%),
    var(--bg);
}

.sidebar {
  position: fixed;
  z-index: 40;
  inset: 0 auto 0 0;
  width: 236px;
  display: flex;
  flex-direction: column;
  padding: 0 14px;
  color: #d6e3ee;
  background:
    linear-gradient(rgba(13, 157, 136, 0.035) 1px, transparent 1px),
    linear-gradient(90deg, rgba(13, 157, 136, 0.035) 1px, transparent 1px),
    radial-gradient(circle at 30% 8%, rgba(25, 185, 161, 0.14), transparent 34%),
    linear-gradient(172deg, #0c1828 0%, #0a1421 70%, #09131f 100%);
  background-size:
    28px 28px,
    28px 28px,
    auto,
    auto;
  border-right: 1px solid rgba(157, 197, 224, 0.08);
  box-shadow: 10px 0 40px rgba(8, 20, 34, 0.08);
}

.sidebar-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 82px;
  padding: 0 8px;
}

.brand {
  display: flex;
  align-items: center;
  gap: 11px;
}

.brand-mark {
  width: 39px;
  height: 39px;
  border-radius: 11px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  background: linear-gradient(145deg, rgba(25, 185, 161, 0.2), rgba(25, 185, 161, 0.06));
  border: 1px solid rgba(36, 205, 178, 0.32);
  box-shadow:
    inset 0 0 14px rgba(25, 185, 161, 0.1),
    0 8px 18px rgba(0, 0, 0, 0.18);
  color: var(--teal-bright);
  font-family: var(--font-mono);
  font-weight: 700;
  font-size: 17px;
}

.brand-mark .cursor {
  width: 6px;
  height: 14px;
  border-radius: 1px;
  background: #e3fbf7;
  opacity: 0.9;
  animation: blink 1.3s steps(1) infinite;
}

@keyframes blink {
  50% {
    opacity: 0.15;
  }
}

.brand-type {
  display: flex;
  flex-direction: column;
  line-height: 1.1;
}

.brand-type strong {
  color: #f5fbff;
  font-size: 18px;
  letter-spacing: -0.03em;
  font-weight: 750;
}

.brand-type strong span {
  color: var(--teal-bright);
}

.brand-type small {
  margin-top: 5px;
  font-family: var(--font-mono);
  color: #607b90;
  font-size: 8px;
  letter-spacing: 0.16em;
}

.nav-label {
  padding: 17px 13px 9px;
  color: #506a7e;
  font-size: 9.5px;
  font-weight: 650;
  letter-spacing: 0.17em;
}

.sidebar-nav {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.nav-item {
  position: relative;
  display: flex;
  align-items: center;
  gap: 11px;
  min-height: 52px;
  padding: 8px 10px;
  border-radius: 10px;
  color: #8da4b8;
  border: 1px solid transparent;
  transition:
    color 0.18s ease,
    background 0.18s ease,
    border-color 0.18s ease;
}

.nav-item:hover {
  color: #e6f2f9;
  background: rgba(132, 174, 203, 0.07);
}

.nav-item.active {
  color: #f4fffd;
  background: linear-gradient(100deg, rgba(25, 185, 161, 0.16), rgba(25, 185, 161, 0.055));
  border-color: rgba(28, 196, 170, 0.19);
}

.nav-item.active::before {
  content: '';
  position: absolute;
  left: -15px;
  top: 14px;
  bottom: 14px;
  width: 3px;
  border-radius: 0 3px 3px 0;
  background: var(--teal-bright);
  box-shadow: 0 0 14px rgba(25, 185, 161, 0.55);
}

.nav-icon {
  width: 30px;
  height: 30px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  background: rgba(145, 183, 208, 0.065);
  font-size: 16px;
}

.nav-item.active .nav-icon {
  color: var(--teal-bright);
  background: rgba(25, 185, 161, 0.12);
}

.nav-copy {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.nav-copy > span {
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.01em;
}

.nav-copy small {
  font-family: var(--font-mono);
  font-size: 7.5px;
  letter-spacing: 0.14em;
  color: #506a7e;
}

.nav-item.active .nav-copy small {
  color: rgba(73, 211, 188, 0.65);
}

.nav-badge {
  margin-left: auto;
  min-width: 20px;
  height: 20px;
  padding: 0 5px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  color: #062a24;
  background: var(--teal-bright);
  font-family: var(--font-mono);
  font-size: 10px;
  font-weight: 700;
}

.sidebar-spacer {
  flex: 1;
}

.edge-card {
  position: relative;
  padding: 15px;
  border-radius: 13px;
  background:
    radial-gradient(circle at 100% 0%, rgba(25, 185, 161, 0.13), transparent 48%),
    rgba(127, 167, 195, 0.075);
  border: 1px solid rgba(126, 172, 200, 0.12);
  overflow: hidden;
}

.edge-card::after {
  content: '';
  position: absolute;
  width: 80px;
  height: 80px;
  border: 1px solid rgba(25, 185, 161, 0.12);
  border-radius: 50%;
  right: -44px;
  top: -34px;
}

.edge-orbit {
  display: flex;
  align-items: center;
  gap: 6px;
  color: #7e9bb0;
  font-family: var(--font-mono);
  font-size: 8px;
  letter-spacing: 0.1em;
  text-transform: uppercase;
}

.edge-orbit .dot {
  width: 5px;
  height: 5px;
  box-shadow: 0 0 0 2px rgba(25, 185, 161, 0.1);
}

.edge-card strong {
  display: block;
  margin-top: 9px;
  color: #dceaf3;
  font-size: 12px;
  font-weight: 600;
}

.edge-card p {
  margin: 5px 0 12px;
  font-family: var(--font-mono);
  color: #5c788d;
  font-size: 8.5px;
}

.edge-stats {
  display: flex;
  gap: 8px;
}

.edge-stats span {
  flex: 1;
  padding: 6px 8px;
  border-radius: 7px;
  background: rgba(8, 20, 33, 0.36);
  color: #6f8ca1;
  font-size: 9px;
}

.edge-stats b {
  color: var(--teal-bright);
  font-family: var(--font-mono);
  margin-right: 2px;
}

.sidebar-footer {
  height: 50px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 8px;
  color: #3f5a70;
  font-family: var(--font-mono);
  font-size: 8.5px;
  letter-spacing: 0.06em;
}

.main-shell {
  flex: 1;
  min-width: 0;
  margin-left: 236px;
  display: flex;
  flex-direction: column;
}

.topbar {
  height: 94px;
  flex: 0 0 94px;
  display: flex;
  align-items: center;
  gap: 18px;
  padding: 0 30px;
  background: rgba(255, 255, 255, 0.7);
  backdrop-filter: blur(18px);
  border-bottom: 1px solid rgba(218, 227, 236, 0.8);
  position: sticky;
  top: 0;
  z-index: 25;
}

.topbar-heading {
  min-width: 0;
}

.eyebrow {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 5px;
  font-family: var(--font-mono);
  font-size: 8px;
  letter-spacing: 0.13em;
  color: #8b9aab;
}

.eyebrow .dot {
  width: 5px;
  height: 5px;
  box-shadow: 0 0 0 2px rgba(13, 157, 136, 0.1);
}

.topbar-heading h1 {
  margin: 0;
  font-size: 20px;
  line-height: 1.2;
  letter-spacing: -0.025em;
  font-weight: 720;
}

.topbar-heading p {
  margin: 3px 0 0;
  font-size: 11.5px;
  color: var(--muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.topbar-actions {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 14px;
}

.secure-pill {
  display: flex;
  align-items: center;
  gap: 6px;
  height: 29px;
  padding: 0 11px;
  border: 1px solid #dce8e6;
  border-radius: 99px;
  color: #4c756e;
  background: #f6fbfa;
  font-size: 10.5px;
  font-weight: 550;
}

.secure-pill .el-icon {
  color: var(--teal);
}

.account-button {
  display: flex;
  align-items: center;
  gap: 10px;
  border: 0;
  background: transparent;
  cursor: pointer;
  padding: 4px 3px 4px 4px;
  color: var(--ink);
}

.avatar {
  width: 35px;
  height: 35px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  background: linear-gradient(145deg, #123b42, #0b6f65);
  border: 2px solid #fff;
  box-shadow: 0 0 0 1px #d7e5e2;
  color: #eafffb;
  font-size: 13px;
  font-weight: 700;
}

.account-copy {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 1px;
}

.account-copy strong {
  font-size: 12px;
  font-weight: 650;
}

.account-copy small {
  color: var(--muted);
  font-size: 9.5px;
}

.chev {
  color: #8a9bab;
  font-size: 11px;
}

.view-area {
  flex: 1;
  min-height: 0;
  padding: 24px 30px 34px;
}

.view-area.workspace {
  padding: 18px 20px 20px;
  display: flex;
}

.view-area.workspace > :deep(*) {
  flex: 1;
  min-width: 0;
}

.menu-button,
.mobile-close {
  display: none;
  border: 0;
  background: transparent;
  color: var(--ink);
  cursor: pointer;
  font-size: 20px;
}

.mobile-overlay {
  display: none;
}

@media (max-width: 1020px) {
  .sidebar {
    transform: translateX(-102%);
    transition: transform 0.22s ease;
  }

  .sidebar.open {
    transform: translateX(0);
    box-shadow: 20px 0 60px rgba(5, 15, 25, 0.35);
  }

  .mobile-overlay {
    display: block;
    position: fixed;
    z-index: 35;
    inset: 0;
    background: rgba(4, 13, 23, 0.5);
    backdrop-filter: blur(2px);
  }

  .main-shell {
    margin-left: 0;
  }

  .menu-button {
    display: inline-flex;
  }

  .mobile-close {
    display: inline-flex;
    color: #b4c7d6;
  }

  .topbar {
    padding: 0 20px;
  }
}

@media (max-width: 680px) {
  .topbar {
    height: 78px;
    flex-basis: 78px;
    padding: 0 15px;
  }

  .topbar-heading p,
  .secure-pill,
  .account-copy,
  .chev {
    display: none;
  }

  .topbar-heading h1 {
    font-size: 18px;
  }

  .view-area {
    padding: 17px 15px 24px;
  }

  .view-area.workspace {
    padding: 10px;
  }
}
</style>
