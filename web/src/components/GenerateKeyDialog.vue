<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { NButton, NForm, NFormItem, NIcon, NInput, NModal, NSpace } from 'naive-ui'
import { Copy, KeyRound } from 'lucide-vue-next'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { copyText } from '@/utils/clipboard'
import { message } from '@/utils/naiveApi'
import type { Credential } from '@/types'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; created: [credential: Credential] }>()
const form = reactive({ name: '', passphrase: '' })
const generating = ref(false)
const publicKey = ref('')
const created = ref<Credential | null>(null)
watch(() => props.modelValue, (open) => {
  if (!open) return
  form.name = ''
  form.passphrase = ''
  publicKey.value = ''
  created.value = null
})
async function generate() {
  generating.value = true
  try {
    const result = await credentialsApi.generateKey(form.name.trim(), form.passphrase)
    created.value = result.credential
    publicKey.value = result.public_key
    emit('created', result.credential)
    message.success('Ed25519 密钥已生成并保存到凭据库')
  } catch (error) { message.error(apiError(error)) }
  finally { generating.value = false }
}
async function copyPublicKey() {
  if (await copyText(publicKey.value)) message.success('公钥已复制')
  else message.error('复制失败，请手动选择复制')
}
function close() { emit('update:modelValue', false) }
</script>

<template>
  <NModal :show="modelValue" preset="card" size="small" title="生成 Ed25519 密钥" class="generate-key-modal" @update:show="emit('update:modelValue', $event)">
    <div class="key-hero"><NIcon :size="25" class="key-icon"><KeyRound /></NIcon><div><strong>服务端生成 OpenSSH 密钥对</strong><p>私钥直接使用 AES-256-GCM 加密存入凭据库；公钥可复制后手工追加，也可在主机上使用一键部署。</p></div></div>
    <NForm label-placement="top">
      <NFormItem label="凭据名称"><NInput v-model:value="form.name" :disabled="Boolean(publicKey)" placeholder="留空自动生成名称" maxlength="120" /></NFormItem>
      <NFormItem label="私钥口令（可选）"><NInput v-model:value="form.passphrase" type="password" show-password-on="click" :disabled="Boolean(publicKey)" placeholder="为空表示私钥不加密" /></NFormItem>
    </NForm>
    <div v-if="publicKey" class="public-key-box">
      <div class="public-key-head"><span>PUBLIC KEY</span><NButton size="small" secondary @click="copyPublicKey"><template #icon><NIcon><Copy /></NIcon></template>复制公钥</NButton></div>
      <code class="mono">{{ publicKey }}</code>
    </div>
    <template #footer><NSpace justify="end">
      <NButton v-if="publicKey" size="small" type="primary" @click="close">完成</NButton>
      <template v-else><NButton size="small" @click="close">取消</NButton><NButton size="small" type="primary" :loading="generating" @click="generate">生成并保存</NButton></template>
    </NSpace></template>
  </NModal>
</template>

<style scoped>
.generate-key-modal { width: min(620px, calc(100vw - 32px)); }
.key-hero { display: flex; gap: 12px; align-items: flex-start; margin-bottom: 18px; padding: 13px 14px; border-radius: 10px; border: 1px solid var(--ac-border); background: var(--ac-panel-inset); }
.key-icon { flex-shrink: 0; color: var(--ac-primary); }
.key-hero strong { color: var(--ac-text); font-size: 12px; }
.key-hero p { margin: 4px 0 0; color: var(--ac-text-secondary); font-size: 11px; line-height: 1.6; }
.public-key-box { border-radius: 9px; border: 1px solid var(--ac-border); background: var(--ac-terminal-bg); overflow: hidden; }
.public-key-head { padding: 7px 11px; display: flex; align-items: center; justify-content: space-between; border-bottom: 1px solid var(--ac-border); color: var(--ac-text-secondary); font: 9px var(--font-mono); letter-spacing: .08em; }
.public-key-box code { display: block; padding: 12px; color: var(--ac-success); font-size: 10px; line-height: 1.7; word-break: break-all; }
</style>
