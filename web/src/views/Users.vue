<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue'
import {
  NButton,
  NDataTable,
  NForm,
  NFormItem,
  NIcon,
  NInput,
  NModal,
  NSelect,
  NSwitch,
  NTooltip,
  type DataTableColumns,
  type FormInst,
  type FormRules,
} from 'naive-ui'
import { KeyRound, LockKeyhole, Plus, Power, Search, Trash2, UserRound } from 'lucide-vue-next'
import { usersApi } from '@/api/users'
import { apiError } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { formatDate, relativeTime } from '@/utils/format'
import { dialog, message } from '@/utils/naiveApi'
import type { ManagedUser, Role } from '@/types'

const auth = useAuthStore()
const loading = ref(false)
const users = ref<ManagedUser[]>([])
const search = ref('')
const roleFilter = ref<string | null>(null)
const createOpen = ref(false)
const createRef = ref<FormInst | null>(null)
const creating = ref(false)
const createForm = reactive<{ username: string; password: string; role: Role }>({
  username: '',
  password: '',
  role: 'user',
})
const createRules: FormRules = {
  username: [
    { required: true, message: '请输入用户名', trigger: 'blur' },
    { min: 3, max: 64, message: '用户名长度需为 3-64 个字符', trigger: 'blur' },
  ],
  password: [
    { required: true, message: '请输入初始密码', trigger: 'blur' },
    { min: 6, message: '密码至少 6 个字符', trigger: 'blur' },
  ],
}
const roleOptions = [
  { label: '管理员', value: 'admin' },
  { label: '普通用户', value: 'user' },
]

const resetOpen = ref(false)
const resetTarget = ref<ManagedUser | null>(null)
const resetPassword = ref('')
const resetting = ref(false)
const updatingId = ref<number | null>(null)

const filteredUsers = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  return users.value.filter((user) => {
    if (roleFilter.value && user.role !== roleFilter.value) return false
    if (!keyword) return true
    return user.username.toLowerCase().includes(keyword)
  })
})

const stats = computed(() => ({
  total: users.value.length,
  admins: users.value.filter((user) => user.role === 'admin').length,
  active: users.value.filter((user) => !user.disabled).length,
  disabled: users.value.filter((user) => user.disabled).length,
}))

async function load() {
  loading.value = true
  try {
    users.value = await usersApi.list()
  } catch (error) {
    message.error(apiError(error))
  } finally {
    loading.value = false
  }
}

function openCreate() {
  createForm.username = ''
  createForm.password = generatePassword()
  createForm.role = 'user'
  createOpen.value = true
  setTimeout(() => createRef.value?.restoreValidation(), 0)
}

function generatePassword(): string {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%'
  const bytes = crypto.getRandomValues(new Uint8Array(14))
  return Array.from(bytes, (byte) => alphabet[byte % alphabet.length]).join('')
}

async function submitCreate() {
  if (!createRef.value) return
  const valid = await createRef.value.validate().then(() => true).catch(() => false)
  if (!valid) return
  creating.value = true
  try {
    await usersApi.create({ ...createForm, username: createForm.username.trim() })
    message.success('用户已创建')
    createOpen.value = false
    await load()
  } catch (error) {
    message.error(apiError(error))
  } finally {
    creating.value = false
  }
}

async function toggleDisabled(user: ManagedUser, value: boolean) {
  updatingId.value = user.id
  try {
    await usersApi.update(user.id, { disabled: value })
    user.disabled = value
    message.success(value ? `已禁用 ${user.username}` : `已启用 ${user.username}`)
  } catch (error) {
    message.error(apiError(error))
    await load()
  } finally {
    updatingId.value = null
  }
}

async function changeRole(user: ManagedUser, role: Role) {
  updatingId.value = user.id
  try {
    await usersApi.update(user.id, { role })
    user.role = role
    message.success(`已将 ${user.username} 设为${role === 'admin' ? '管理员' : '普通用户'}`)
    await load()
  } catch (error) {
    message.error(apiError(error))
    await load()
  } finally {
    updatingId.value = null
  }
}

function openReset(user: ManagedUser) {
  resetTarget.value = user
  resetPassword.value = generatePassword()
  resetOpen.value = true
}

