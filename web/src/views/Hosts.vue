<script setup lang="ts">
import { computed, h, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  NButton,
  NDataTable,
  NDropdown,
  NIcon,
  NInput,
  NModal,
  NSelect,
  NSpace,
  NSpin,
  NTooltip,
  type DataTableColumns,
} from 'naive-ui'
import {
  Activity,
  Cpu,
  Files,
  FolderOpen,
  KeyRound,
  LockKeyhole,
  Monitor,
  MoreHorizontal,
  Network,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Search,
  Server,
  SquareTerminal,
  Trash2,
  Upload,
} from 'lucide-vue-next'
import { hostsApi } from '@/api/hosts'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { useTabsStore } from '@/stores/tabs'
import { displayHost, formatDate, relativeTime } from '@/utils/format'
import { dialog, message } from '@/utils/naiveApi'
import HostDialog from '@/components/HostDialog.vue'
import ImportSSHConfigDialog from '@/components/ImportSSHConfigDialog.vue'
import DeployKeyDialog from '@/components/DeployKeyDialog.vue'
import type { Credential, Host, HostPingResult, TmuxSession } from '@/types'

const router = useRouter()
const tabsStore = useTabsStore()
const loading = ref(false)
const hosts = ref<Host[]>([])
const groups = ref<{ name: string; count: number }[]>([])
const credentials = ref<Credential[]>([])
const search = ref('')
const groupFilter = ref<string | null>(null)
const dialogOpen = ref(false)
const editingHost = ref<Host | null>(null)
const testingId = ref<number | null>(null)
const compact = ref(window.matchMedia('(max-width: 900px)').matches)
const importOpen = ref(false)
const deployOpen = ref(false)
const deployTarget = ref<Host | null>(null)
const suspendedOpen = ref(false)
const suspendedHost = ref<Host | null>(null)
const suspendedSessions = ref<TmuxSession[]>([])
const suspendedLoading = ref(false)
const pinging = ref(false)
const pingResults = ref<Record<number, HostPingResult>>({})

const groupNames = computed(() => groups.value.map((group) => group.name))
const groupOptions = computed(() => groups.value.map((group) => ({ label: `${group.name} (${group.count})`, value: group.name })))
const filteredHosts = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  return hosts.value.filter((host) => {
    if (groupFilter.value && host.group_name !== groupFilter.value) return false
    if (!keyword) return true
    return [host.name, host.host, host.username, host.group_name, host.os_name, host.remark]
      .join(' ')
      .toLowerCase()
      .includes(keyword)
  })
})

const stats = computed(() => {
  const osCount = hosts.value.filter((host) => host.os_name).length
  return [
    { label: '主机资产', value: hosts.value.length, unit: '台', icon: Monitor, tone: 'teal' },
    { label: '资产分组', value: groups.value.length, unit: '组', icon: FolderOpen, tone: 'blue' },
    { label: '密钥认证', value: hosts.value.filter((host) => host.auth_type === 'key').length, unit: '台', icon: KeyRound, tone: 'amber' },
    { label: '已识别系统', value: osCount, unit: '台', icon: Cpu, tone: 'slate' },
  ]
})

async function load() {
  loading.value = true
  try {
    const [hostList, groupList, credentialList] = await Promise.all([
      hostsApi.list(),
      hostsApi.groups(),
      credentialsApi.list(),
    ])
    hosts.value = hostList
    groups.value = groupList
    credentials.value = credentialList
  } catch (error) {
    message.error(apiError(error))
  } finally {
    loading.value = false
  }
}

function handleHostAction(command: string, host: Host) {
  if (command === 'terminal') connect(host)
  if (command === 'sftp') connect(host, 'sftp')
  if (command === 'test') void testConnection(host)
  if (command === 'edit') openEdit(host)
  if (command === 'deploy-key') openDeploy(host)
  if (command === 'delete') void removeHost(host)
}

function openDeploy(host: Host) {
  deployTarget.value = host
  deployOpen.value = true
}

async function pingHosts() {
  if (!filteredHosts.value.length) {
    message.warning('当前没有可测活的主机')
    return
  }
  pinging.value = true
  try {
    const results = await hostsApi.ping(filteredHosts.value.map((host) => host.id))
    const next = { ...pingResults.value }
    results.forEach((result) => {
      next[result.host_id] = result
    })
    pingResults.value = next
    const online = results.filter((item) => item.online).length
    message.success(`端口测活完成：${online}/${results.length} 台在线`)
  } catch (error) {
    message.error(apiError(error))
  } finally {
    pinging.value = false
  }
}

