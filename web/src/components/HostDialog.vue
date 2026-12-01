<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Key, Lock, Monitor, Plus } from '@element-plus/icons-vue'
import { hostsApi } from '@/api/hosts'
import { apiError } from '@/api/client'
import { osPresets, versionsFor } from '@/utils/osPresets'
import type { Credential, Host, HostPayload } from '@/types'

const props = defineProps<{
  modelValue: boolean
  host: Host | null
  groups: string[]
  credentials: Credential[]
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: [host: Host]
}>()

const formRef = ref<FormInstance>()
const saving = ref(false)
const selectedCredentialId = ref(0)
const form = reactive<HostPayload>({
  name: '',
  group_name: '默认分组',
  host: '',
  port: 22,
  username: 'root',
  auth_type: 'password',
  password: '',
  private_key: '',
  passphrase: '',
  credential_id: null,
  os_name: '',
  os_version: '',
  remark: '',
  persist_session: true,
})

const isEdit = computed(() => Boolean(props.host))
const versionOptions = computed(() => versionsFor(form.os_name))
const title = computed(() => (isEdit.value ? '编辑主机' : '添加主机'))
const selectedCredential = computed(() => props.credentials.find((item) => item.id === selectedCredentialId.value) || null)
const useVault = computed(() => selectedCredentialId.value > 0)

const rules: FormRules = {
  name: [{ required: true, message: '请填写主机别名', trigger: 'blur' }],
  host: [{ required: true, message: '请填写 IP 地址或域名', trigger: 'blur' }],
  port: [{ required: true, message: '请输入端口', trigger: 'blur' }],
  username: [{ required: true, message: '请填写 SSH 用户名', trigger: 'blur' }],
  password: [
    {
      validator: (_rule, value, callback) => {
        if (!useVault.value && form.auth_type === 'password' && !value && !props.host?.has_password) {
          callback(new Error('密码认证需要填写密码'))
        } else callback()
      },
      trigger: 'blur',
    },
  ],
  private_key: [
    {
      validator: (_rule, value, callback) => {
        if (!useVault.value && form.auth_type === 'key' && !value && !props.host?.has_private_key) {
          callback(new Error('密钥认证需要填写私钥'))
        } else callback()
      },
      trigger: 'blur',
    },
  ],
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    const host = props.host
    form.name = host?.name || ''
    form.group_name = host?.group_name || props.groups[0] || '默认分组'
    form.host = host?.host || ''
    form.port = host?.port || 22
    form.username = host?.username || 'root'
    form.auth_type = host?.auth_type || 'password'
    form.password = ''
    form.private_key = ''
    form.passphrase = ''
    form.credential_id = host?.credential_id || null
    selectedCredentialId.value = host?.credential_id || 0
    form.os_name = host?.os_name || ''
    form.os_version = host?.os_version || ''
    form.remark = host?.remark || ''
    form.persist_session = host?.persist_session !== false
    formRef.value?.clearValidate()
  },
)

function onCredentialChange(value: number) {
  selectedCredentialId.value = value
  const credential = props.credentials.find((item) => item.id === value)
  if (credential) {
    form.auth_type = credential.auth_type
    form.password = ''
    form.private_key = ''
    form.passphrase = ''
  }
  form.credential_id = value > 0 ? value : null
  formRef.value?.clearValidate(['password', 'private_key'])
}

function onOSTypeChange(value: string) {
  if (form.os_version && !versionsFor(value).includes(form.os_version)) {
    form.os_version = ''
  }
}

