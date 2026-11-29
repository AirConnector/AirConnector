<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import {
  Delete,
  Key,
  Lock,
  Plus,
  Search,
  SwitchButton,
  UserFilled,
} from '@element-plus/icons-vue'
import { usersApi } from '@/api/users'
import { apiError } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { formatDate, relativeTime } from '@/utils/format'
import type { ManagedUser, Role } from '@/types'

const auth = useAuthStore()
const loading = ref(false)
const users = ref<ManagedUser[]>([])
const search = ref('')
const roleFilter = ref('')
const createOpen = ref(false)
const createRef = ref<FormInstance>()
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
    ElMessage.error(apiError(error))
  } finally {
    loading.value = false
  }
}

function openCreate() {
  createForm.username = ''
  createForm.password = generatePassword()
  createForm.role = 'user'
  createOpen.value = true
  setTimeout(() => createRef.value?.clearValidate(), 0)
}

function generatePassword(): string {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%'
  const bytes = crypto.getRandomValues(new Uint8Array(14))
  return Array.from(bytes, (byte) => alphabet[byte % alphabet.length]).join('')
}

async function submitCreate() {
  if (!createRef.value) return
  const valid = await createRef.value.validate().catch(() => false)
  if (!valid) return
  creating.value = true
  try {
    await usersApi.create({ ...createForm, username: createForm.username.trim() })
    ElMessage.success('用户已创建')
    createOpen.value = false
    await load()
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    creating.value = false
  }
}

async function toggleDisabled(user: ManagedUser, value: boolean) {
  updatingId.value = user.id
  try {
    await usersApi.update(user.id, { disabled: value })
    user.disabled = value
    ElMessage.success(value ? `已禁用 ${user.username}` : `已启用 ${user.username}`)
  } catch (error) {
    ElMessage.error(apiError(error))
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
    ElMessage.success(`已将 ${user.username} 设为${role === 'admin' ? '管理员' : '普通用户'}`)
    await load()
  } catch (error) {
    ElMessage.error(apiError(error))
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
    ElMessage.warning('密码至少 6 个字符')
    return
  }
  resetting.value = true
  try {
    await usersApi.resetPassword(resetTarget.value.id, resetPassword.value)
    ElMessage.success(`已重置 ${resetTarget.value.username} 的密码`)
    resetOpen.value = false
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    resetting.value = false
  }
}