function pingTitle(hostId: number): string {
  const result = pingResults.value[hostId]
  if (!result) return '尚未测活'
  return result.online ? `在线 · ${result.latency_ms} ms` : `离线${result.error ? ` · ${result.error}` : ''}`
}

function updateCompact() {
  compact.value = window.matchMedia('(max-width: 900px)').matches
}

function openCreate() {
  editingHost.value = null
  dialogOpen.value = true
}

function openEdit(host: Host) {
  editingHost.value = host
  dialogOpen.value = true
}

function openWorkspaceTab(host: Host, mode: 'terminal' | 'sftp' = 'terminal', attachTmux = '') {
  tabsStore.open(host, mode, attachTmux)
  void router.push('/workspace')
}

async function connect(host: Host, mode: 'terminal' | 'sftp' = 'terminal') {
  if (mode === 'sftp' || !host.persist_session || tabsStore.tabs.some((tab) => tab.host.id === host.id)) {
    openWorkspaceTab(host, mode)
    return
  }
  suspendedLoading.value = true
  try {
    const sessions = await hostsApi.tmuxSessions(host.id)
    if (sessions.length) {
      suspendedHost.value = host
      suspendedSessions.value = sessions
      suspendedOpen.value = true
      return
    }
  } catch {
    // Discovery is a convenience; fall back to a normal new session.
  } finally {
    suspendedLoading.value = false
  }
  openWorkspaceTab(host, mode)
}

function openNewSession() {
  const host = suspendedHost.value
  if (!host) return
  suspendedOpen.value = false
  openWorkspaceTab(host, 'terminal')
}

function resumeSuspended(session: TmuxSession) {
  const host = suspendedHost.value
  if (!host) return
  suspendedOpen.value = false
  openWorkspaceTab(host, 'terminal', session.name)
}

function confirmAction(title: string, content: string, positiveText: string) {
  return new Promise<boolean>((resolve) => {
    let settled = false
    const done = (value: boolean) => {
      if (settled) return
      settled = true
      resolve(value)
    }
    dialog.warning({
      title,
      content,
      positiveText,
      negativeText: '取消',
      onPositiveClick: () => done(true),
      onNegativeClick: () => done(false),
      onClose: () => done(false),
      onEsc: () => done(false),
      onMaskClick: () => done(false),
    })
  })
}

async function deleteSuspended(session: TmuxSession) {
  const host = suspendedHost.value
  if (!host) return
  if (!await confirmAction('删除挂起会话', `删除目标机 tmux 挂起会话「${session.name}」？正在其中运行的任务也会被终止。`, '删除')) return
  try {
    await hostsApi.deleteTmuxSession(host.id, session.name)
    suspendedSessions.value = suspendedSessions.value.filter((item) => item.name !== session.name)
    message.success('挂起会话已删除')
  } catch (error) {
    message.error(apiError(error))
  }
}

function sessionCreatedAt(created: number) {
  return created > 0 ? formatDate(new Date(created * 1000).toISOString()) : '—'
}

function onSaved() {
  void load()
}

async function removeHost(host: Host) {
  if (!await confirmAction('删除主机', `删除主机「${host.name}」后，其加密凭据与关联会话将一并移除。此操作不可撤销。`, '确认删除')) return
  try {
    await hostsApi.remove(host.id)
    tabsStore.close(`host-${host.id}`)
    message.success('主机已删除')
    await load()
  } catch (error) {
    message.error(apiError(error))
  }
}

async function testConnection(host: Host) {
  testingId.value = host.id
  try {
    const result = await hostsApi.test(host.id)
    if (result.os_info) {
      message.success(`连接成功 · ${result.os_info.pretty_name}`)
      await load()
    } else {
      message.warning(result.message)
    }
  } catch (error) {
    message.error(apiError(error))
  } finally {
    testingId.value = null
  }
}

function icon(component: typeof Server, size = 14) {
  return h(NIcon, { size }, { default: () => h(component) })
}

