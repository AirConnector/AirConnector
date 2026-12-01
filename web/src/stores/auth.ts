import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { authApi } from '@/api/auth'
import { getToken, onUnauthorized, setStoredToken, TOKEN_KEY, USER_KEY } from '@/api/client'
import type { AuthUser } from '@/types'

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
  const isAuthenticated = computed(() => Boolean(token.value))
  const isAdmin = computed(() => user.value?.role === 'admin')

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
    return result
  }

  async function fetchMe() {
    if (!token.value) return null
    const me = await authApi.me()
    user.value = me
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

  return { token, user, isAuthenticated, isAdmin, login, fetchMe, logout }
})
