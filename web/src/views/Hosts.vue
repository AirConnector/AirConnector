<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  Connection,
  Cpu,
  Delete,
  Edit,
  Files,
  FolderOpened,
  Key,
  Lock,
  Monitor,
  MoreFilled,
  Plus,
  Refresh,
  Search,
  Upload,
  VideoPlay,
} from '@element-plus/icons-vue'
import { hostsApi } from '@/api/hosts'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { useTabsStore } from '@/stores/tabs'
import { displayHost, formatDate, relativeTime } from '@/utils/format'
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
const groupFilter = ref('')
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
    { label: '资产分组', value: groups.value.length, unit: '组', icon: FolderOpened, tone: 'blue' },
    { label: '密钥认证', value: hosts.value.filter((host) => host.auth_type === 'key').length, unit: '台', icon: Key, tone: 'amber' },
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
    ElMessage.error(apiError(error))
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
    ElMessage.warning('当前没有可测活的主机')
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
    ElMessage.success(`端口测活完成：${online}/${results.length} 台在线`)
  } catch (error) {
    ElMessage.error(apiError(error))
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

async function deleteSuspended(session: TmuxSession) {
  const host = suspendedHost.value
  if (!host) return
  try {
    await ElMessageBox.confirm(`删除目标机 tmux 挂起会话「${session.name}」？正在其中运行的任务也会被终止。`, '删除挂起会话', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
      confirmButtonClass: 'el-button--danger',
    })
    await hostsApi.deleteTmuxSession(host.id, session.name)
    suspendedSessions.value = suspendedSessions.value.filter((item) => item.name !== session.name)
    ElMessage.success('挂起会话已删除')
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

function sessionCreatedAt(created: number) {
  return created > 0 ? formatDate(new Date(created * 1000).toISOString()) : '—'
}

function onSaved() {
  void load()
}

async function removeHost(host: Host) {
  try {
    await ElMessageBox.confirm(
      `删除主机「${host.name}」后，其加密凭据与关联会话将一并移除。此操作不可撤销。`,
      '删除主机',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消',
        confirmButtonClass: 'el-button--danger',
      },
    )
    await hostsApi.remove(host.id)
    tabsStore.close(`host-${host.id}`)
    ElMessage.success('主机已删除')
    await load()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

async function testConnection(host: Host) {
  testingId.value = host.id
  try {
    const result = await hostsApi.test(host.id)
    if (result.os_info) {
      ElMessage.success(`连接成功 · ${result.os_info.pretty_name}`)
      await load()
    } else {
      ElMessage.warning(result.message)
    }
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    testingId.value = null
  }
}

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
        <div class="stat-icon"><el-icon><component :is="stat.icon" /></el-icon></div>
        <div class="stat-main">
          <span>{{ stat.label }}</span>
          <strong>{{ stat.value }}<small>{{ stat.unit }}</small></strong>
        </div>
        <div class="stat-spark">
          <i v-for="n in 5" :key="n" :style="{ height: `${7 + ((n * 7 + stat.value * 3) % 16)}px` }" />
        </div>
      </div>
    </section>

    <section class="section-card host-section">
      <div class="host-toolbar">
        <div class="toolbar-title">
          <span class="toolbar-mark"><el-icon><Connection /></el-icon></span>
          <div>
            <h3>我的主机</h3>
            <p>私有资产严格隔离，只有你能发起连接</p>
          </div>
        </div>
        <div class="toolbar-actions">
          <el-input v-model="search" class="search-box" placeholder="搜索名称、地址或系统…" clearable :prefix-icon="Search" />
          <el-select v-model="groupFilter" class="group-filter" placeholder="全部分组" clearable>
            <el-option v-for="group in groups" :key="group.name" :label="`${group.name} (${group.count})`" :value="group.name" />
          </el-select>
          <el-button :icon="Refresh" circle :loading="loading" title="刷新" @click="load" />
          <el-button :icon="Connection" :loading="pinging" @click="pingHosts">端口测活</el-button>
          <el-button :icon="Upload" @click="importOpen = true">导入 SSH Config</el-button>
          <el-button type="primary" :icon="Plus" @click="openCreate">添加主机</el-button>
        </div>
      </div>

      <el-table
        v-loading="loading"
        :data="filteredHosts"
        row-key="id"
        class="host-table"
        :header-cell-style="{ background: '#f8fafc' }"
      >
        <el-table-column label="主机" min-width="220">
          <template #default="{ row }">
            <div class="host-identity">
              <span class="host-avatar" :class="{ key: row.auth_type === 'key' }">{{ row.name.slice(0, 1).toUpperCase() }}</span>
              <div class="host-copy">
                <strong>{{ row.name }}</strong>
                <span>{{ row.remark || row.group_name }}</span>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column v-if="!compact" label="连接地址" min-width="190">
          <template #default="{ row }">
            <div class="endpoint" :title="pingTitle(row.id)">
              <span
                class="endpoint-dot"
                :class="{
                  online: pingResults[row.id]?.online,
                  offline: pingResults[row.id] && !pingResults[row.id].online,
                }"
              />
              <span class="mono">{{ displayHost(row.host, row.port) }}</span>
              <span v-if="pingResults[row.id]?.online" class="ping-latency mono">{{ pingResults[row.id].latency_ms }}ms</span>
            </div>
            <div class="subline mono">{{ row.username }}</div>
          </template>
        </el-table-column>
        <el-table-column v-if="!compact" label="系统" min-width="136">
          <template #default="{ row }">
            <span v-if="row.os_name" class="os-badge">
              <span class="os-glyph">{{ row.os_name.slice(0, 2) }}</span>
              {{ row.os_name }} {{ row.os_version }}
            </span>
            <span v-else class="chip">待探测</span>
          </template>
        </el-table-column>
        <el-table-column v-if="!compact" label="认证" width="105">
          <template #default="{ row }">
            <el-tooltip v-if="row.credential_id" :content="`凭据库：${row.credential_name}`" placement="top">
              <span class="chip blue">
                <el-icon><Key /></el-icon>
                凭据库
              </span>
            </el-tooltip>
            <span v-else class="chip" :class="row.auth_type === 'key' ? 'amber' : 'teal'">
              <el-icon><component :is="row.auth_type === 'key' ? Key : Lock" /></el-icon>
              {{ row.auth_type === 'key' ? '密钥' : '密码' }}
            </span>
          </template>
        </el-table-column>
        <el-table-column v-if="!compact" label="更新时间" width="118">
          <template #default="{ row }">
            <span class="subline" :title="formatDate(row.updated_at)">{{ relativeTime(row.updated_at) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" :width="compact ? 112 : 286" fixed="right">
          <template #default="{ row }">
            <div v-if="!compact" class="row-actions">
              <el-button class="connect-btn" type="primary" size="small" :icon="VideoPlay" @click="connect(row)">终端</el-button>
              <el-tooltip content="SFTP 文件管理" placement="top">
                <el-button size="small" :icon="Files" circle @click="connect(row, 'sftp')" />
              </el-tooltip>
              <el-tooltip content="测试连接" placement="top">
                <el-button
                  size="small"
                  :icon="Connection"
                  circle
                  :loading="testingId === row.id"
                  @click="testConnection(row)"
                />
              </el-tooltip>
              <el-tooltip v-if="row.auth_type === 'password'" content="部署公钥" placement="top">
                <el-button size="small" :icon="Key" circle @click="openDeploy(row)" />
              </el-tooltip>
              <el-tooltip content="编辑" placement="top">
                <el-button size="small" :icon="Edit" circle @click="openEdit(row)" />
              </el-tooltip>
              <el-tooltip content="删除" placement="top">
                <el-button size="small" type="danger" plain :icon="Delete" circle @click="removeHost(row)" />
              </el-tooltip>
            </div>
            <div v-else class="row-actions compact-actions">
              <el-button class="connect-btn" type="primary" size="small" :icon="VideoPlay" @click="connect(row)">终端</el-button>
              <el-dropdown trigger="click" @command="handleHostAction($event, row)">
                <button type="button" class="more-button" title="更多操作">
                  <el-icon><MoreFilled /></el-icon>
                </button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="sftp"><el-icon><Files /></el-icon>SFTP 文件</el-dropdown-item>
                    <el-dropdown-item command="test"><el-icon><Connection /></el-icon>测试连接</el-dropdown-item>
                    <el-dropdown-item v-if="row.auth_type === 'password'" command="deploy-key"><el-icon><Key /></el-icon>部署公钥</el-dropdown-item>
                    <el-dropdown-item command="edit"><el-icon><Edit /></el-icon>编辑主机</el-dropdown-item>
                    <el-dropdown-item command="delete" divided><el-icon><Delete /></el-icon>删除</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <div class="empty-state">
            <div class="empty-illustration">
              <span class="screen"><i>/</i><i>_</i></span>
              <span class="ring" />
            </div>
            <h4>{{ hosts.length ? '没有匹配的主机' : '还没有添加任何主机' }}</h4>
            <p>{{ hosts.length ? '尝试调整搜索关键词或分组筛选。' : '添加第一台 Linux 主机，开启浏览器内的终端体验。' }}</p>
            <el-button v-if="!hosts.length" type="primary" :icon="Plus" @click="openCreate">添加第一台主机</el-button>
          </div>
        </template>
      </el-table>

      <div class="table-foot">
        <span>显示 {{ filteredHosts.length }} / {{ hosts.length }} 台主机</span>
        <span><span class="dot" /> 凭据加密存储 · 不可逆隔离</span>
      </div>
    </section>

    <HostDialog v-model="dialogOpen" :host="editingHost" :groups="groupNames" :credentials="credentials" @saved="onSaved" />

    <el-dialog v-model="suspendedOpen" title="发现挂起的 tmux 会话" width="590px" append-to-body>
      <div class="suspended-intro">
        <strong>{{ suspendedHost?.name }}</strong>
        <span>以下会话仍在目标机后台运行。恢复会话会自动接管现有 tmux；也可以新建一个独立会话。</span>
      </div>
      <div v-loading="suspendedLoading" class="suspended-list">
        <article v-for="session in suspendedSessions" :key="session.name" class="suspended-row">
          <span class="suspended-mark">tmux</span>
          <div class="suspended-copy">
            <strong>{{ session.name }}</strong>
            <span>创建于 {{ sessionCreatedAt(session.created) }}{{ session.attached ? ' · 已有客户端连接' : '' }}</span>
          </div>
          <el-button size="small" type="primary" @click="resumeSuspended(session)">恢复挂起会话</el-button>
          <el-button size="small" type="danger" plain :icon="Delete" @click="deleteSuspended(session)" />
        </article>
      </div>
      <template #footer>
        <el-button @click="suspendedOpen = false">取消</el-button>
        <el-button @click="openNewSession">新建独立会话</el-button>
      </template>
    </el-dialog>
    <ImportSSHConfigDialog v-model="importOpen" :credentials="credentials" :groups="groupNames" @imported="onSaved" />
    <DeployKeyDialog v-model="deployOpen" :host="deployTarget" :credentials="credentials" @deployed="onSaved" />
  </div>
</template>

<style scoped>
.hosts-page {
  gap: 18px;
}

.stats-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 14px;
}

.stat-card {
  min-height: 98px;
  padding: 18px;
  display: flex;
  align-items: center;
  gap: 13px;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 13px;
  box-shadow: var(--shadow-sm);
  position: relative;
  overflow: hidden;
}

.stat-card::after {
  content: '';
  position: absolute;
  right: -22px;
  bottom: -26px;
  width: 85px;
  height: 85px;
  border-radius: 50%;
  border: 12px solid rgba(13, 157, 136, 0.035);
}

.stat-icon {
  width: 39px;
  height: 39px;
  flex: 0 0 39px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  background: var(--teal-soft);
  color: var(--teal);
  font-size: 18px;
}

.stat-card.blue .stat-icon {
  background: #edf1ff;
  color: var(--blue);
}

.stat-card.amber .stat-icon {
  background: #fbf3e5;
  color: var(--amber);
}

.stat-card.slate .stat-icon {
  background: #eef3f8;
  color: #60758a;
}

.stat-main span {
  display: block;
  color: var(--muted);
  font-size: 10.5px;
  font-weight: 550;
}

.stat-main strong {
  display: block;
  margin-top: 3px;
  font-family: var(--font-mono);
  font-size: 24px;
  line-height: 1.15;
  letter-spacing: -0.04em;
  color: #162539;
}

.stat-main small {
  margin-left: 4px;
  color: #9aa9b9;
  font-family: inherit;
  font-size: 9.5px;
  font-weight: 500;
}

.stat-spark {
  margin-left: auto;
  align-self: flex-end;
  display: flex;
  align-items: flex-end;
  gap: 3px;
  height: 26px;
  opacity: 0.55;
}

.stat-spark i {
  width: 3px;
  border-radius: 2px;
  background: #b8dcd5;
}

.stat-card.blue .stat-spark i {
  background: #bdc9f3;
}

.stat-card.amber .stat-spark i {
  background: #ecd5ab;
}

.stat-card.slate .stat-spark i {
  background: #cbd8e4;
}

.host-section {
  min-height: 480px;
}

.host-toolbar {
  min-height: 72px;
  padding: 13px 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 18px;
  border-bottom: 1px solid var(--line);
  flex-wrap: wrap;
}

.toolbar-title {
  display: flex;
  align-items: center;
  gap: 11px;
}

.toolbar-mark {
  width: 34px;
  height: 34px;
  border-radius: 9px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(145deg, #e9f7f4, #f7fbfa);
  border: 1px solid #e0f0ec;
  color: var(--teal);
  font-size: 16px;
}

.toolbar-title h3 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
}

.toolbar-title p {
  margin: 3px 0 0;
  color: var(--muted);
  font-size: 10.5px;
}

.toolbar-actions {
  display: flex;
  align-items: center;
  gap: 9px;
  flex-wrap: wrap;
}

.search-box {
  width: 228px;
}

.group-filter {
  width: 142px;
}

.host-table {
  width: 100%;
}

.host-table :deep(.el-table__inner-wrapper::before) {
  display: none;
}

.host-identity {
  display: flex;
  align-items: center;
  gap: 11px;
  padding-left: 4px;
}

.host-avatar {
  width: 36px;
  height: 36px;
  flex: 0 0 36px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 9px;
  background: linear-gradient(145deg, #eef8f6, #f8fbfb);
  border: 1px solid #e3efec;
  color: #198c79;
  font-family: var(--font-mono);
  font-size: 13px;
  font-weight: 700;
}

.host-avatar.key {
  background: linear-gradient(145deg, #fff7e9, #fffbf4);
  border-color: #f2e4c8;
  color: #ae791e;
}

.host-copy {
  min-width: 0;
}

.host-copy strong {
  display: block;
  max-width: 210px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12.5px;
  font-weight: 650;
  color: #1a2a3d;
}

.host-copy span {
  display: block;
  margin-top: 3px;
  max-width: 210px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #91a0b0;
  font-size: 10px;
}

.endpoint {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: #31455c;
}

.endpoint-dot {
  width: 5px;
  height: 5px;
  flex: 0 0 5px;
  border-radius: 50%;
  background: #c3ccd5;
}

.endpoint-dot.online {
  background: #2bb79c;
  box-shadow: 0 0 0 2px rgba(43, 183, 156, 0.1);
}

.endpoint-dot.offline {
  background: #db6770;
  box-shadow: 0 0 0 2px rgba(219, 103, 112, 0.1);
}

.ping-latency {
  color: #8fa49f;
  font-size: 8px;
}

.subline {
  margin-top: 4px;
  color: #8c9cab;
  font-size: 10px;
}

.os-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: #4b6076;
  font-family: var(--font-mono);
  font-size: 10px;
  white-space: nowrap;
}

.os-glyph {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 6px;
  background: #eff4f9;
  color: #60768d;
  font-size: 8px;
  font-weight: 700;
  text-transform: uppercase;
}

.chip .el-icon {
  font-size: 11px;
}

.row-actions {
  display: flex;
  align-items: center;
  gap: 5px;
}

.connect-btn {
  padding-left: 10px;
  padding-right: 10px;
}

.compact-actions {
  justify-content: flex-end;
}

.more-button {
  width: 25px;
  height: 25px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid #e1e9ef;
  border-radius: 6px;
  background: #fff;
  color: #8698a9;
  cursor: pointer;
}

.more-button:hover {
  color: var(--teal);
  border-color: #cde6e1;
}

.table-foot {
  padding: 12px 20px;
  display: flex;
  justify-content: space-between;
  color: #96a4b3;
  font-size: 9.5px;
  border-top: 1px solid #f0f4f7;
}

.table-foot span:last-child {
  display: flex;
  align-items: center;
  gap: 6px;
}

.table-foot .dot {
  width: 4px;
  height: 4px;
  box-shadow: none;
}

.empty-state {
  padding: 46px 20px 50px;
  display: flex;
  flex-direction: column;
  align-items: center;
}

.empty-illustration {
  position: relative;
  width: 100px;
  height: 76px;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 15px;
}

.screen {
  width: 80px;
  height: 56px;
  border-radius: 10px;
  background: #0b1523;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  color: #29c7ae;
  font-family: var(--font-mono);
  font-size: 17px;
  box-shadow: 0 13px 28px rgba(8, 20, 34, 0.17);
  position: relative;
  z-index: 1;
}

.screen i {
  font-style: normal;
}

.screen i:last-child {
  color: #f1fbf9;
  animation: blink 1.2s steps(1) infinite;
}

@keyframes blink {
  50% {
    opacity: 0.2;
  }
}

.ring {
  position: absolute;
  width: 100px;
  height: 100px;
  border-radius: 50%;
  border: 1px dashed #d8e5e2;
}

.empty-state h4 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
}

.empty-state p {
  margin: 7px 0 16px;
  color: var(--muted);
  font-size: 11.5px;
}

@media (max-width: 1180px) {
  .stats-grid {
    grid-template-columns: repeat(2, 1fr);
  }
}

@media (max-width: 760px) {
  .stats-grid {
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }

  .stat-card {
    padding: 14px;
    min-height: 86px;
  }

  .stat-main strong {
    font-size: 21px;
  }

  .stat-spark {
    display: none;
  }

  .toolbar-actions {
    width: 100%;
  }

  .search-box {
    flex: 1;
    min-width: 180px;
  }

  .group-filter {
    width: 130px;
  }

  .table-foot span:last-child {
    display: none;
  }
}
</style>