function actionButton(component: typeof Server, label: string, onClick: () => void, options: { loading?: boolean; danger?: boolean } = {}) {
  return h(NTooltip, { trigger: 'hover' }, {
    trigger: () => h(NButton, {
      size: 'small',
      circle: true,
      quaternary: !options.danger,
      type: options.danger ? 'error' : 'default',
      loading: options.loading,
      'aria-label': label,
      onClick,
    }, { icon: () => icon(component) }),
    default: () => label,
  })
}

const columns = computed<DataTableColumns<Host>>(() => {
  const result: DataTableColumns<Host> = [
    {
      title: '主机',
      key: 'name',
      minWidth: 220,
      render: (row) => h('div', { class: 'host-identity' }, [
        h('span', { class: ['host-avatar', { key: row.auth_type === 'key' }] }, row.name.slice(0, 1).toUpperCase()),
        h('div', { class: 'host-copy' }, [
          h('strong', row.name),
          h('span', row.remark || row.group_name),
        ]),
      ]),
    },
  ]
  if (!compact.value) {
    result.push(
      {
        title: '连接地址', key: 'host', minWidth: 190,
        render: (row) => h('div', [
          h('div', { class: 'endpoint', title: pingTitle(row.id) }, [
            h('span', { class: ['endpoint-dot', { online: pingResults.value[row.id]?.online, offline: pingResults.value[row.id] && !pingResults.value[row.id].online }] }),
            h('span', { class: 'mono' }, displayHost(row.host, row.port)),
            pingResults.value[row.id]?.online ? h('span', { class: 'ping-latency mono' }, `${pingResults.value[row.id].latency_ms}ms`) : null,
          ]),
          h('div', { class: 'subline mono' }, row.username),
        ]),
      },
      {
        title: '系统', key: 'os_name', minWidth: 136,
        render: (row) => row.os_name
          ? h('span', { class: 'os-badge' }, [h('span', { class: 'os-glyph' }, row.os_name.slice(0, 2)), `${row.os_name} ${row.os_version}`])
          : h('span', { class: 'chip' }, '待探测'),
      },
      {
        title: '认证', key: 'auth_type', width: 105,
        render: (row) => {
          const chip = h('span', { class: ['chip', row.credential_id ? 'credential' : row.auth_type === 'key' ? 'key' : 'password'] }, [
            icon(row.credential_id || row.auth_type === 'key' ? KeyRound : LockKeyhole, 11),
            row.credential_id ? '凭据库' : row.auth_type === 'key' ? '密钥' : '密码',
          ])
          return row.credential_id
            ? h(NTooltip, { trigger: 'hover' }, { trigger: () => chip, default: () => `凭据库：${row.credential_name}` })
            : chip
        },
      },
      {
        title: '更新时间', key: 'updated_at', width: 118,
        render: (row) => h('span', { class: 'subline', title: formatDate(row.updated_at) }, relativeTime(row.updated_at)),
      },
    )
  }
  result.push({
    title: '操作', key: 'actions', width: compact.value ? 126 : 286, fixed: 'right',
    render: (row) => {
      const terminal = h(NButton, { size: 'small', type: 'primary', class: 'connect-btn', onClick: () => connect(row) }, {
        icon: () => icon(Play), default: () => '终端',
      })
      if (compact.value) {
        const options = [
          { label: 'SFTP 文件', key: 'sftp', icon: () => icon(Files) },
          { label: '测试连接', key: 'test', icon: () => icon(Activity) },
          ...(row.auth_type === 'password' ? [{ label: '部署公钥', key: 'deploy-key', icon: () => icon(KeyRound) }] : []),
          { label: '编辑主机', key: 'edit', icon: () => icon(Pencil) },
          { type: 'divider', key: 'divider' },
          { label: '删除', key: 'delete', icon: () => icon(Trash2) },
        ]
        return h('div', { class: 'row-actions compact-actions' }, [
          terminal,
          h(NDropdown, { trigger: 'click', options, onSelect: (key: string) => handleHostAction(key, row) }, {
            default: () => h(NButton, { size: 'small', quaternary: true, circle: true, 'aria-label': '更多操作' }, { icon: () => icon(MoreHorizontal) }),
          }),
        ])
      }
      return h('div', { class: 'row-actions' }, [
        terminal,
        actionButton(Files, 'SFTP 文件管理', () => connect(row, 'sftp')),
        actionButton(Activity, '测试连接', () => testConnection(row), { loading: testingId.value === row.id }),
        ...(row.auth_type === 'password' ? [actionButton(KeyRound, '部署公钥', () => openDeploy(row))] : []),
        actionButton(Pencil, '编辑', () => openEdit(row)),
        actionButton(Trash2, '删除', () => removeHost(row), { danger: true }),
      ])
    },
  })
  return result
})