async function submitReset() {
  if (!resetTarget.value) return
  if (resetPassword.value.length < 6) {
    message.warning('密码至少 6 个字符')
    return
  }
  resetting.value = true
  try {
    await usersApi.resetPassword(resetTarget.value.id, resetPassword.value)
    message.success(`已重置 ${resetTarget.value.username} 的密码`)
    resetOpen.value = false
  } catch (error) {
    message.error(apiError(error))
  } finally {
    resetting.value = false
  }
}

function removeUser(user: ManagedUser) {
  dialog.warning({
    title: '删除用户',
    content: `删除用户「${user.username}」后，其全部主机、指令与 SFTP 会话都将被永久删除。`,
    positiveText: '确认删除',
    negativeText: '取消',
    positiveButtonProps: { type: 'error' },
    onPositiveClick: async () => {
      try {
        await usersApi.remove(user.id)
        message.success('用户已删除')
        await load()
      } catch (error) {
        message.error(apiError(error))
        return false
      }
    },
  })
}

async function copyPassword() {
  try {
    await navigator.clipboard.writeText(resetPassword.value)
    message.success('密码已复制')
  } catch {
    message.info('请手动选中复制密码')
  }
}

const columns = computed<DataTableColumns<ManagedUser>>(() => [
  {
    title: '用户',
    key: 'username',
    minWidth: 220,
    render: (row) => h('div', { class: 'user-identity' }, [
      h('span', { class: ['user-avatar', row.role] }, row.username.slice(0, 1).toUpperCase()),
      h('div', { class: 'user-copy' }, [
        h('strong', [
          row.username,
          row.id === auth.user?.id ? h('span', { class: 'self-tag' }, '我') : null,
        ]),
        h('small', `ID #${String(row.id).padStart(3, '0')}`),
      ]),
    ]),
  },
  {
    title: '角色',
    key: 'role',
    width: 150,
    render: (row) => h(NSelect, {
      value: row.role,
      size: 'small',
      class: 'role-select',
      options: roleOptions,
      disabled: row.id === auth.user?.id || updatingId.value === row.id,
      'onUpdate:value': (role: Role) => changeRole(row, role),
    }),
  },
  {
    title: '状态',
    key: 'disabled',
    width: 145,
    render: (row) => h('div', { class: 'status-cell' }, [
      h('span', { class: ['status-dot', { off: row.disabled }] }),
      h('span', row.disabled ? '已禁用' : '正常'),
      h(NSwitch, {
        value: !row.disabled,
        size: 'small',
        disabled: row.id === auth.user?.id || updatingId.value === row.id,
        'onUpdate:value': (enabled: boolean) => toggleDisabled(row, !enabled),
      }),
    ]),
  },
  {
    title: '创建时间',
    key: 'created_at',
    width: 170,
    render: (row) => h('div', [
      h('div', { class: 'time-cell' }, formatDate(row.created_at)),
      h('div', { class: 'time-relative' }, relativeTime(row.created_at)),
    ]),
  },
  {
    title: '最近更新',
    key: 'updated_at',
    width: 120,
    render: (row) => h('span', { class: 'time-relative' }, relativeTime(row.updated_at)),
  },
  {
    title: '操作',
    key: 'actions',
    width: 190,
    fixed: 'right',
    render: (row) => h('div', { class: 'row-actions' }, [
      h(NButton, { size: 'small', onClick: () => openReset(row) }, {
        icon: () => h(NIcon, null, { default: () => h(KeyRound) }),
        default: () => '重置密码',
      }),
      h(NTooltip, null, {
        trigger: () => h(NButton, {
          size: 'small',
          type: 'error',
          quaternary: true,
          disabled: row.id === auth.user?.id,
          onClick: () => removeUser(row),
        }, { icon: () => h(NIcon, null, { default: () => h(Trash2) }) }),
        default: () => '删除用户',
      }),
    ]),
  },
])

onMounted(load)
</script>

