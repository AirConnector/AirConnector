import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { authApi } from '@/api/auth'
import { getToken, onUnauthorized, setStoredToken, TOKEN_KEY, USER_KEY } from '@/api/client'
import type { AuthMode, AuthUser } from '@/types'

function readStoredUser(): AuthUser | null {
  try {
    const raw = localStorage.getItem(USER_KEY)
    return raw ? (JSON.parse(raw) as AuthUser) : null
  } catch {
    return null
  }
}

export const useAuthStore = defineStore('auth', () => {
  const token = ref(getToken())
  const user = ref<AuthUser | null>(readStoredUser())
  // Defaults to multi so the very first render never hides admin entry points
  // before /auth/me answers; single-user deployments flip it immediately.
  const authMode = ref<AuthMode>((localStorage.getItem('airconnector.authmode') as AuthMode) || 'multi')
  const isAuthenticated = computed(() => Boolean(token.value))
  const isAdmin = computed(() => user.value?.role === 'admin')
  const isSingleUser = computed(() => authMode.value === 'single')

  async function refreshMode() {
    const mode = await authApi.mode()
    authMode.value = mode
    localStorage.setItem('airconnector.authmode', mode)
    return mode
  }

  function persist() {
    setStoredToken(token.value)
    if (user.value) localStorage.setItem(USER_KEY, JSON.stringify(user.value))
    else localStorage.removeItem(USER_KEY)
  }

  async function login(username: string, password: string) {
    const result = await authApi.login(username, password)
    token.value = result.token
    user.value = result.user
    persist()
    void refreshMode().catch(() => {})
    return result
  }

  async function fetchMe() {
    if (!token.value) return null
    const me = await authApi.me()
    user.value = me
    if (me.auth_mode) {
      authMode.value = me.auth_mode
      localStorage.setItem('airconnector.authmode', me.auth_mode)
    }
    persist()
    return me
  }

  function logout() {
    token.value = ''
    user.value = null
    localStorage.removeItem(TOKEN_KEY)
    localStorage.removeItem(USER_KEY)
  }

  // Keep in-memory state in sync when the axios layer sees a 401 anywhere.
  onUnauthorized(() => {
    token.value = ''
    user.value = null
  })

  return { token, user, isAuthenticated, isAdmin, isSingleUser, authMode, login, fetchMe, refreshMode, logout }
})
