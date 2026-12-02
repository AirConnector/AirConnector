<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { NAlert, NButton, NIcon, NModal, NSpace } from 'naive-ui'
import { LockKeyhole, TriangleAlert } from 'lucide-vue-next'
import { hostsApi } from '@/api/hosts'
import { apiError } from '@/api/client'
import { message } from '@/utils/naiveApi'
import type { Host } from '@/types'

const props = defineProps<{
  modelValue: boolean
  hostId: number
  hostName: string
  expected: string
  actual: string
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  trusted: [host: Host]
}>()

const trusting = ref(false)
const errorMessage = ref('')
const canTrust = computed(() => Boolean(props.actual) && props.actual !== props.expected)

watch(
  () => props.modelValue,
  (open) => {
    if (open) errorMessage.value = ''
  },
)

async function trust() {
  if (!canTrust.value) return
  trusting.value = true
  errorMessage.value = ''
  try {
    const result = await hostsApi.trustHostKey(props.hostId, props.actual)
    message.success('已信任新的 SSH 主机指纹')
    emit('trusted', result.host)
    emit('update:modelValue', false)
  } catch (error) {
    errorMessage.value = apiError(error)
  } finally {
    trusting.value = false
  }
}

function cancel() {
  emit('update:modelValue', false)
}
</script>

<template>
  <NModal
    :show="modelValue"
    preset="card"
    size="small"
    class="host-key-modal"
    :mask-closable="false"
    @update:show="emit('update:modelValue', $event)"
  >
    <template #header>
      <div class="key-warning-head">
        <span class="warning-mark"><NIcon :size="19"><TriangleAlert /></NIcon></span>
        <div><span class="warning-kicker">SECURITY WARNING</span><h3>SSH 主机指纹已变更</h3></div>
      </div>
    </template>

    <div class="warning-intro">
      <NIcon :size="16"><LockKeyhole /></NIcon>
      <p>
        目标主机 <strong>{{ hostName }}</strong> 返回的公钥与首次信任时记录的不一致。
        这可能是系统重装、SSH 服务重配，也可能是中间人攻击。请在确认变更来源后再信任新指纹。
      </p>
    </div>

    <div class="fingerprint-compare">
      <div class="fingerprint-card expected"><span>原记录指纹</span><code class="mono">{{ expected || '未记录' }}</code></div>
      <div class="compare-arrow">→</div>
      <div class="fingerprint-card actual"><span>当前服务器指纹</span><code class="mono">{{ actual || '未知' }}</code></div>
    </div>

    <NAlert type="error" :show-icon="true" :bordered="false">只有在确认目标服务器确实发生了系统重装或 SSH 主机密钥轮换后，才应信任新指纹。</NAlert>
    <div v-if="errorMessage" class="trust-error">{{ errorMessage }}</div>

    <template #footer>
      <NSpace justify="end" :size="8">
        <NButton size="small" @click="cancel">取消并断开</NButton>
        <NButton size="small" type="error" :loading="trusting" :disabled="!canTrust" @click="trust">信任新指纹并重连</NButton>
      </NSpace>
    </template>
  </NModal>
</template>

<style scoped>
.host-key-modal { width: 650px; max-width: calc(100vw - 32px); }
.key-warning-head { display: flex; align-items: center; gap: 11px; }
.warning-mark { width: 38px; height: 38px; display: inline-flex; align-items: center; justify-content: center; border-radius: 9px; background: var(--ac-panel-raised); color: var(--ac-error); }
.warning-kicker { display: block; color: var(--ac-error); font-family: var(--font-mono, monospace); font-size: 7px; letter-spacing: .1em; }
.key-warning-head h3 { margin: 3px 0 0; color: var(--ac-text); font-size: 15px; font-weight: 700; }
.warning-intro { display: flex; gap: 9px; align-items: flex-start; padding: 12px; margin-bottom: 15px; border: 1px solid var(--ac-border); border-radius: 8px; background: var(--ac-panel-raised); color: var(--ac-text-secondary); }
.warning-intro > .n-icon { margin-top: 2px; color: var(--ac-error); flex-shrink: 0; }
.warning-intro p { margin: 0; font-size: 10px; line-height: 1.75; }
.warning-intro strong { color: var(--ac-text); }
.fingerprint-compare { display: grid; grid-template-columns: 1fr 22px 1fr; gap: 6px; align-items: center; margin-bottom: 15px; }
.fingerprint-card { min-width: 0; padding: 10px 11px; border-radius: 8px; border: 1px solid var(--ac-border); background: var(--ac-panel-raised); }
.fingerprint-card.actual { border-color: var(--ac-error); }
.fingerprint-card span { display: block; margin-bottom: 5px; color: var(--ac-text-secondary); font-size: 8px; }
.fingerprint-card code { display: block; color: var(--ac-text); font-size: 8.5px; line-height: 1.55; word-break: break-all; }
.fingerprint-card.actual code { color: var(--ac-error); }
.compare-arrow { color: var(--ac-text-muted); text-align: center; font-family: var(--font-mono, monospace); }
.trust-error { margin-top: 10px; color: var(--ac-error); font-size: 9px; }
.mono { font-family: var(--font-mono, monospace); }
@media (max-width: 560px) { .fingerprint-compare { grid-template-columns: 1fr; } .compare-arrow { transform: rotate(90deg); } }
</style>