<template>
  <div class="page-shell users-page">
    <header class="page-heading">
      <div><h2>用户与权限</h2><p>管理员可创建、禁用和删除用户；私有主机仍按用户严格隔离 · {{ stats.total }} 个账号 / {{ stats.admins }} 名管理员</p></div>
    </header>

    <section class="section-card">
      <div class="user-toolbar">
        <div class="toolbar-copy">
          <span class="toolbar-icon"><UserRound :size="16" /></span>
          <div>
            <h3>平台账号</h3>
            <p>共 {{ stats.total }} 个账号 · {{ stats.disabled }} 个已禁用</p>
          </div>
        </div>
        <div class="toolbar-actions">
          <NInput v-model:value="search" class="search-box" size="small" placeholder="搜索用户名" clearable>
            <template #prefix><NIcon><Search /></NIcon></template>
          </NInput>
          <NSelect v-model:value="roleFilter" class="role-filter" size="small" placeholder="全部角色" clearable :options="roleOptions" />
          <NButton type="primary" size="small" @click="openCreate">
            <template #icon><NIcon><Plus /></NIcon></template>
            新增用户
          </NButton>
        </div>
      </div>

      <NDataTable
        class="user-table"
        size="small"
        :columns="columns"
        :data="filteredUsers"
        :loading="loading"
        :row-key="(row: ManagedUser) => row.id"
        :scroll-x="1055"
      >
        <template #empty>
          <div class="empty-users">
            <UserRound :size="30" />
            <h4>没有匹配的用户</h4>
            <p>调整搜索条件，或创建一个新的平台账号。</p>
          </div>
        </template>
      </NDataTable>

      <div class="users-foot">
        <span><LockKeyhole :size="12" /> 所有操作仅限管理员</span>
        <span>用户资产严格隔离 · 级联清理</span>
      </div>
    </section>

    <NModal v-model:show="createOpen" preset="card" size="small" title="新增用户" class="user-dialog" :mask-closable="false">
      <div class="dialog-note">
        <Power :size="16" />
        <span>新用户创建后即可登录，并拥有独立的私有资产空间。</span>
      </div>
      <NForm ref="createRef" :model="createForm" :rules="createRules" label-placement="top" @submit.prevent="submitCreate">
        <NFormItem label="用户名" path="username">
          <NInput v-model:value="createForm.username" placeholder="3-64 个字符" autocomplete="off" />
        </NFormItem>
        <NFormItem label="初始密码" path="password">
          <div class="password-generate">
            <NInput v-model:value="createForm.password" autocomplete="new-password" />
            <NButton size="small" @click="createForm.password = generatePassword()">重新生成</NButton>
          </div>
        </NFormItem>
        <NFormItem label="角色" path="role">
          <NSelect v-model:value="createForm.role" :options="roleOptions" />
        </NFormItem>
      </NForm>
      <template #footer>
        <div class="dialog-actions">
          <NButton size="small" @click="createOpen = false">取消</NButton>
          <NButton size="small" type="primary" :loading="creating" @click="submitCreate">创建用户</NButton>
        </div>
      </template>
    </NModal>

    <NModal v-model:show="resetOpen" preset="card" size="small" title="重置用户密码" class="user-dialog" :mask-closable="false">
      <div v-if="resetTarget" class="reset-identity">
        <span class="user-avatar" :class="resetTarget.role">{{ resetTarget.username.slice(0, 1).toUpperCase() }}</span>
        <div>
          <strong>{{ resetTarget.username }}</strong>
          <span>{{ resetTarget.role === 'admin' ? '管理员' : '普通用户' }}</span>
        </div>
      </div>
      <NForm label-placement="top" @submit.prevent="submitReset">
        <NFormItem label="新密码">
          <div class="password-generate">
            <NInput v-model:value="resetPassword" autocomplete="new-password" @keyup.enter="submitReset" />
            <NButton size="small" @click="resetPassword = generatePassword()">重新生成</NButton>
          </div>
        </NFormItem>
      </NForm>
      <p class="reset-hint">请将新密码安全地传递给用户，并提醒其登录后立即修改。</p>
      <template #footer>
        <div class="dialog-actions">
          <NButton size="small" @click="copyPassword">复制密码</NButton>
          <NButton size="small" @click="resetOpen = false">取消</NButton>
          <NButton size="small" type="primary" :loading="resetting" @click="submitReset">确认重置</NButton>
        </div>
      </template>
    </NModal>
  </div>
</template>

<style scoped>
.users-page { gap: 18px; }













