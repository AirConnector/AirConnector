<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import {
  NButton,
  NForm,
  NFormItem,
  NIcon,
  NInput,
  NInputNumber,
  NModal,
  NRadioButton,
  NRadioGroup,
  NSelect,
  type FormInst,
  type FormRules,
} from 'naive-ui'
import { KeyRound, LockKeyhole, Monitor, Plus } from 'lucide-vue-next'
import { hostsApi } from '@/api/hosts'
import { apiError } from '@/api/client'
import { message } from '@/utils/naiveApi'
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

const formRef = ref<FormInst>()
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
const versionOptions = computed(() => versionsFor(form.os_name).map((version) => ({ label: version, value: version })))
const title = computed(() => (isEdit.value ? '编辑主机' : '添加主机'))
const selectedCredential = computed(() => props.credentials.find((item) => item.id === selectedCredentialId.value) || null)
const useVault = computed(() => selectedCredentialId.value > 0)
const groupOptions = computed(() => props.groups.map((group) => ({ label: group, value: group })))
const credentialOptions = computed(() => [
  { label: '内联凭据（手填密码或私钥）', value: 0 },
  ...props.credentials.map((credential) => ({
    label: `${credential.name} · ${credential.auth_type === 'key' ? '密钥' : '密码'}`,
    value: credential.id,
  })),
])
const osOptions = computed(() => osPresets.filter((item) => item.name !== '*').map((os) => ({ label: os.label, value: os.name })))

const rules: FormRules = {
  name: [{ required: true, message: '请填写主机别名', trigger: ['blur', 'input'] }],
  host: [{ required: true, message: '请填写 IP 地址或域名', trigger: ['blur', 'input'] }],
  port: [{ required: true, type: 'number', message: '请输入端口', trigger: ['blur', 'change'] }],
  username: [{ required: true, message: '请填写 SSH 用户名', trigger: ['blur', 'input'] }],
  password: [{
    validator: (_rule, value: string) => {
      if (!useVault.value && form.auth_type === 'password' && !value && !props.host?.has_password) {
        return new Error('密码认证需要填写密码')
      }
      return true
    },
    trigger: ['blur', 'input'],
  }],
  private_key: [{
    validator: (_rule, value: string) => {
      if (!useVault.value && form.auth_type === 'key' && !value && !props.host?.has_private_key) {
        return new Error('密钥认证需要填写私钥')
      }
      return true
    },
    trigger: ['blur', 'input'],
  }],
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
    formRef.value?.restoreValidation()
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
  formRef.value?.restoreValidation()
}

function onOSTypeChange(value: string) {
  if (form.os_version && !versionsFor(value).includes(form.os_version)) {
    form.os_version = ''
  }
}

