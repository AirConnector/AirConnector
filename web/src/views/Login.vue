<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowRight, Connection, Key, Lock, User } from '@element-plus/icons-vue'
import type { FormInstance, FormRules } from 'element-plus'
import axios from 'axios'
import { useAuthStore } from '@/stores/auth'
import { apiError } from '@/api/client'

const auth = useAuthStore()
const route = useRoute()
const router = useRouter()
const formRef = ref<FormInstance>()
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

const rules: FormRules = {
  username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
  password: [{ required: true, message: '请输入密码', trigger: 'blur' }],
}

async function submit() {
  if (!formRef.value || isLocked.value) return
  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return
  loading.value = true
  errorMessage.value = ''
  const attemptedUsername = form.username.trim()
  try {
    await auth.login(attemptedUsername, form.password)
    window.clearInterval(countdownTimer)
    const raw = route.query.redirect
    // Only same-app paths: first char '/', second char must not be a slash or
    // backslash (both could turn the redirect into a network-path URL).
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
    <section class="visual-panel">
      <div class="ambient ambient-a" />
      <div class="ambient ambient-b" />
      <header class="visual-top">
        <div class="brand">
          <span class="brand-mark"><span>&gt;</span><i /></span>
          <div>
            <strong>Air<span>Connector</span></strong>
            <small>WEBSSH · SFTP · SINGLE BINARY</small>
          </div>
        </div>
        <span class="status-tag"><i /> SYSTEM READY</span>
      </header>

      <div class="visual-copy">
        <div class="kicker"><span>01</span> YOUR TERMINAL, ANYWHERE</div>
        <h1>把 Linux<br /><em>装进浏览器。</em></h1>
        <p>多用户隔离的在线终端与文件管理。一条 SSH 直连链路，不经过任何第三方中转。</p>
      </div>

      <div class="terminal-card">
        <div class="terminal-bar">
          <span class="lights"><i /><i /><i /></span>
          <span class="term-title">AirConnector — ~/session</span>
          <span class="term-secure"><el-icon><Lock /></el-icon> SSH</span>
        </div>
        <div class="terminal-body">
          <div class="term-line dim">AirConnector secure gateway / build 1.0.0</div>
          <div class="term-line"><span class="green">➜</span> <span class="cyan">deploy@prod-web-01</span> <span class="dim">~</span> ssh ubuntu@10.0.1.24</div>
          <div class="term-line dim">Authenticating with encrypted credentials…</div>
          <div class="term-line"><span class="green">✓</span> PTY allocated <span class="dim">·</span> xterm-256color <span class="dim">·</span> 120×36</div>
          <div class="term-line"><span class="green">✓</span> detected <span class="amber">Ubuntu 22.04</span> <span class="dim">— command panel synced</span></div>
          <div class="term-line"><span class="green">➜</span> <span class="cyan">deploy@prod-web-01</span> <span class="dim">~</span> <span class="cursor" /></div>
          <div class="term-glow" />
        </div>
        <div class="terminal-stats">
          <div><span>LATENCY</span><strong>18 <small>ms</small></strong></div>
          <div><span>ENCRYPTION</span><strong>AES-256</strong></div>
          <div><span>TRANSPORT</span><strong>WSS</strong></div>
          <div><span>ASSETS</span><strong>PRIVATE</strong></div>
        </div>
      </div>

      <footer class="visual-foot">
        <span>© 2026 AirConnector</span>
        <span class="mono">BUILT FOR LINUX PEOPLE</span>
      </footer>
    </section>

    <section class="form-panel">
      <div class="form-inner">
        <div class="mobile-brand">
          <span class="brand-mark"><span>&gt;</span><i /></span>
          <strong>Air<span>Connector</span></strong>
        </div>
        <div class="form-heading">
          <span class="eyebrow"><i /> SECURE SIGN IN</span>
          <h2>欢迎回来</h2>
          <p>登录以访问你的私有主机、终端会话与指令库。</p>
        </div>

        <div v-if="isLocked" class="lockout-banner" role="alert" aria-live="polite">
          <span class="lockout-icon"><el-icon><Lock /></el-icon></span>
          <div>
            <strong>登录已暂时冷却</strong>
            <p>
              账号 <b>{{ lockedUsername }}</b> 或当前网络登录尝试过多，请在
              <span class="lockout-time">{{ lockoutCountdown }}</span> 后重试。
            </p>
          </div>
        </div>
        <div v-else-if="errorMessage" class="error-banner" role="alert">{{ errorMessage }}</div>

        <el-form ref="formRef" :model="form" :rules="rules" label-position="top" class="login-form" @submit.prevent="submit">
          <el-form-item label="用户名" prop="username">
            <el-input
              v-model="form.username"
              size="large"
              placeholder="请输入用户名"
              autocomplete="username"
              :prefix-icon="User"
              @keyup.enter="submit"
            />
          </el-form-item>
          <el-form-item label="密码" prop="password">
            <el-input
              v-model="form.password"
              size="large"
              type="password"
              show-password
              placeholder="请输入密码"
              autocomplete="current-password"
              :prefix-icon="Key"
              @keyup.enter="submit"
            />
          </el-form-item>
          <el-button
            class="submit-btn"
            type="primary"
            size="large"
            :loading="loading"
            :disabled="isLocked"
            @click="submit"
          >
            {{ isLocked ? '登录已冷却' : '进入控制台' }}
            <el-icon v-if="!loading && !isLocked" class="arrow"><ArrowRight /></el-icon>
          </el-button>
        </el-form>

        <div class="form-note">
          <el-icon><Connection /></el-icon>
          <span>凭据在本地以 AES-256-GCM 加密存储，仅用于建立直连 SSH 会话。</span>
        </div>
        <div class="security-hint">
          <el-icon><Lock /></el-icon>
          <span>连续失败 3 次，账号登录将冷却 10 分钟</span>
        </div>

        <div class="form-bottom">
          <span>单机部署 · SQLite WAL</span>
          <span class="mono">v1.0.0</span>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
.login-page {
  min-height: 100vh;
  display: grid;
  grid-template-columns: minmax(520px, 1.16fr) minmax(420px, 0.84fr);
  background: #f7f9fc;
}

.visual-panel {
  position: relative;
  min-height: 100vh;
  padding: 34px 50px 28px;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  color: #dcecf5;
  background:
    linear-gradient(rgba(34, 74, 99, 0.12) 1px, transparent 1px),
    linear-gradient(90deg, rgba(34, 74, 99, 0.12) 1px, transparent 1px),
    radial-gradient(circle at 20% 12%, rgba(25, 185, 161, 0.13), transparent 34%),
    radial-gradient(circle at 90% 80%, rgba(50, 97, 160, 0.12), transparent 40%),
    #08131f;
  background-size:
    46px 46px,
    46px 46px,
    auto,
    auto,
    auto;
}

.visual-panel::after {
  content: '';
  position: absolute;
  inset: auto 0 0;
  height: 220px;
  background: linear-gradient(transparent, rgba(8, 19, 31, 0.75));
  pointer-events: none;
}

.ambient {
  position: absolute;
  border-radius: 50%;
  filter: blur(1px);
  pointer-events: none;
}

.ambient-a {
  width: 520px;
  height: 520px;
  top: -270px;
  right: -180px;
  border: 1px solid rgba(25, 185, 161, 0.09);
  box-shadow:
    0 0 0 70px rgba(25, 185, 161, 0.018),
    0 0 0 140px rgba(25, 185, 161, 0.012);
}

.ambient-b {
  width: 280px;
  height: 280px;
  left: -160px;
  bottom: 100px;
  background: rgba(25, 185, 161, 0.04);
  filter: blur(50px);
}

.visual-top {
  position: relative;
  z-index: 2;
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.brand,
.mobile-brand {
  display: flex;
  align-items: center;
  gap: 11px;
}

.brand-mark {
  width: 41px;
  height: 41px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 3px;
  border-radius: 11px;
  border: 1px solid rgba(32, 201, 173, 0.3);
  background: rgba(25, 185, 161, 0.1);
  box-shadow: inset 0 0 16px rgba(25, 185, 161, 0.08);
  font-family: var(--font-mono);
  color: var(--teal-bright);
  font-weight: 700;
  font-size: 17px;
}

.brand-mark i {
  width: 6px;
  height: 14px;
  border-radius: 1px;
  background: #dffcf7;
  animation: blink 1.2s steps(1) infinite;
}

@keyframes blink {
  50% {
    opacity: 0.2;
  }
}

.brand div {
  display: flex;
  flex-direction: column;
  line-height: 1.1;
}

.brand strong,
.mobile-brand strong {
  color: #f4fbff;
  font-size: 19px;
  letter-spacing: -0.035em;
  font-weight: 750;
}

.brand strong span,
.mobile-brand strong span {
  color: var(--teal-bright);
}

.brand small {
  margin-top: 5px;
  color: #5f7b90;
  font-family: var(--font-mono);
  font-size: 7.5px;
  letter-spacing: 0.16em;
}

.status-tag {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 7px 11px;
  border-radius: 99px;
  border: 1px solid rgba(95, 159, 177, 0.15);
  background: rgba(16, 42, 57, 0.42);
  color: #6f8fa1;
  font-family: var(--font-mono);
  font-size: 8px;
  letter-spacing: 0.11em;
}

.status-tag i,
.eyebrow i {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--teal-bright);
  box-shadow: 0 0 0 3px rgba(25, 185, 161, 0.1);
}

.visual-copy {
  position: relative;
  z-index: 2;
  margin-top: clamp(50px, 9vh, 100px);
  max-width: 600px;
}

.kicker {
  display: flex;
  align-items: center;
  gap: 10px;
  color: #618196;
  font-family: var(--font-mono);
  font-size: 8.5px;
  letter-spacing: 0.14em;
}

.kicker span {
  color: var(--teal-bright);
}

.visual-copy h1 {
  margin: 19px 0 18px;
  color: #f2f9fd;
  font-size: clamp(44px, 4.7vw, 69px);
  line-height: 1.02;
  letter-spacing: -0.06em;
  font-weight: 750;
}

.visual-copy h1 em {
  color: var(--teal-bright);
  font-style: normal;
}

.visual-copy > p {
  max-width: 480px;
  margin: 0;
  color: #7793a6;
  font-size: 13px;
  line-height: 1.85;
}

.terminal-card {
  position: relative;
  z-index: 2;
  width: min(620px, 100%);
  margin-top: clamp(30px, 5vh, 58px);
  border: 1px solid rgba(117, 164, 190, 0.14);
  border-radius: 13px;
  background: rgba(7, 19, 30, 0.72);
  box-shadow:
    0 40px 80px rgba(0, 0, 0, 0.3),
    inset 0 1px rgba(255, 255, 255, 0.025);
  backdrop-filter: blur(14px);
  overflow: hidden;
}

.terminal-bar {
  height: 38px;
  display: flex;
  align-items: center;
  padding: 0 14px;
  background: rgba(20, 44, 59, 0.45);
  border-bottom: 1px solid rgba(112, 157, 182, 0.1);
}

.lights {
  display: flex;
  gap: 6px;
}

.lights i {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #2c485a;
}

.lights i:first-child {
  background: #b75b55;
}

.lights i:nth-child(2) {
  background: #b08a43;
}

.lights i:nth-child(3) {
  background: #3d937a;
}

.term-title {
  flex: 1;
  text-align: center;
  color: #577186;
  font-family: var(--font-mono);
  font-size: 8.5px;
}

.term-secure {
  display: flex;
  align-items: center;
  gap: 4px;
  color: #4d796f;
  font-family: var(--font-mono);
  font-size: 8px;
}

.terminal-body {
  position: relative;
  padding: 18px 20px 22px;
  min-height: 176px;
  font-family: var(--font-mono);
  font-size: 10.5px;
  line-height: 2;
  overflow: hidden;
}

.term-line {
  position: relative;
  z-index: 1;
  color: #b7cad7;
  white-space: nowrap;
}

.term-line.dim {
  color: #4c677a;
}

.term-line .green {
  color: #34c8a5;
}

.term-line .cyan {
  color: #4baad6;
}

.term-line .amber {
  color: #e7b55d;
}

.cursor {
  display: inline-block;
  width: 7px;
  height: 12px;
  vertical-align: -2px;
  background: #b9e9e0;
  animation: blink 1.1s steps(1) infinite;
}

.term-glow {
  position: absolute;
  width: 230px;
  height: 230px;
  right: -80px;
  bottom: -160px;
  border-radius: 50%;
  background: rgba(25, 185, 161, 0.12);
  filter: blur(35px);
}

.terminal-stats {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  border-top: 1px solid rgba(112, 157, 182, 0.1);
  background: rgba(12, 30, 42, 0.45);
}

.terminal-stats div {
  padding: 11px 15px;
  border-right: 1px solid rgba(112, 157, 182, 0.08);
}

.terminal-stats div:last-child {
  border-right: 0;
}

.terminal-stats span {
  display: block;
  color: #476376;
  font-family: var(--font-mono);
  font-size: 6.5px;
  letter-spacing: 0.11em;
}

.terminal-stats strong {
  display: block;
  margin-top: 4px;
  color: #a9c2d1;
  font-family: var(--font-mono);
  font-size: 10px;
  font-weight: 500;
}

.terminal-stats small {
  font-size: 7px;
  color: #5c7a8d;
}

.visual-foot {
  position: relative;
  z-index: 2;
  margin-top: auto;
  padding-top: 24px;
  display: flex;
  justify-content: space-between;
  color: #3e586b;
  font-size: 8.5px;
}

.form-panel {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 40px clamp(30px, 6vw, 88px);
  background:
    radial-gradient(circle at 100% 0%, rgba(13, 157, 136, 0.06), transparent 36%),
    #f8fafc;
}

.form-inner {
  width: min(390px, 100%);
}

.mobile-brand {
  display: none;
  margin-bottom: 38px;
}

.mobile-brand strong {
  color: var(--ink);
  font-size: 22px;
}

.mobile-brand .brand-mark {
  width: 38px;
  height: 38px;
  background: #0b1523;
  border-color: #0b1523;
}

.form-heading .eyebrow {
  display: flex;
  align-items: center;
  gap: 7px;
  color: #8a9bad;
  font-family: var(--font-mono);
  font-size: 8px;
  letter-spacing: 0.14em;
}

.form-heading h2 {
  margin: 15px 0 8px;
  font-size: 34px;
  letter-spacing: -0.045em;
  line-height: 1.1;
  font-weight: 750;
}

.form-heading p {
  margin: 0;
  color: #7b8b9e;
  font-size: 12.5px;
  line-height: 1.7;
}

.error-banner {
  margin-top: 24px;
  padding: 10px 13px;
  border: 1px solid #f2d5d7;
  border-radius: 9px;
  background: #fdf3f4;
  color: #b8424b;
  font-size: 12px;
}

.lockout-banner {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  margin-top: 24px;
  padding: 12px 13px;
  border: 1px solid #efd9b8;
  border-radius: 9px;
  background: #fffaf1;
  color: #866432;
}

.lockout-icon {
  width: 27px;
  height: 27px;
  flex: 0 0 27px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 7px;
  background: #faedda;
  color: #b37b21;
  font-size: 13px;
}

.lockout-banner strong {
  display: block;
  font-size: 11.5px;
  font-weight: 650;
  color: #7b5b27;
}

.lockout-banner p {
  margin: 4px 0 0;
  color: #9a7d4f;
  font-size: 10.5px;
  line-height: 1.6;
}

.lockout-banner b {
  color: #6e5326;
  font-weight: 650;
}

.lockout-time {
  display: inline-block;
  min-width: 42px;
  margin: 0 2px;
  padding: 1px 5px;
  border-radius: 4px;
  background: #f5e7d1;
  color: #9b691c;
  font-family: var(--font-mono);
  font-size: 10px;
  font-weight: 650;
  text-align: center;
}

.security-hint {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-top: 10px;
  color: #a0adb9;
  font-size: 9.5px;
}

.security-hint .el-icon {
  font-size: 10px;
  color: #93a4b1;
}

.login-form {
  margin-top: 34px;
}

.login-form :deep(.el-form-item) {
  margin-bottom: 22px;
}

.login-form :deep(.el-form-item__label) {
  padding-bottom: 7px;
  font-size: 11px;
  letter-spacing: 0.02em;
  color: #45566a;
}

.login-form :deep(.el-input__wrapper) {
  min-height: 47px;
  border-radius: 10px;
  background: #fff;
  box-shadow: 0 0 0 1px #dfe7ee inset;
  transition:
    box-shadow 0.16s ease,
    background 0.16s ease;
}

.login-form :deep(.el-input__wrapper.is-focus) {
  box-shadow:
    0 0 0 1px var(--teal) inset,
    0 0 0 4px rgba(13, 157, 136, 0.08);
}

.login-form :deep(.el-input__prefix) {
  color: #91a0b0;
}

.submit-btn {
  width: 100%;
  height: 48px;
  margin-top: 4px;
  border-radius: 10px;
  font-size: 13px;
  letter-spacing: 0.02em;
  background: #0c8776;
}

.submit-btn .arrow {
  margin-left: 7px;
}

.form-note {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-top: 24px;
  padding: 12px 13px;
  border-radius: 9px;
  border: 1px solid #e5ecec;
  background: #f4f8f7;
  color: #74867f;
  font-size: 10.5px;
  line-height: 1.6;
}

.form-note .el-icon {
  margin-top: 2px;
  color: #4d9588;
}

.form-bottom {
  display: flex;
  justify-content: space-between;
  margin-top: 44px;
  padding-top: 18px;
  border-top: 1px solid #e7edf2;
  color: #a0adba;
  font-size: 9px;
}

@media (max-width: 1020px) {
  .login-page {
    grid-template-columns: minmax(430px, 1fr) minmax(380px, 0.8fr);
  }

  .visual-panel {
    padding: 30px 34px 24px;
  }

  .visual-copy h1 {
    font-size: 48px;
  }
}

@media (max-width: 800px) {
  .login-page {
    grid-template-columns: 1fr;
  }

  .visual-panel {
    display: none;
  }

  .form-panel {
    min-height: 100vh;
    padding: 32px 24px;
  }

  .mobile-brand {
    display: flex;
  }
}
</style>