.user-toolbar {
  padding: 13px 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  border-bottom: 1px solid var(--ac-border);
  flex-wrap: wrap;
}
.toolbar-copy { display: flex; align-items: center; gap: 10px; }
.toolbar-icon {
  width: 33px;
  height: 33px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 9px;
  background: var(--ac-panel-raised);
  color: var(--ac-primary);
}
.toolbar-copy h3 { margin: 0; font-size: 14px; font-weight: 650; }
.toolbar-copy p { margin: 3px 0 0; color: var(--ac-text-muted); font-size: 10px; }
.toolbar-actions { display: flex; align-items: center; gap: 8px; }
.search-box { width: 210px; }
.role-filter { width: 120px; }
.user-identity { display: flex; align-items: center; gap: 10px; }
.user-avatar {
  width: 35px;
  height: 35px;
  flex: 0 0 35px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  background: color-mix(in srgb, var(--ac-success) 10%, var(--ac-panel));
  border: 1px solid color-mix(in srgb, var(--ac-success) 25%, var(--ac-border));
  color: var(--ac-success);
  font-size: 12px;
  font-weight: 700;
}
.user-avatar.admin {
  background: color-mix(in srgb, var(--ac-primary) 10%, var(--ac-panel));
  border-color: color-mix(in srgb, var(--ac-primary) 25%, var(--ac-border));
  color: var(--ac-primary);
}
.user-copy strong { display: flex; align-items: center; gap: 5px; font-size: 12.5px; font-weight: 650; }
.self-tag {
  padding: 1px 5px;
  border-radius: 4px;
  background: color-mix(in srgb, var(--ac-success) 12%, var(--ac-panel));
  color: var(--ac-success);
  font-size: 8px;
  font-weight: 500;
}
.user-copy small { display: block; margin-top: 2px; color: var(--ac-text-muted); font-family: var(--font-mono); font-size: 8.5px; }
.role-select { width: 112px; }
.status-cell { display: flex; align-items: center; gap: 6px; font-size: 10.5px; color: var(--ac-text-secondary); }
.status-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--ac-success);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--ac-success) 10%, transparent);
}
.status-dot.off { background: var(--ac-text-muted); box-shadow: none; }
.time-cell { color: var(--ac-text-secondary); font-size: 10.5px; }
.time-relative { margin-top: 3px; color: var(--ac-text-muted); font-size: 9px; }
.row-actions { display: flex; align-items: center; gap: 5px; }
.empty-users { padding: 44px 20px; color: var(--ac-text-muted); text-align: center; }
.empty-users h4 { margin: 10px 0 4px; color: var(--ac-text); font-size: 13px; }
.empty-users p { margin: 0; font-size: 10.5px; }
.users-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 20px;
  color: var(--ac-text-muted);
  font-size: 9.5px;
  border-top: 1px solid var(--ac-border-soft);
}
.users-foot span:first-child { display: flex; align-items: center; gap: 4px; }
.dialog-note {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 11px 13px;
  margin-bottom: 17px;
  border-radius: 8px;
  background: var(--ac-panel-inset);
  border: 1px solid var(--ac-border-soft);
  color: var(--ac-text-secondary);
  font-size: 10.5px;
  line-height: 1.6;
}
.dialog-note svg { margin-top: 2px; flex-shrink: 0; color: var(--ac-primary); }
.password-generate { width: 100%; display: flex; gap: 8px; align-items: center; }
.reset-identity {
  display: flex;
  align-items: center;
  gap: 11px;
  margin-bottom: 18px;
  padding: 12px;
  border-radius: 9px;
  background: var(--ac-panel-inset);
  border: 1px solid var(--ac-border);
}
.reset-identity strong { display: block; font-size: 12.5px; }
.reset-identity span:not(.user-avatar) { color: var(--ac-text-muted); font-size: 9.5px; }
.reset-hint { margin: 0; color: var(--ac-text-muted); font-size: 10px; line-height: 1.6; }
.dialog-actions { display: flex; justify-content: flex-end; gap: 8px; }
:deep(.user-table .n-data-table-td) { padding-top: 8px; padding-bottom: 8px; }
@media (max-width: 1000px) { .admin-metrics { display: none; } }
@media (max-width: 700px) {

  .admin-shield { width: 48px; height: 48px; flex-basis: 48px; }
  .admin-copy h2 { font-size: 21px; }
  .toolbar-actions { width: 100%; }
  .search-box { flex: 1; }
  .users-foot span:last-child { display: none; }
}
</style>