async function submit() {
  if (!formRef.value) return
  try {
    await formRef.value.validate()
  } catch {
    return
  }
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
    message.success(isEdit.value ? '主机已更新' : '主机已添加')
    emit('saved', saved)
    emit('update:modelValue', false)
  } catch (error) {
    message.error(apiError(error))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <NModal
    :show="modelValue"
    preset="card"
    size="small"
    :title="title"
    class="host-modal"
    :mask-closable="false"
    @update:show="emit('update:modelValue', $event)"
  >
    <NForm ref="formRef" :model="form" :rules="rules" size="small" label-placement="top" class="host-form" @submit.prevent="submit">
      <div class="form-section-title"><span>01</span> 基本信息</div>
      <div class="form-grid">
        <NFormItem label="主机别名" path="name">
          <NInput v-model:value="form.name" size="small" placeholder="例如：生产 Web 01" maxlength="80" />
        </NFormItem>
        <NFormItem label="分组">
          <NSelect v-model:value="form.group_name" size="small" :options="groupOptions" filterable tag placeholder="选择或输入新分组" />
        </NFormItem>
        <NFormItem label="主机地址" path="host">
          <NInput v-model:value="form.host" size="small" class="mono" placeholder="192.168.1.10 或 example.com" />
        </NFormItem>
        <div class="inline-grid">
          <NFormItem label="端口" path="port">
            <NInputNumber v-model:value="form.port" size="small" :min="1" :max="65535" :show-button="false" class="mono full-width" />
          </NFormItem>
          <NFormItem label="SSH 用户" path="username">
            <NInput v-model:value="form.username" size="small" placeholder="root" />
          </NFormItem>
        </div>
      </div>

      <div class="form-section-title"><span>02</span> 身份验证</div>
      <NFormItem label="凭据来源">
        <div class="full-width">
          <NSelect :value="selectedCredentialId" size="small" :options="credentialOptions" placeholder="选择凭据来源" @update:value="onCredentialChange(Number($event))" />
          <div class="field-hint">可从凭据库选择可复用凭据；删除被引用的凭据前需先解除绑定。</div>
        </div>
      </NFormItem>

      <div v-if="useVault && selectedCredential" class="vault-binding">
        <span class="vault-binding-icon"><NIcon :size="15"><KeyRound /></NIcon></span>
        <div>
          <strong>{{ selectedCredential.name }}</strong>
          <p>{{ selectedCredential.auth_type === 'key' ? 'SSH 私钥凭据' : 'SSH 密码凭据' }} · AES-256-GCM 加密存储</p>
        </div>
      </div>

      <NRadioGroup v-if="!useVault" v-model:value="form.auth_type" size="small" class="auth-switch">
        <NRadioButton value="password"><span class="radio-label"><NIcon :size="13"><LockKeyhole /></NIcon>密码认证</span></NRadioButton>
        <NRadioButton value="key"><span class="radio-label"><NIcon :size="13"><KeyRound /></NIcon>密钥认证</span></NRadioButton>
      </NRadioGroup>

      <NFormItem v-if="!useVault && form.auth_type === 'password'" label="SSH 密码" path="password" class="credential-field">
        <div class="full-width">
          <NInput
            v-model:value="form.password"
            size="small"
            type="password"
            show-password-on="click"
            autocomplete="new-password"
            :placeholder="isEdit && host?.has_password ? '已保存密码，留空表示不修改' : '输入 SSH 登录密码'"
          />
          <div v-if="isEdit && host?.has_password" class="field-hint">数据库中已存有加密密码，留空将保留原凭据。</div>
        </div>
      </NFormItem>

      <template v-else-if="!useVault">
        <NFormItem label="私钥内容" path="private_key" class="credential-field">
          <div class="full-width">
            <NInput
              v-model:value="form.private_key"
              size="small"
              type="textarea"
              :rows="7"
              class="key-textarea"
              spellcheck="false"
              :placeholder="isEdit && host?.has_private_key ? '已保存私钥，留空表示不修改' : '-----BEGIN OPENSSH PRIVATE KEY-----'"
            />
            <div v-if="isEdit && host?.has_private_key" class="field-hint">留空将保留数据库中的加密私钥。</div>
          </div>
        </NFormItem>
        <NFormItem label="私钥口令（可选）">
          <NInput
            v-model:value="form.passphrase"
            size="small"
            type="password"
            show-password-on="click"
            autocomplete="new-password"
            :placeholder="isEdit && host?.has_passphrase ? '已保存口令，留空表示不修改' : '私钥未加密时留空'"
          />
        </NFormItem>
      </template>

      <div class="form-section-title"><span>03</span> 系统标识与备注</div>
      <div class="form-grid">
        <NFormItem label="操作系统">
          <NSelect v-model:value="form.os_name" size="small" :options="osOptions" filterable tag clearable placeholder="连接后自动探测" @update:value="onOSTypeChange" />
        </NFormItem>
        <NFormItem label="系统版本">
          <NSelect v-model:value="form.os_version" size="small" :options="versionOptions" filterable tag clearable placeholder="例如 22.04" />
        </NFormItem>
      </div>
      <NFormItem label="备注">
        <NInput v-model:value="form.remark" size="small" type="textarea" :rows="2" maxlength="500" show-count placeholder="用途、负责人或机房信息（可选）" />
      </NFormItem>
      <div class="security-note">
        <NIcon :size="15"><Monitor /></NIcon>
        <span>密码、私钥与口令均使用 AES-256-GCM 加密后写入 SQLite，任何查询接口都不会返回凭据内容。</span>
      </div>
    </NForm>

    <template #footer>
      <div class="modal-footer">
        <NButton size="small" @click="emit('update:modelValue', false)">取消</NButton>
        <NButton size="small" type="primary" :loading="saving" @click="submit">
          <template v-if="!isEdit" #icon><NIcon><Plus /></NIcon></template>
          {{ isEdit ? '保存修改' : '添加主机' }}
        </NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.host-modal { width: 700px; max-width: calc(100vw - 32px); margin-top: 4vh; }
.host-form { max-height: 65vh; overflow-y: auto; padding-right: 4px; }
.form-section-title { display: flex; align-items: center; gap: 8px; margin: 7px 0 14px; color: var(--ac-text); font-size: 12px; font-weight: 650; }
.form-section-title:not(:first-child) { margin-top: 20px; padding-top: 16px; border-top: 1px dashed var(--ac-border); }
.form-section-title span { color: var(--ac-primary); font-family: var(--font-mono, monospace); font-size: 9px; }
.form-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 0 16px; }
.inline-grid { display: grid; grid-template-columns: .72fr 1fr; gap: 13px; }
.full-width { width: 100%; }
.vault-binding { display: flex; align-items: center; gap: 10px; margin-bottom: 16px; padding: 11px 12px; border-radius: 8px; border: 1px solid var(--ac-border); background: var(--ac-panel-raised); }
.vault-binding-icon { width: 31px; height: 31px; display: inline-flex; align-items: center; justify-content: center; border-radius: 7px; background: var(--ac-panel); color: var(--ac-primary); }
.vault-binding strong { color: var(--ac-text); font-size: 11px; font-weight: 650; }
.vault-binding p { margin: 3px 0 0; color: var(--ac-text-secondary); font-size: 9px; }
.auth-switch { margin-bottom: 17px; }
.radio-label { display: inline-flex; align-items: center; justify-content: center; gap: 5px; min-width: 96px; }
.credential-field { margin-bottom: 15px; }
.key-textarea :deep(textarea) { font-family: var(--font-mono, monospace); font-size: 11px; line-height: 1.65; }
.field-hint { margin-top: 5px; color: var(--ac-text-secondary); font-size: 10.5px; line-height: 1.5; }
.security-note { display: flex; gap: 9px; align-items: flex-start; margin-top: 6px; padding: 11px 13px; border-radius: 8px; border: 1px solid var(--ac-border); background: var(--ac-panel-raised); color: var(--ac-text-secondary); font-size: 10.5px; line-height: 1.6; }
.security-note > .n-icon { margin-top: 2px; color: var(--ac-primary); flex-shrink: 0; }
.modal-footer { display: flex; justify-content: flex-end; gap: 8px; }
.mono { font-family: var(--font-mono, monospace); }
@media (max-width: 620px) { .form-grid, .inline-grid { grid-template-columns: 1fr; gap: 0; } }
</style>