onMounted(() => {
  updateCompact()
  window.addEventListener('resize', updateCompact)
  void load()
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', updateCompact)
})
</script>

<template>
  <div class="page-shell hosts-page">
    <section class="stats-grid">
      <div v-for="stat in stats" :key="stat.label" class="stat-card hover-lift" :class="stat.tone">
        <div class="stat-icon"><NIcon :size="19"><component :is="stat.icon" /></NIcon></div>
        <div class="stat-main">
          <span>{{ stat.label }}</span>
          <strong>{{ stat.value }}<small>{{ stat.unit }}</small></strong>
        </div>
      </div>
    </section>

    <section class="section-card host-section">
      <NSpace class="host-toolbar" justify="space-between" align="center" :size="12">
        <div class="toolbar-title">
          <span class="toolbar-mark"><NIcon :size="17"><Network /></NIcon></span>
          <div><h3>我的主机</h3><p>私有资产严格隔离，只有你能发起连接</p></div>
        </div>
        <NSpace class="toolbar-actions" align="center" :size="8">
          <NInput v-model:value="search" class="search-box" size="small" placeholder="搜索名称、地址或系统…" clearable>
            <template #prefix><NIcon :size="14"><Search /></NIcon></template>
          </NInput>
          <NSelect v-model:value="groupFilter" class="group-filter" size="small" :options="groupOptions" placeholder="全部分组" clearable />
          <NButton size="small" quaternary circle :loading="loading" title="刷新" @click="load">
            <template #icon><NIcon><RefreshCw /></NIcon></template>
          </NButton>
          <NButton size="small" :loading="pinging" @click="pingHosts"><template #icon><NIcon><Activity /></NIcon></template>端口测活</NButton>
          <NButton size="small" @click="importOpen = true"><template #icon><NIcon><Upload /></NIcon></template>导入 SSH Config</NButton>
          <NButton size="small" type="primary" @click="openCreate"><template #icon><NIcon><Plus /></NIcon></template>添加主机</NButton>
        </NSpace>
      </NSpace>

      <NDataTable
        class="host-table"
        size="small"
        flex-height
        :columns="columns"
        :data="filteredHosts"
        :loading="loading"
        :row-key="(row: Host) => row.id"
        :scroll-x="compact ? 346 : 1000"
      >
        <template #empty>
          <div class="empty-state">
            <div class="empty-illustration"><Server :size="32" /></div>
            <h4>{{ hosts.length ? '没有匹配的主机' : '还没有添加任何主机' }}</h4>
            <p>{{ hosts.length ? '尝试调整搜索关键词或分组筛选。' : '添加第一台 Linux 主机，开启浏览器内的终端体验。' }}</p>
            <NButton v-if="!hosts.length" size="small" type="primary" @click="openCreate"><template #icon><NIcon><Plus /></NIcon></template>添加第一台主机</NButton>
          </div>
        </template>
      </NDataTable>

      <div class="table-foot">
        <span>显示 {{ filteredHosts.length }} / {{ hosts.length }} 台主机</span>
        <span><span class="dot" /> 凭据加密存储 · 不可逆隔离</span>
      </div>
    </section>

    <HostDialog v-model="dialogOpen" :host="editingHost" :groups="groupNames" :credentials="credentials" @saved="onSaved" />

    <NModal v-model:show="suspendedOpen" preset="card" size="small" title="发现挂起的 tmux 会话" class="suspended-modal">
      <div class="suspended-intro">
        <strong>{{ suspendedHost?.name }}</strong>
        <span>以下会话仍在目标机后台运行。恢复会话会自动接管现有 tmux；也可以新建一个独立会话。</span>
      </div>
      <NSpin :show="suspendedLoading">
        <div class="suspended-list">
          <article v-for="session in suspendedSessions" :key="session.name" class="suspended-row">
            <span class="suspended-mark mono">tmux</span>
            <div class="suspended-copy">
              <strong>{{ session.name }}</strong>
              <span>创建于 {{ sessionCreatedAt(session.created) }}{{ session.attached ? ' · 已有客户端连接' : '' }}</span>
            </div>
            <NButton size="small" type="primary" @click="resumeSuspended(session)">恢复挂起会话</NButton>
            <NButton size="small" type="error" quaternary circle aria-label="删除挂起会话" @click="deleteSuspended(session)">
              <template #icon><NIcon><Trash2 /></NIcon></template>
            </NButton>
          </article>
        </div>
      </NSpin>
      <template #footer>
        <NSpace justify="end" :size="8">
          <NButton size="small" @click="suspendedOpen = false">取消</NButton>
          <NButton size="small" @click="openNewSession"><template #icon><NIcon><SquareTerminal /></NIcon></template>新建独立会话</NButton>
        </NSpace>
      </template>
    </NModal>
    <ImportSSHConfigDialog v-model="importOpen" :credentials="credentials" :groups="groupNames" @imported="onSaved" />
    <DeployKeyDialog v-model="deployOpen" :host="deployTarget" :credentials="credentials" @deployed="onSaved" />
  </div>