async function submit() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return
  saving.value = true
  try {
    const payload: HostPayload = {
      ...form,
      credential_id: selectedCredentialId.value > 0 ? selectedCredentialId.value : null,
      auth_type: useVault.value ? (selectedCredential.value?.auth_type || form.auth_type) : form.auth_type,
      password: useVault.value ? '' : form.password,
      private_key: useVault.value ? '' : form.private_key,
      passphrase: useVault.value ? '' : form.passphrase,
      name: form.name.trim(),
      group_name: form.group_name.trim() || '默认分组',
      host: form.host.trim(),
      username: form.username.trim(),
      os_name: form.os_name.trim().toLowerCase(),
      os_version: form.os_version.trim(),
      remark: form.remark.trim(),
    }
    const saved = props.host ? await hostsApi.update(props.host.id, payload) : await hostsApi.create(payload)
    ElMessage.success(isEdit.value ? '主机已更新' : '主机已添加')
    emit('saved', saved)
    emit('update:modelValue', false)
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    :title="title"
    width="700px"
    top="6vh"
    append-to-body
    destroy-on-close
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" class="host-form">
      <div class="form-section-title"><span>01</span> 基本信息</div>
      <div class="form-grid">
        <el-form-item label="主机别名" prop="name">
          <el-input v-model="form.name" placeholder="例如：生产 Web 01" maxlength="80" />
        </el-form-item>
        <el-form-item label="分组">
          <el-select
            v-model="form.group_name"
            filterable
            allow-create
            default-first-option
            placeholder="选择或输入新分组"
          >
            <el-option v-for="group in groups" :key="group" :label="group" :value="group" />
          </el-select>
        </el-form-item>
        <el-form-item label="主机地址" prop="host">
          <el-input v-model="form.host" placeholder="192.168.1.10 或 example.com" />
        </el-form-item>
        <div class="inline-grid">
          <el-form-item label="端口" prop="port">
            <el-input-number v-model="form.port" :min="1" :max="65535" controls-position="right" style="width: 100%" />
          </el-form-item>
          <el-form-item label="SSH 用户" prop="username">
            <el-input v-model="form.username" placeholder="root" />
          </el-form-item>
        </div>
      </div>

      <div class="form-section-title"><span>02</span> 身份验证</div>
      <el-form-item label="凭据来源">
        <el-select
          :model-value="selectedCredentialId"
          class="credential-select"
          placeholder="选择凭据来源"
          @update:model-value="onCredentialChange(Number($event))"
        >
          <el-option label="内联凭据（手填密码或私钥）" :value="0" />
          <el-option
            v-for="credential in credentials"
            :key="credential.id"
            :label="`${credential.name} · ${credential.auth_type === 'key' ? '密钥' : '密码'}`"
            :value="credential.id"
          />
        </el-select>
        <div class="field-hint">可从凭据库选择可复用凭据；删除被引用的凭据前需先解除绑定。</div>
      </el-form-item>

      <div v-if="useVault && selectedCredential" class="vault-binding">
        <span class="vault-binding-icon"><el-icon><Key /></el-icon></span>
        <div>
          <strong>{{ selectedCredential.name }}</strong>
          <p>{{ selectedCredential.auth_type === 'key' ? 'SSH 私钥凭据' : 'SSH 密码凭据' }} · AES-256-GCM 加密存储</p>
        </div>
      </div>

      <el-radio-group v-if="!useVault" v-model="form.auth_type" class="auth-switch">
        <el-radio-button value="password">
          <el-icon><Lock /></el-icon>
          密码认证
        </el-radio-button>
        <el-radio-button value="key">
          <el-icon><Key /></el-icon>
          密钥认证
        </el-radio-button>
      </el-radio-group>

      <template v-if="!useVault && form.auth_type === 'password'">
        <el-form-item label="SSH 密码" prop="password" class="credential-field">
          <el-input
            v-model="form.password"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="isEdit && host?.has_password ? '已保存密码，留空表示不修改' : '输入 SSH 登录密码'"
          />
          <div v-if="isEdit && host?.has_password" class="field-hint">数据库中已存有加密密码，留空将保留原凭据。</div>
        </el-form-item>
      </template>

      <template v-else-if="!useVault">
        <el-form-item label="私钥内容" prop="private_key" class="credential-field">
          <el-input
            v-model="form.private_key"
            type="textarea"
            :rows="7"
            class="key-textarea"
            spellcheck="false"
            :placeholder="isEdit && host?.has_private_key ? '已保存私钥，留空表示不修改' : '-----BEGIN OPENSSH PRIVATE KEY-----'"
          />
          <div v-if="isEdit && host?.has_private_key" class="field-hint">留空将保留数据库中的加密私钥。</div>
        </el-form-item>
        <el-form-item label="私钥口令（可选）">
          <el-input
            v-model="form.passphrase"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="isEdit && host?.has_passphrase ? '已保存口令，留空表示不修改' : '私钥未加密时留空'"
          />
        </el-form-item>
      </template>

      <div class="form-section-title"><span>03</span> 系统标识与备注</div>
      <div class="form-grid">
        <el-form-item label="操作系统">
          <el-select
            v-model="form.os_name"
            filterable
            allow-create
            clearable
            default-first-option
            placeholder="连接后自动探测"
            @change="onOSTypeChange"
          >
            <el-option v-for="os in osPresets.filter((item) => item.name !== '*')" :key="os.name" :label="os.label" :value="os.name" />
          </el-select>
        </el-form-item>
        <el-form-item label="系统版本">
          <el-select v-model="form.os_version" filterable allow-create clearable default-first-option placeholder="例如 22.04">
            <el-option v-for="version in versionOptions" :key="version" :label="version" :value="version" />
          </el-select>
        </el-form-item>
      </div>
      <el-form-item label="备注">
        <el-input v-model="form.remark" type="textarea" :rows="2" maxlength="500" show-word-limit placeholder="用途、负责人或机房信息（可选）" />
      </el-form-item>
      <div class="security-note">
        <el-icon><Monitor /></el-icon>
        <span>密码、私钥与口令均使用 AES-256-GCM 加密后写入 SQLite，任何查询接口都不会返回凭据内容。</span>
      </div>
    </el-form>

    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="submit">
        <el-icon v-if="!isEdit"><Plus /></el-icon>
        {{ isEdit ? '保存修改' : '添加主机' }}
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.host-form {
  max-height: 68vh;
  overflow-y: auto;
  padding-right: 4px;
}

.form-section-title {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 7px 0 14px;
  color: #24364b;
  font-size: 12px;
  font-weight: 650;
  letter-spacing: 0.01em;
}

.form-section-title:not(:first-child) {
  margin-top: 24px;
  padding-top: 19px;
  border-top: 1px dashed var(--line);
}

.form-section-title span {
  color: var(--teal);
  font-family: var(--font-mono);
  font-size: 9px;
}

.form-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0 16px;
}

