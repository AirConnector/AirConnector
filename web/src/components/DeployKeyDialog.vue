<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { NAlert, NButton, NForm, NFormItem, NIcon, NInput, NModal, NSelect, NSpace, NSwitch } from 'naive-ui'
import { Copy, KeyRound, WandSparkles } from 'lucide-vue-next'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { copyText } from '@/utils/clipboard'
import { message } from '@/utils/naiveApi'
import type { Credential, Host } from '@/types'

const props = defineProps<{
  modelValue: boolean
  host: Host | null
  credentials: Credential[]
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  deployed: []
}>()

const saving = ref(false)
const publicKey = ref('')
const form = reactive({
  mode: 'existing' as 'existing' | 'generate',
  credentialId: 0,
  credentialName: '',
  switchHost: true,
})
const keyCredentials = computed(() => props.credentials.filter((item) => item.auth_type === 'key'))
const keyOptions = computed(() => keyCredentials.value.map((item) => ({ label: item.name, value: item.id })))
const canDeploy = computed(() => props.host?.auth_type === 'password')

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    publicKey.value = ''
    form.mode = keyCredentials.value.length ? 'existing' : 'generate'
    form.credentialId = keyCredentials.value[0]?.id || 0
    form.credentialName = props.host ? `${props.host.name}-ed25519` : ''
    form.switchHost = true
  },
)

async function deploy() {
  if (!props.host) return
  saving.value = true
  publicKey.value = ''
  try {
    const result = await credentialsApi.deployKey(props.host.id, {
      credential_id: form.mode === 'existing' ? form.credentialId : null,
      credential_name: form.credentialName.trim() || undefined,
      switch_host: form.switchHost,
    })
    publicKey.value = result.public_key
    message.success(result.message)
    emit('deployed')
  } catch (error) {
    message.error(apiError(error))
  } finally {
    saving.value = false
  }
}

async function copyKey() {
  if (await copyText(publicKey.value)) message.success('公钥已复制')
  else message.error('复制失败')
}
</script>

<template>
  <NModal
    :show="modelValue"
    preset="card"
    size="small"
    title="一键部署 SSH 公钥"
    class="deploy-modal"
    @update:show="emit('update:modelValue', $event)"
  >
    <div class="deploy-host">
      <span class="host-key"><NIcon :size="15"><KeyRound /></NIcon></span>
      <div>
        <strong>{{ host?.name }}</strong>
        <p>使用当前密码凭据连接目标主机，将公钥追加到 ~/.ssh/authorized_keys，并验证密钥登录。</p>
      </div>
    </div>

    <NAlert v-if="!canDeploy" type="warning" :show-icon="true" :bordered="false">该主机当前不是密码认证，无法执行一键部署</NAlert>

    <NForm v-else size="small" label-placement="top">
      <NFormItem label="目标密钥凭据">
        <div class="mode-options">
          <label :class="{ active: form.mode === 'existing', disabled: !keyCredentials.length }">
            <input v-model="form.mode" type="radio" value="existing" :disabled="!keyCredentials.length" />
            <span>使用凭据库已有密钥</span>
          </label>
          <label :class="{ active: form.mode === 'generate' }">
            <input v-model="form.mode" type="radio" value="generate" />
            <span><NIcon :size="13"><WandSparkles /></NIcon>自动生成 Ed25519</span>
          </label>
        </div>
      </NFormItem>

      <NFormItem v-if="form.mode === 'existing'" label="选择密钥">
        <NSelect v-model:value="form.credentialId" size="small" :options="keyOptions" placeholder="选择密钥凭据" />
      </NFormItem>
      <NFormItem v-else label="新凭据名称">
        <NInput v-model:value="form.credentialName" size="small" placeholder="自动生成名称" maxlength="120" />
      </NFormItem>

      <label class="switch-host"><NSwitch v-model:value="form.switchHost" size="small" /><span>部署并验证成功后，将主机认证方式切换为该密钥</span></label>
    </NForm>

    <div v-if="publicKey" class="deployed-key">
      <div class="deployed-head">
        <span>PUBLIC KEY</span>
        <NButton size="small" quaternary @click="copyKey"><template #icon><NIcon><Copy /></NIcon></template>复制</NButton>
      </div>
      <code class="mono">{{ publicKey }}</code>
    </div>

    <template #footer>
      <NSpace justify="end" :size="8">
        <NButton size="small" @click="emit('update:modelValue', false)">关闭</NButton>
        <NButton v-if="canDeploy && !publicKey" size="small" type="primary" :loading="saving" @click="deploy">部署公钥</NButton>
      </NSpace>
    </template>
  </NModal>
</template>

<style scoped>
.deploy-modal { width: 600px; max-width: calc(100vw - 32px); }
.deploy-host { display: flex; gap: 10px; align-items: flex-start; margin-bottom: 16px; padding: 12px; border-radius: 8px; border: 1px solid var(--ac-border); background: var(--ac-panel-raised); }
.host-key { width: 31px; height: 31px; flex: 0 0 31px; display: inline-flex; align-items: center; justify-content: center; border-radius: 7px; background: var(--ac-panel); color: var(--ac-primary); }
.deploy-host strong { color: var(--ac-text); font-size: 11px; font-weight: 650; }
.deploy-host p { margin: 4px 0 0; color: var(--ac-text-secondary); font-size: 9px; line-height: 1.6; }
.mode-options { display: flex; gap: 8px; width: 100%; }
.mode-options label { flex: 1; display: flex; align-items: center; gap: 6px; padding: 8px 9px; border: 1px solid var(--ac-border); border-radius: 7px; color: var(--ac-text-secondary); font-size: 9.5px; cursor: pointer; }
.mode-options label.active { border-color: var(--ac-primary); background: var(--ac-panel-raised); color: var(--ac-primary); }
.mode-options label.disabled { opacity: .5; cursor: not-allowed; }
.mode-options label > span { display: inline-flex; align-items: center; gap: 4px; }
.mode-options input { accent-color: var(--ac-primary); }
.switch-host { display: flex; align-items: center; gap: 9px; color: var(--ac-text-secondary); font-size: 10px; cursor: pointer; }
.deployed-key { margin-top: 14px; border-radius: 8px; border: 1px solid var(--ac-border); background: var(--ac-canvas); overflow: hidden; }
.deployed-head { min-height: 32px; padding: 0 8px 0 10px; display: flex; align-items: center; justify-content: space-between; border-bottom: 1px solid var(--ac-border); color: var(--ac-text-secondary); font-family: var(--font-mono, monospace); font-size: 8px; }
.deployed-key code { display: block; padding: 10px; color: var(--ac-success); font-size: 9px; line-height: 1.7; word-break: break-all; }
.mono { font-family: var(--font-mono, monospace); }
@media (max-width: 520px) { .mode-options { flex-direction: column; } }
</style>