</template>

<style scoped>
.hosts-page { gap: 18px; height: 100vh; padding: 20px; overflow: hidden; background: var(--ac-canvas); color: var(--ac-text); }
.stats-grid { display: grid; grid-template-columns: repeat(4, 1fr); gap: 14px; flex-shrink: 0; }
.stat-card { min-height: 52px; padding: 8px 12px; display: flex; align-items: center; gap: 10px; background: var(--ac-panel); border: 1px solid var(--ac-border); border-radius: 6px; }
.stat-icon { width: 28px; height: 28px; flex: 0 0 28px; display: flex; align-items: center; justify-content: center; border-radius: 9px; background: var(--ac-panel-raised); color: var(--ac-primary); }
.stat-card.blue .stat-icon { color: var(--ac-accent); }
.stat-card.amber .stat-icon { color: var(--ac-warning); }
.stat-card.slate .stat-icon { color: var(--ac-text-secondary); }
.stat-main span { display: block; color: var(--ac-text-secondary); font-size: 10.5px; font-weight: 550; }
.stat-main strong { display: block; margin-top: 3px; font-family: var(--font-mono, monospace); font-size: 17px; line-height: 1.15; color: var(--ac-text); }
.stat-main small { margin-left: 4px; color: var(--ac-text-muted); font-family: inherit; font-size: 9.5px; font-weight: 500; }

.stat-spark i { width: 3px; border-radius: 2px; background: var(--ac-primary); }



