<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NAlert, NButton, NForm, NFormItem, NIcon, NInput } from 'naive-ui'
import { KeyRound, LockKeyhole, LogIn, UserRound } from 'lucide-vue-next'
import axios from 'axios'
import { useAuthStore } from '@/stores/auth'
import { apiError } from '@/api/client'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const loading = ref(false)
const errorMessage = ref('')
const form = reactive({ username: '', password: '' })
const lockedUsername = ref('')
const lockRemaining = ref(0)
let lockDeadline = 0
let countdownTimer: number | undefined

interface LoginLockResponse {
  error?: string
  retry_after_seconds?: number
}

const isLocked = computed(
  () => lockRemaining.value > 0 && form.username.trim() === lockedUsername.value,
)
const lockoutCountdown = computed(() => {
  const minutes = Math.floor(lockRemaining.value / 60)
  const seconds = lockRemaining.value % 60
  return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
})

function startLockout(seconds: number) {
  window.clearInterval(countdownTimer)
  lockDeadline = Date.now() + seconds * 1000
  lockRemaining.value = seconds
  countdownTimer = window.setInterval(() => {
    const remaining = Math.max(0, Math.ceil((lockDeadline - Date.now()) / 1000))
    lockRemaining.value = remaining
    if (remaining <= 0) {
      window.clearInterval(countdownTimer)
      countdownTimer = undefined
      lockedUsername.value = ''
      errorMessage.value = ''
    }
  }, 250)
}

async function submit() {
  if (isLocked.value || loading.value) return
  if (!form.username.trim() || !form.password) {
    errorMessage.value = '请输入用户名和密码'
    return
  }
  loading.value = true
  errorMessage.value = ''
  const attemptedUsername = form.username.trim()
  try {
    await auth.login(attemptedUsername, form.password)
    window.clearInterval(countdownTimer)
    const raw = route.query.redirect
    const target = typeof raw === 'string' && /^\/[^/\\]/.test(raw) ? raw : '/hosts'
    await router.replace(target)
  } catch (error) {
    const response = axios.isAxiosError<LoginLockResponse>(error) ? error.response : undefined
    if (response?.status === 429) {
      const seconds = Math.max(1, Number(response.data?.retry_after_seconds) || 600)
      lockedUsername.value = attemptedUsername
      form.password = ''
      errorMessage.value = ''
      startLockout(seconds)
    } else {
      errorMessage.value = apiError(error)
    }
  } finally {
    loading.value = false
  }
}

onBeforeUnmount(() => {
  window.clearInterval(countdownTimer)
})
</script>

<template>
  <div class="login-page">
    <div class="login-card">
      <div class="login-brand">
        <div class="brand-logo" aria-hidden="true"><span>&gt;</span><i /></div>
        <h1>Air<span>Connector</span></h1>
        <p>私有主机 · 在线终端 · 文件管理</p>
      </div>

      <NAlert v-if="isLocked" type="warning" :bordered="false" class="login-alert">
        登录已暂时冷却，请在 <strong class="mono">{{ lockoutCountdown }}</strong> 后重试。
      </NAlert>
      <NAlert v-else-if="errorMessage" type="error" :bordered="false" class="login-alert">
        {{ errorMessage }}
      </NAlert>

      <NForm :show-label="false" size="large" @submit.prevent="submit">
        <NFormItem :show-feedback="false">
          <NInput
            v-model:value="form.username"
            placeholder="用户名"
            autocomplete="username"
            :input-props="{ 'aria-label': '用户名' }"
            @keyup.enter="submit"
          >
            <template #prefix><NIcon :size="16"><UserRound /></NIcon></template>
          </NInput>
        </NFormItem>
        <NFormItem :show-feedback="false">
          <NInput
            v-model:value="form.password"
            type="password"
            show-password-on="click"
            placeholder="密码"
            autocomplete="current-password"
            :input-props="{ 'aria-label': '密码' }"
            @keyup.enter="submit"
          >
            <template #prefix><NIcon :size="16"><KeyRound /></NIcon></template>
          </NInput>
        </NFormItem>
        <NButton type="primary" block size="large" :loading="loading" :disabled="isLocked" @click="submit">
          <template #icon><NIcon><LogIn /></NIcon></template>
          {{ isLocked ? '登录已冷却' : '进入工作台' }}
        </NButton>
      </NForm>

      <div class="login-security">
        <LockKeyhole :size="13" />
        凭据以 AES-256-GCM 本地加密存储，连续失败 3 次冷却 10 分钟。
      </div>
    </div>
  </div>
</template>

<style scoped>
.login-page {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 24px;
  background:
    radial-gradient(ellipse at 50% -20%, var(--ac-panel-raised), transparent 65%),
    var(--ac-canvas);
}
.login-card {
  width: min(100%, 380px);
  padding: 36px 30px 24px;
  border: 1px solid var(--ac-border);
  border-radius: 10px;
  background: var(--ac-panel);
  box-shadow: 0 20px 70px rgba(0, 0, 0, .18);
}
.login-brand { text-align: center; margin-bottom: 28px; }
.brand-logo {
  width: 56px;
  height: 56px;
  margin: 0 auto 16px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  border-radius: 12px;
  background: var(--ac-panel-raised);
  border: 1px solid var(--ac-border);
  color: var(--ac-primary);
  font: 700 32px var(--font-mono, monospace);
}
.brand-logo i {
  width: 5px;
  height: 24px;
  background: var(--ac-accent);
  animation: blink 1.3s steps(1) infinite;
}
@keyframes blink { 50% { opacity: 0; } }
h1 { margin: 0; font-size: 25px; font-weight: 650; letter-spacing: -.6px; }
h1 span { color: var(--ac-primary); }
.login-brand p { margin: 8px 0 0; color: var(--ac-text-secondary); font-size: 12px; }
.login-alert { margin-bottom: 18px; }
.login-security {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  margin-top: 22px;
  color: var(--ac-text-muted);
  font-size: 10px;
  line-height: 1.6;
}
.login-security svg { flex-shrink: 0; margin-top: 2px; }
.mono { font-family: var(--font-mono, monospace); font-variant-numeric: tabular-nums; }
</style>