.inline-grid {
  display: grid;
  grid-template-columns: 0.72fr 1fr;
  gap: 13px;
}

.credential-select {
  width: 100%;
}

.persist-switch {
  width: 100%;
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 9px 10px;
  border-radius: 8px;
  border: 1px solid #e4ecef;
  background: #f9fbfc;
}

.persist-switch strong {
  display: block;
  color: #506879;
  font-size: 9.5px;
  font-weight: 600;
}

.persist-switch span {
  display: block;
  margin-top: 3px;
  color: #93a2ae;
  font-size: 8px;
  line-height: 1.55;
}

.vault-binding {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 16px;
  padding: 11px 12px;
  border-radius: 9px;
  border: 1px solid #dceee9;
  background: #f5fbf9;
}

.vault-binding-icon {
  width: 31px;
  height: 31px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 7px;
  background: #e6f5f1;
  color: #218d79;
  font-size: 14px;
}

.vault-binding strong {
  color: #405e57;
  font-size: 11px;
  font-weight: 650;
}

.vault-binding p {
  margin: 3px 0 0;
  color: #8ca09a;
  font-size: 9px;
}

.auth-switch {
  margin-bottom: 17px;
}

.auth-switch :deep(.el-radio-button__inner) {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 120px;
  justify-content: center;
  font-size: 12px;
}

.credential-field {
  margin-bottom: 15px;
}

.key-textarea :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 11px;
  line-height: 1.65;
}

.field-hint {
  margin-top: 5px;
  color: var(--muted);
  font-size: 10.5px;
  line-height: 1.5;
}

.security-note {
  display: flex;
  gap: 9px;
  align-items: flex-start;
  margin-top: 6px;
  padding: 11px 13px;
  border-radius: 9px;
  border: 1px solid #e3efec;
  background: #f6fbfa;
  color: #648077;
  font-size: 10.5px;
  line-height: 1.6;
}

.security-note .el-icon {
  margin-top: 2px;
  color: var(--teal);
}

@media (max-width: 620px) {
  .form-grid,
  .inline-grid {
    grid-template-columns: 1fr;
    gap: 0;
  }
}
</style>