.host-section { min-height: 0; flex: 1; display: flex; flex-direction: column; background: var(--ac-panel); border-color: var(--ac-border); }
.host-toolbar { min-height: 62px; padding: 12px 16px; border-bottom: 1px solid var(--ac-border); flex-shrink: 0; }
.toolbar-title { display: flex; align-items: center; gap: 11px; }
.toolbar-mark { width: 34px; height: 34px; border-radius: 8px; display: inline-flex; align-items: center; justify-content: center; background: var(--ac-panel-raised); border: 1px solid var(--ac-border); color: var(--ac-primary); }
.toolbar-title h3 { margin: 0; font-size: 14px; font-weight: 650; }
.toolbar-title p { margin: 3px 0 0; color: var(--ac-text-secondary); font-size: 10.5px; }
.toolbar-actions { flex-wrap: wrap; }
.search-box { width: 228px; }
.group-filter { width: 142px; }
.host-table { flex: 1; min-height: 0; width: 100%; }
.host-identity { display: flex; align-items: center; gap: 11px; padding-left: 4px; }
.host-avatar { width: 32px; height: 32px; flex: 0 0 32px; display: flex; align-items: center; justify-content: center; border-radius: 8px; background: var(--ac-panel-raised); border: 1px solid var(--ac-border); color: var(--ac-primary); font-family: var(--font-mono, monospace); font-size: 13px; font-weight: 700; }
.host-avatar.key { color: var(--ac-warning); }
.host-copy { min-width: 0; }
.host-copy strong { display: block; max-width: 210px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12.5px; font-weight: 650; color: var(--ac-text); }
.host-copy span { display: block; margin-top: 3px; max-width: 210px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text-muted); font-size: 10px; }
.endpoint { display: flex; align-items: center; gap: 6px; font-size: 11.5px; color: var(--ac-text); }
.endpoint-dot { width: 5px; height: 5px; flex: 0 0 5px; border-radius: 50%; background: var(--ac-text-muted); }
.endpoint-dot.online { background: var(--ac-success); }
.endpoint-dot.offline { background: var(--ac-error); }
.ping-latency { color: var(--ac-success); font-size: 8px; }
.subline { margin-top: 4px; color: var(--ac-text-secondary); font-size: 10px; }
.os-badge { display: inline-flex; align-items: center; gap: 6px; color: var(--ac-text-secondary); font-family: var(--font-mono, monospace); font-size: 10px; white-space: nowrap; }
.os-glyph { display: inline-flex; align-items: center; justify-content: center; width: 24px; height: 24px; border-radius: 6px; background: var(--ac-panel-raised); color: var(--ac-text-secondary); font-size: 8px; font-weight: 700; text-transform: uppercase; }
.chip { display: inline-flex; align-items: center; gap: 5px; padding: 3px 7px; border-radius: 5px; background: var(--ac-panel-raised); color: var(--ac-text-secondary); font-size: 10px; }
.chip.credential { color: var(--ac-accent); }
.chip.key { color: var(--ac-warning); }
.chip.password { color: var(--ac-primary); }
.row-actions { display: flex; align-items: center; gap: 4px; }
.connect-btn { padding-left: 10px; padding-right: 10px; }
.compact-actions { justify-content: flex-end; }
.table-foot { padding: 10px 18px; display: flex; justify-content: space-between; color: var(--ac-text-muted); font-size: 9.5px; border-top: 1px solid var(--ac-border); flex-shrink: 0; }
.table-foot span:last-child { display: flex; align-items: center; gap: 6px; }
.table-foot .dot { width: 4px; height: 4px; border-radius: 50%; background: var(--ac-primary); }
.empty-state { padding: 36px 20px; display: flex; flex-direction: column; align-items: center; }
.empty-illustration { width: 64px; height: 56px; display: flex; align-items: center; justify-content: center; margin-bottom: 12px; color: var(--ac-primary); background: var(--ac-panel-raised); border-radius: 10px; }
.empty-state h4 { margin: 0; font-size: 14px; font-weight: 650; }
.empty-state p { margin: 7px 0 16px; color: var(--ac-text-secondary); font-size: 11.5px; }
.suspended-modal { width: 590px; max-width: calc(100vw - 32px); }
.suspended-intro { display: flex; flex-direction: column; gap: 5px; margin-bottom: 14px; color: var(--ac-text-secondary); font-size: 11px; line-height: 1.6; }
.suspended-intro strong { color: var(--ac-text); font-size: 13px; }
.suspended-list { display: flex; flex-direction: column; gap: 8px; }
.suspended-row { display: flex; align-items: center; gap: 9px; padding: 10px; border: 1px solid var(--ac-border); border-radius: 8px; background: var(--ac-panel-raised); }
.suspended-mark { padding: 4px 6px; color: var(--ac-primary); font-size: 9px; }
.suspended-copy { flex: 1; min-width: 0; }
.suspended-copy strong, .suspended-copy span { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.suspended-copy strong { font-size: 11px; }
.suspended-copy span { margin-top: 3px; color: var(--ac-text-secondary); font-size: 9px; }
.mono { font-family: var(--font-mono, monospace); font-variant-numeric: tabular-nums; }
@media (max-width: 1180px) { .stats-grid { grid-template-columns: repeat(2, 1fr); } }
@media (max-width: 900px) { .hosts-page { height: auto; min-height: 100vh; overflow: visible; } .host-section { min-height: 560px; } .host-table { min-height: 390px; } }
@media (max-width: 760px) {
  .hosts-page { padding: 12px; }
  .stats-grid { gap: 10px; }
  .stat-card { padding: 12px; min-height: 78px; }
  .stat-main strong { font-size: 21px; }
  .stat-spark { display: none; }
  .toolbar-actions, .search-box { width: 100%; }
  .group-filter { width: 130px; }
  .table-foot span:last-child { display: none; }
  .suspended-row { flex-wrap: wrap; }
}
</style>
