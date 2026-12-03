<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, ref } from 'vue'
import { RouterLink, RouterView, useRoute, useRouter } from 'vue-router'
import { NAvatar, NButton, NDropdown, NIcon, NTooltip } from 'naive-ui'
import {
  Command,
  DatabaseBackup,
  FileKey2,
  LogOut,
  Moon,
  Network,
  Server,
  Settings2,
  SquareTerminal,
  Sun,
  Users,
} from 'lucide-vue-next'
import { useAuthStore } from '@/stores/auth'
import { useTabsStore } from '@/stores/tabs'
import { useTerminalPrefsStore } from '@/stores/terminalPrefs'
import { adminApi, type VersionInfo } from '@/api/admin'
import { message } from '@/utils/naiveApi'
import ChangePasswordDialog from './ChangePasswordDialog.vue'
import CommandPalette from './CommandPalette.vue'
import { closeTabTerminalSessions } from '@/utils/sessionBridge'

const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const tabsStore = useTabsStore()
const prefs = useTerminalPrefsStore()
const passwordOpen = ref(false)
const versionInfo = ref<VersionInfo | null>(null)
const backingUp = ref(false)
const paletteOpen = ref(false)

const navItems = computed(() => {
  const items = [
    { path: '/workspace', label: '工作台', icon: SquareTerminal, badge: tabsStore.tabs.length },
    { path: '/hosts', label: '主机资产', icon: Server },
    { path: '/credentials', label: '凭据库', icon: FileKey2 },
    { path: '/commands', label: '指令库', icon: Command },
  ]
  // User management only exists in multi-user deployments.
  if (auth.isAdmin && !auth.isSingleUser) items.push({ path: '/users', label: '用户管理', icon: Users })
  return items
})

const accountOptions = computed(() => [
  { label: '修改密码', key: 'password', icon: () => h(Settings2, { size: 15 }) },
  ...(auth.isAdmin
    ? [{ label: backingUp.value ? '正在备份…' : '数据库热备份', key: 'backup', icon: () => h(DatabaseBackup, { size: 15 }) }]
    : []),
  { label: `版本 ${versionInfo.value?.version || 'dev'}`, key: 'version', disabled: true },
  { type: 'divider', key: 'divider' },
  { label: '退出登录', key: 'logout', icon: () => h(LogOut, { size: 15 }) },
])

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

async function handleAccount(key: string) {
  if (key === 'password') passwordOpen.value = true
  if (key === 'backup') await downloadBackup()
  if (key === 'logout') logout()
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
    message.success('数据库备份已下载')
  } catch {
    message.error('数据库备份下载失败')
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
    <aside class="nav-rail" aria-label="主导航">
      <RouterLink to="/hosts" class="brand-mark" aria-label="AirConnector 首页">
        <span class="brand-prompt">&gt;</span><span class="brand-cursor" />
      </RouterLink>

      <nav class="rail-nav">
        <NTooltip v-for="item in navItems" :key="item.path" placement="right" :delay="250">
          <template #trigger>
            <RouterLink :to="item.path" class="rail-link" :class="{ active: isActive(item.path) }">
              <NIcon :size="20"><component :is="item.icon" /></NIcon>
              <span v-if="item.badge" class="rail-badge">{{ item.badge }}</span>
            </RouterLink>
          </template>
          {{ item.label }}
        </NTooltip>
      </nav>

      <div class="rail-spacer" />

      <NTooltip placement="right">
        <template #trigger>
          <NButton quaternary circle class="rail-action" aria-label="打开命令面板" @click="openPalette">
            <NIcon :size="18"><Command /></NIcon>
          </NButton>
        </template>
        命令面板 · Ctrl K
      </NTooltip>

      <NTooltip placement="right">
        <template #trigger>
          <NButton quaternary circle class="rail-action" aria-label="切换明暗主题" @click="prefs.setDarkMode(!prefs.darkMode)">
            <NIcon :size="18"><Moon v-if="prefs.darkMode" /><Sun v-else /></NIcon>
          </NButton>
        </template>
        {{ prefs.darkMode ? '切换亮色模式' : '切换暗色模式' }}
      </NTooltip>

      <NDropdown trigger="click" placement="right-end" :options="accountOptions" @select="handleAccount">
        <button class="account-trigger" type="button" aria-label="当前用户菜单">
          <NAvatar round :size="30" color="var(--ac-primary)">{{ auth.user?.username?.slice(0, 1).toUpperCase() || 'A' }}</NAvatar>
        </button>
      </NDropdown>
    </aside>

    <main class="main-shell">
      <RouterView v-slot="{ Component }">
        <component :is="Component" />
      </RouterView>
    </main>

    <ChangePasswordDialog v-model="passwordOpen" />
    <CommandPalette v-model="paletteOpen" />
  </div>
</template>

<style scoped>
.app-shell {
  min-height: 100vh;
  display: flex;
  background: var(--ac-canvas);
  color: var(--ac-text);
}

.nav-rail {
  position: fixed;
  z-index: 40;
  inset: 0 auto 0 0;
  width: 52px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 10px 0;
  background: var(--ac-canvas);
  border-right: 1px solid var(--ac-border);
}

.brand-mark {
  width: 28px;
  height: 28px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 2px;
  border-radius: 7px;
  background: var(--ac-panel-raised);
  color: var(--ac-primary);
  font: 700 16px var(--font-mono, monospace);
  text-decoration: none;
  margin-bottom: 12px;
}
.brand-cursor {
  width: 3px;
  height: 12px;
  background: var(--ac-accent);
  animation: rail-blink 1.3s steps(1) infinite;
}
@keyframes rail-blink { 50% { opacity: 0; } }

.rail-nav {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}
.rail-link {
  position: relative;
  width: 36px;
  height: 36px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  color: var(--ac-text-secondary);
  transition: color .15s, background .15s;
}
.rail-link:hover { color: var(--ac-text); background: var(--ac-hover); }
.rail-link.active { color: var(--ac-primary); background: var(--ac-panel-raised); }
.rail-link.active::before {
  content: '';
  position: absolute;
  left: -8px;
  width: 2px;
  height: 18px;
  background: var(--ac-primary);
  border-radius: 0 2px 2px 0;
}
.rail-badge {
  position: absolute;
  right: -4px;
  top: -4px;
  min-width: 15px;
  height: 15px;
  padding: 0 3px;
  border-radius: 8px;
  background: var(--ac-primary);
  color: var(--ac-canvas);
  font: 600 9px/15px var(--font-mono, monospace);
  text-align: center;
}
.rail-spacer { flex: 1; }
.rail-action { color: var(--ac-text-secondary); }
.account-trigger {
  padding: 0;
  border: 0;
  background: transparent;
  cursor: pointer;
  margin-top: 4px;
}
.main-shell {
  flex: 1;
  min-width: 0;
  min-height: 100vh;
  margin-left: 52px;
}
@media (max-width: 720px) {
  .nav-rail { width: 44px; }
  .main-shell { margin-left: 44px; }
}
</style>