async function removeUser(user: ManagedUser) {
  try {
    await ElMessageBox.confirm(
      `删除用户「${user.username}」后，其全部主机、指令与 SFTP 会话都将被永久删除。`,
      '删除用户',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消',
        confirmButtonClass: 'el-button--danger',
      },
    )
    await usersApi.remove(user.id)
    ElMessage.success('用户已删除')
    await load()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

async function copyPassword() {
  try {
    await navigator.clipboard.writeText(resetPassword.value)
    ElMessage.success('密码已复制')
  } catch {
    ElMessage.info('请手动选中复制密码')
  }
}

onMounted(load)
</script>

<template>
  <div class="page-shell users-page">
    <section class="admin-hero">
      <div class="admin-shield"><el-icon><UserFilled /></el-icon><span class="pulse" /></div>
      <div class="admin-copy">
        <span class="admin-kicker">ADMIN CONTROL</span>
        <h2>用户与权限</h2>
        <p>管理员可创建、禁用和删除用户，并重置密码。资产仍按用户独立隔离，管理员无法访问其他用户的私有主机。</p>
      </div>
      <div class="admin-metrics">
        <div><strong>{{ stats.total }}</strong><span>全部用户</span></div>
        <div><strong>{{ stats.admins }}</strong><span>管理员</span></div>
        <div><strong>{{ stats.active }}</strong><span>可用账号</span></div>
      </div>
    </section>

    <section class="section-card">
      <div class="user-toolbar">
        <div class="toolbar-copy">
          <span class="toolbar-icon"><el-icon><UserFilled /></el-icon></span>
          <div>
            <h3>平台账号</h3>
            <p>共 {{ stats.total }} 个账号 · {{ stats.disabled }} 个已禁用</p>
          </div>
        </div>
        <div class="toolbar-actions">
          <el-input v-model="search" class="search-box" placeholder="搜索用户名" clearable :prefix-icon="Search" />
          <el-select v-model="roleFilter" class="role-filter" placeholder="全部角色" clearable>
            <el-option label="管理员" value="admin" />
            <el-option label="普通用户" value="user" />
          </el-select>
          <el-button type="primary" :icon="Plus" @click="openCreate">新增用户</el-button>
        </div>
      </div>

      <el-table v-loading="loading" :data="filteredUsers" row-key="id" class="user-table">
        <el-table-column label="用户" min-width="220">
          <template #default="{ row }">
            <div class="user-identity">
              <span class="user-avatar" :class="row.role">{{ row.username.slice(0, 1).toUpperCase() }}</span>
              <div class="user-copy">
                <strong>
                  {{ row.username }}
                  <span v-if="row.id === auth.user?.id" class="self-tag">我</span>
                </strong>
                <small>ID #{{ String(row.id).padStart(3, '0') }}</small>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="角色" width="150">
          <template #default="{ row }">
            <el-select
              :model-value="row.role"
              size="small"
              class="role-select"
              :disabled="row.id === auth.user?.id || updatingId === row.id"
              @change="changeRole(row, $event as Role)"
            >
              <el-option label="管理员" value="admin" />
              <el-option label="普通用户" value="user" />
            </el-select>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="120">
          <template #default="{ row }">
            <div class="status-cell">
              <span class="status-dot" :class="{ off: row.disabled }" />
              <span>{{ row.disabled ? '已禁用' : '正常' }}</span>
              <el-switch
                :model-value="!row.disabled"
                size="small"
                :disabled="row.id === auth.user?.id || updatingId === row.id"
                @change="toggleDisabled(row, !$event)"
              />
            </div>
          </template>
        </el-table-column>
        <el-table-column label="创建时间" width="170">
          <template #default="{ row }">
            <div class="time-cell">{{ formatDate(row.created_at) }}</div>
            <div class="time-relative">{{ relativeTime(row.created_at) }}</div>
          </template>
        </el-table-column>
        <el-table-column label="最近更新" width="120">
          <template #default="{ row }">
            <span class="time-relative">{{ relativeTime(row.updated_at) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="190" fixed="right">
          <template #default="{ row }">
            <div class="row-actions">
              <el-button size="small" :icon="Key" @click="openReset(row)">重置密码</el-button>
              <el-tooltip content="删除用户" placement="top">
                <el-button
                  size="small"
                  type="danger"
                  plain
                  :icon="Delete"
                  :disabled="row.id === auth.user?.id"
                  @click="removeUser(row)"
                />
              </el-tooltip>
            </div>
          </template>
        </el-table-column>
        <template #empty>
          <div class="empty-users">
            <el-icon><UserFilled /></el-icon>
            <h4>没有匹配的用户</h4>
            <p>调整搜索条件，或创建一个新的平台账号。</p>
          </div>
        </template>
      </el-table>

      <div class="users-foot">
        <span><el-icon><Lock /></el-icon> 所有操作仅限管理员</span>
        <span>用户资产严格隔离 · 级联清理</span>
      </div>
    </section>

    <el-dialog v-model="createOpen" title="新增用户" width="440px" append-to-body>
      <div class="dialog-note">
        <el-icon><SwitchButton /></el-icon>
        <span>新用户创建后即可登录，并拥有独立的私有资产空间。</span>
      </div>
      <el-form ref="createRef" :model="createForm" :rules="createRules" label-position="top">
        <el-form-item label="用户名" prop="username">
          <el-input v-model="createForm.username" placeholder="3-64 个字符" autocomplete="off" />
        </el-form-item>
        <el-form-item label="初始密码" prop="password">
          <div class="password-generate">
            <el-input v-model="createForm.password" autocomplete="new-password" />
            <el-button @click="createForm.password = generatePassword()">重新生成</el-button>
          </div>
        </el-form-item>
        <el-form-item label="角色">
          <el-radio-group v-model="createForm.role">
            <el-radio-button value="user">普通用户</el-radio-button>
            <el-radio-button value="admin">管理员</el-radio-button>
          </el-radio-group>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createOpen = false">取消</el-button>
        <el-button type="primary" :loading="creating" @click="submitCreate">创建用户</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="resetOpen" title="重置用户密码" width="430px" append-to-body>
      <div v-if="resetTarget" class="reset-identity">
        <span class="user-avatar" :class="resetTarget.role">{{ resetTarget.username.slice(0, 1).toUpperCase() }}</span>
        <div>
          <strong>{{ resetTarget.username }}</strong>
          <span>{{ resetTarget.role === 'admin' ? '管理员' : '普通用户' }}</span>
        </div>
      </div>
      <el-form label-position="top" @submit.prevent="submitReset">
        <el-form-item label="新密码">
          <div class="password-generate">
            <el-input v-model="resetPassword" autocomplete="new-password" @keyup.enter="submitReset" />
            <el-button @click="resetPassword = generatePassword()">重新生成</el-button>
          </div>
        </el-form-item>
      </el-form>
      <p class="reset-hint">请将新密码安全地传递给用户，并提醒其登录后立即修改。</p>
      <template #footer>
        <el-button @click="copyPassword">复制密码</el-button>
        <el-button @click="resetOpen = false">取消</el-button>
        <el-button type="primary" :loading="resetting" @click="submitReset">确认重置</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.users-page {
  gap: 18px;
}

.admin-hero {
  position: relative;
  min-height: 136px;
  padding: 24px 28px;
  border-radius: 15px;
  display: flex;
  align-items: center;
  gap: 19px;
  color: #dfeef7;
  overflow: hidden;
  background:
    radial-gradient(circle at 82% 10%, rgba(81, 116, 232, 0.15), transparent 33%),
    radial-gradient(circle at 8% 110%, rgba(25, 185, 161, 0.1), transparent 35%),
    linear-gradient(115deg, #0c1726, #101f31);
  box-shadow: 0 16px 40px rgba(12, 28, 43, 0.12);
}

.admin-hero::before {
  content: '';
  position: absolute;
  inset: 0;
  background-image: radial-gradient(rgba(150, 186, 210, 0.12) 0.7px, transparent 0.7px);
  background-size: 14px 14px;
  mask-image: linear-gradient(90deg, transparent 35%, #000);
  opacity: 0.45;
}

.admin-shield {
  position: relative;
  z-index: 1;
  width: 59px;
  height: 59px;
  flex: 0 0 59px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 16px;
  border: 1px solid rgba(25, 185, 161, 0.25);
  background: linear-gradient(145deg, rgba(25, 185, 161, 0.16), rgba(25, 185, 161, 0.04));
  color: var(--teal-bright);
  font-size: 25px;
}

.pulse {
  position: absolute;
  right: 10px;
  bottom: 10px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--teal-bright);
  box-shadow: 0 0 0 3px rgba(25, 185, 161, 0.12);
}

.admin-copy {
  position: relative;
  z-index: 1;
}

.admin-kicker {
  color: #547a72;
  font-family: var(--font-mono);
  font-size: 7.5px;
  letter-spacing: 0.15em;
}

.admin-copy h2 {
  margin: 8px 0 5px;
  font-size: 24px;
  font-weight: 720;
  letter-spacing: -0.04em;
  color: #f3fbff;
}

.admin-copy p {
  margin: 0;
  max-width: 620px;
  color: #7892a4;
  font-size: 10.5px;
  line-height: 1.7;
}

.admin-metrics {
  position: relative;
  z-index: 1;
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 0;
  flex: 0 0 auto;
}

.admin-metrics div {
  padding: 3px 22px;
  border-left: 1px solid rgba(143, 177, 200, 0.12);
  text-align: center;
}

.admin-metrics strong {
  display: block;
  font-family: var(--font-mono);
  font-size: 25px;
  font-weight: 500;
  color: #e9f6fc;
  letter-spacing: -0.04em;
}

.admin-metrics span {
  color: #5e7c90;
  font-size: 8.5px;
}

.user-toolbar {
  padding: 13px 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  border-bottom: 1px solid var(--line);
  flex-wrap: wrap;
}

.toolbar-copy {
  display: flex;
  align-items: center;
  gap: 10px;
}

.toolbar-icon {
  width: 33px;
  height: 33px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 9px;
  background: #eef2fd;
  color: #5c73ce;
  font-size: 15px;
}

.toolbar-copy h3 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
}

.toolbar-copy p {
  margin: 3px 0 0;
  color: var(--muted);
  font-size: 10px;
}

.toolbar-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}

.search-box {
  width: 210px;
}

.role-filter {
  width: 120px;
}

.user-identity {
  display: flex;
  align-items: center;
  gap: 10px;
}

.user-avatar {
  width: 35px;
  height: 35px;
  flex: 0 0 35px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 10px;
  background: linear-gradient(145deg, #edf6f4, #f8fbfb);
  border: 1px solid #dfefeb;
  color: #168a77;
  font-size: 12px;
  font-weight: 700;
}

.user-avatar.admin {
  background: linear-gradient(145deg, #eef1ff, #f8f9ff);
  border-color: #dfe4f7;
  color: #4f65c4;
}

.user-copy strong {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 12.5px;
  font-weight: 650;
}

.self-tag {
  padding: 1px 5px;
  border-radius: 4px;
  background: #e9f7f4;
  color: #148a77;
  font-size: 8px;
  font-weight: 500;
}

.user-copy small {
  display: block;
  margin-top: 2px;
  color: #9ba9b7;
  font-family: var(--font-mono);
  font-size: 8.5px;
}

.role-select {
  width: 112px;
}

.status-cell {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 10.5px;
  color: #6f8193;
}

.status-cell .el-switch {
  margin-left: 2px;
  transform: scale(0.85);
}

.status-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: #2fb99f;
  box-shadow: 0 0 0 2px rgba(47, 185, 159, 0.1);
}

.status-dot.off {
  background: #b3bfca;
  box-shadow: none;
}

.time-cell {
  color: #5b6e81;
  font-size: 10.5px;
}

.time-relative {
  margin-top: 3px;
  color: #9dabba;
  font-size: 9px;
}

.row-actions {
  display: flex;
  align-items: center;
  gap: 5px;
}

.row-actions :deep(.el-button) {
  font-size: 10.5px;
}

.empty-users {
  padding: 44px 20px;
  color: var(--muted);
  text-align: center;
}

.empty-users > .el-icon {
  font-size: 30px;
  color: #bccbd8;
}

.empty-users h4 {
  margin: 10px 0 4px;
  color: var(--ink);
  font-size: 13px;
}

.empty-users p {
  margin: 0;
  font-size: 10.5px;
}

.users-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 20px;
  color: #9aa8b6;
  font-size: 9.5px;
  border-top: 1px solid #f2f5f8;
}

.users-foot span:first-child {
  display: flex;
  align-items: center;
  gap: 4px;
}

.dialog-note {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 11px 13px;
  margin-bottom: 17px;
  border-radius: 8px;
  background: #f6fafa;
  border: 1px solid #e4f0ed;
  color: #68817b;
  font-size: 10.5px;
  line-height: 1.6;
}

.dialog-note .el-icon {
  margin-top: 2px;
  color: var(--teal);
}

.password-generate {
  width: 100%;
  display: flex;
  gap: 8px;
}

.password-generate :deep(.el-input) {
  flex: 1;
}

.reset-identity {
  display: flex;
  align-items: center;
  gap: 11px;
  margin-bottom: 18px;
  padding: 12px;
  border-radius: 9px;
  background: #f8fafc;
  border: 1px solid var(--line);
}

.reset-identity strong {
  display: block;
  font-size: 12.5px;
}

.reset-identity span:not(.user-avatar) {
  color: var(--muted);
  font-size: 9.5px;
}

.reset-hint {
  margin: 0;
  color: #9aa7b4;
  font-size: 10px;
  line-height: 1.6;
}

@media (max-width: 1000px) {
  .admin-metrics {
    display: none;
  }
}

@media (max-width: 700px) {
  .admin-hero {
    padding: 20px;
  }

  .admin-shield {
    width: 48px;
    height: 48px;
    flex-basis: 48px;
    font-size: 20px;
  }

  .admin-copy h2 {
    font-size: 21px;
  }

  .toolbar-actions {
    width: 100%;
  }

  .search-box {
    flex: 1;
  }

  .users-foot span:last-child {
    display: none;
  }
}
</style>
