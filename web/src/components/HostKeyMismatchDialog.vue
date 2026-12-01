<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Lock, WarningFilled } from '@element-plus/icons-vue'
import { hostsApi } from '@/api/hosts'
import { apiError } from '@/api/client'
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
    ElMessage.success('已信任新的 SSH 主机指纹')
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
  <el-dialog
    :model-value="modelValue"
    width="650px"
    append-to-body
    :close-on-click-modal="false"
    class="host-key-dialog"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <template #header>
      <div class="key-warning-head">
        <span class="warning-mark"><el-icon><WarningFilled /></el-icon></span>
        <div>
          <span class="warning-kicker">SECURITY WARNING</span>
          <h3>SSH 主机指纹已变更</h3>
        </div>
      </div>
    </template>

    <div class="warning-intro">
      <el-icon><Lock /></el-icon>
      <p>
        目标主机 <strong>{{ hostName }}</strong> 返回的公钥与首次信任时记录的不一致。
        这可能是系统重装、SSH 服务重配，也可能是中间人攻击。请在确认变更来源后再信任新指纹。
      </p>
    </div>

    <div class="fingerprint-compare">
      <div class="fingerprint-card expected">
        <span>原记录指纹</span>
        <code>{{ expected || '未记录' }}</code>
      </div>
      <div class="compare-arrow">→</div>
      <div class="fingerprint-card actual">
        <span>当前服务器指纹</span>
        <code>{{ actual || '未知' }}</code>
      </div>
    </div>

    <el-alert
      type="error"
      :closable="false"
      show-icon
      title="只有在确认目标服务器确实发生了系统重装或 SSH 主机密钥轮换后，才应信任新指纹。"
    />
    <div v-if="errorMessage" class="trust-error">{{ errorMessage }}</div>

    <template #footer>
      <el-button @click="cancel">取消并断开</el-button>
      <el-button type="danger" :loading="trusting" :disabled="!canTrust" @click="trust">
        信任新指纹并重连
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.key-warning-head {
  display: flex;
  align-items: center;
  gap: 11px;
}

.warning-mark {
  width: 38px;
  height: 38px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 9px;
  background: #fbeceb;
  color: #d3545b;
  font-size: 18px;
}

.warning-kicker {
  display: block;
  color: #b36a6e;
  font-family: var(--font-mono);
  font-size: 7px;
  letter-spacing: 0.1em;
}

.key-warning-head h3 {
  margin: 3px 0 0;
  color: #8e363d;
  font-size: 15px;
  font-weight: 700;
}

.warning-intro {
  display: flex;
  gap: 9px;
  align-items: flex-start;
  padding: 12px;
  margin-bottom: 15px;
  border: 1px solid #f0dddd;
  border-radius: 9px;
  background: #fff9f8;
  color: #7c6464;
}

.warning-intro > .el-icon {
  margin-top: 2px;
  color: #c45b62;
}

.warning-intro p {
  margin: 0;
  font-size: 10px;
  line-height: 1.75;
}

.warning-intro strong {
  color: #743e42;
}

.fingerprint-compare {
  display: grid;
  grid-template-columns: 1fr 22px 1fr;
  gap: 6px;
  align-items: center;
  margin-bottom: 15px;
}

.fingerprint-card {
  min-width: 0;
  padding: 10px 11px;
  border-radius: 8px;
  border: 1px solid #e4eaef;
  background: #f9fbfc;
}

.fingerprint-card.actual {
  border-color: #f0d7d8;
  background: #fffafa;
}

.fingerprint-card span {
  display: block;
  margin-bottom: 5px;
  color: #8d9ba7;
  font-size: 8px;
}

.fingerprint-card code {
  display: block;
  color: #53697b;
  font-family: var(--font-mono);
  font-size: 8.5px;
  line-height: 1.55;
  word-break: break-all;
}

.fingerprint-card.actual code {
  color: #a84e55;
}

.compare-arrow {
  color: #b9a6a7;
  text-align: center;
  font-family: var(--font-mono);
}

.trust-error {
  margin-top: 10px;
  color: #b64047;
  font-size: 9px;
}
</style>
