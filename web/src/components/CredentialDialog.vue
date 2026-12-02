<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { NButton, NForm, NFormItem, NIcon, NInput, NModal, NRadioButton, NRadioGroup, NSpace, type FormInst, type FormRules } from 'naive-ui'
import { KeyRound, LockKeyhole } from 'lucide-vue-next'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { message } from '@/utils/naiveApi'
import type { Credential, CredentialPayload } from '@/types'

const props = defineProps<{ modelValue: boolean; credential: Credential | null }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; saved: [] }>()
const formRef = ref<FormInst | null>(null)
const saving = ref(false)
const form = reactive<CredentialPayload>({ name: '', auth_type: 'password', password: '', private_key: '', passphrase: '' })
const isEdit = computed(() => Boolean(props.credential))
const rules: FormRules = {
  name: [{ required: true, message: '请填写凭据名称', trigger: 'blur' }],
  password: [{
    validator: (_rule, value: string) => !(form.auth_type === 'password' && !value && !props.credential?.has_password) || new Error('请输入密码'),
    trigger: 'blur',
  }],
  private_key: [{
    validator: (_rule, value: string) => !(form.auth_type === 'key' && !value && !props.credential?.has_private_key) || new Error('请输入私钥'),
    trigger: 'blur',
  }],
}
watch(() => props.modelValue, (open) => {
  if (!open) return
  form.name = props.credential?.name || ''
  form.auth_type = props.credential?.auth_type || 'password'
  form.password = ''
  form.private_key = ''
  form.passphrase = ''
  void nextTick(() => formRef.value?.restoreValidation())
})
async function submit() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().then(() => true).catch(() => false)
  if (!valid) return
  saving.value = true
  try {
    const payload = { ...form, name: form.name.trim() }
    if (props.credential) await credentialsApi.update(props.credential.id, payload)
    else await credentialsApi.create(payload)
    message.success(isEdit.value ? '凭据已更新' : '凭据已创建')
    emit('saved')
    emit('update:modelValue', false)
  } catch (error) { message.error(apiError(error)) }
  finally { saving.value = false }
}
</script>

<template>
  <NModal :show="modelValue" preset="card" size="small" :title="isEdit ? '编辑凭据' : '新建凭据'" class="credential-modal" @update:show="emit('update:modelValue', $event)">
    <NForm ref="formRef" :model="form" :rules="rules" label-placement="top">
      <NFormItem label="凭据名称" path="name"><NInput v-model:value="form.name" placeholder="例如：生产环境通用密钥" maxlength="120" /></NFormItem>
      <NFormItem label="认证方式">
        <NRadioGroup v-model:value="form.auth_type" size="small">
          <NRadioButton value="password"><NIcon><LockKeyhole /></NIcon> 密码</NRadioButton>
          <NRadioButton value="key"><NIcon><KeyRound /></NIcon> 私钥</NRadioButton>
        </NRadioGroup>
      </NFormItem>
      <NFormItem v-if="form.auth_type === 'password'" label="密码" path="password">
        <NInput v-model:value="form.password" type="password" show-password-on="click" autocomplete="new-password" :placeholder="isEdit && credential?.has_password ? '留空保留原密码' : '输入登录密码'" />
      </NFormItem>
      <template v-else>
        <NFormItem label="私钥内容" path="private_key">
          <NInput v-model:value="form.private_key" type="textarea" :rows="7" class="mono" :placeholder="isEdit && credential?.has_private_key ? '留空保留原私钥' : '-----BEGIN OPENSSH PRIVATE KEY-----'" />
        </NFormItem>
        <NFormItem label="私钥口令（可选）">
          <NInput v-model:value="form.passphrase" type="password" show-password-on="click" autocomplete="new-password" :placeholder="isEdit && credential?.has_passphrase ? '留空保留原口令' : '私钥未加密时留空'" />
        </NFormItem>
      </template>
      <div class="vault-hint">凭据库中的密码、私钥和口令均使用 AES-256-GCM 加密存储，可绑定到多台主机。</div>
    </NForm>
    <template #footer><NSpace justify="end"><NButton size="small" @click="emit('update:modelValue', false)">取消</NButton><NButton size="small" type="primary" :loading="saving" @click="submit">{{ isEdit ? '保存修改' : '创建凭据' }}</NButton></NSpace></template>
  </NModal>
</template>

<style scoped>
.credential-modal { width: min(600px, calc(100vw - 32px)); }
.vault-hint { padding: 10px 12px; border-radius: 8px; background: var(--ac-panel-inset); border: 1px solid var(--ac-border); color: var(--ac-text-secondary); font-size: 11px; line-height: 1.6; }
</style>
