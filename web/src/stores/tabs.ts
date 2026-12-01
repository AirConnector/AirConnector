import { computed, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import type { Host, SessionBackendMode, TerminalLinkState } from '@/types'

export type SessionMode = 'terminal' | 'sftp'

export interface WorkspaceTab {
  key: string
  host: Host
  mode: SessionMode
  osName: string
  osVersion: string
  prettyName: string
  sessionId?: string
  lastOffset?: string
  sessionMode?: SessionBackendMode
  tmuxName?: string
  attachTmux?: string
  connectionState?: TerminalLinkState
}

const STORAGE_KEY = 'airconnector.tabs.v1'

interface PersistedState {
  tabs: WorkspaceTab[]
  activeKey: string
}

function restore(): PersistedState {
  try {
    const raw = sessionStorage.getItem(STORAGE_KEY)
    if (!raw) return { tabs: [], activeKey: '' }
    const parsed = JSON.parse(raw) as PersistedState
    if (!Array.isArray(parsed.tabs)) return { tabs: [], activeKey: '' }
    const tabs = parsed.tabs.filter((tab) => tab?.host?.id && tab?.key)
    const activeKey = tabs.some((tab) => tab.key === parsed.activeKey) ? parsed.activeKey : tabs[0]?.key || ''
    return { tabs, activeKey }
  } catch {
    return { tabs: [], activeKey: '' }
  }
}

export const useTabsStore = defineStore('tabs', () => {
  const saved = restore()
  const tabs = ref<WorkspaceTab[]>(saved.tabs)
  const activeKey = ref(saved.activeKey)
  const activeTab = computed(() => tabs.value.find((tab) => tab.key === activeKey.value) || null)

  function persist() {
    try {
      sessionStorage.setItem(STORAGE_KEY, JSON.stringify({ tabs: tabs.value, activeKey: activeKey.value }))
    } catch {
      // Session storage is a convenience; terminal tabs still work in memory.
    }
  }

  watch([tabs, activeKey], persist, { deep: true })

  function open(host: Host, mode: SessionMode = 'terminal', attachTmux = '') {
    const key = `host-${host.id}`
    const existing = tabs.value.find((tab) => tab.key === key)
    if (existing) {
      existing.host = host
      if (attachTmux && !existing.sessionId) existing.attachTmux = attachTmux
      if (!existing.osName && host.os_name) {
        existing.osName = host.os_name
        existing.osVersion = host.os_version
      }
      activeKey.value = key
      return existing
    }
    const tab: WorkspaceTab = {
      key,
      host,
      mode,
      osName: host.os_name || '',
      osVersion: host.os_version || '',
      prettyName: '',
      sessionId: '',
      lastOffset: '0',
      attachTmux,
      connectionState: 'connecting',
    }
    tabs.value.push(tab)
    activeKey.value = key
    return tab
  }

  function close(key: string) {
    const index = tabs.value.findIndex((tab) => tab.key === key)
    if (index === -1) return
    tabs.value.splice(index, 1)
    if (activeKey.value === key) {
      const next = tabs.value[index] || tabs.value[index - 1] || null
      activeKey.value = next?.key || ''
    }
  }

  function closeOthers(key: string) {
    tabs.value = tabs.value.filter((tab) => tab.key === key)
    activeKey.value = tabs.value[0]?.key || ''
  }

  function setActive(key: string) {
    if (tabs.value.some((tab) => tab.key === key)) activeKey.value = key
  }

  function setMode(key: string, mode: SessionMode) {
    const tab = tabs.value.find((item) => item.key === key)
    if (tab) tab.mode = mode
  }

  function updateOS(key: string, name: string, version: string, prettyName = '') {
    const tab = tabs.value.find((item) => item.key === key)
    if (!tab) return
    tab.osName = name
    tab.osVersion = version
    if (prettyName) tab.prettyName = prettyName
  }

  function updateHost(key: string, host: Host) {
    const tab = tabs.value.find((item) => item.key === key)
    if (tab) tab.host = host
  }

  function setSession(key: string, sessionId: string) {
    const tab = tabs.value.find((item) => item.key === key)
    if (tab) tab.sessionId = sessionId
  }

  function setSessionOffset(key: string, offset: string) {
    const tab = tabs.value.find((item) => item.key === key)
    if (tab) tab.lastOffset = offset
  }

  function setSessionMeta(key: string, mode: SessionBackendMode, tmuxName: string) {
    const tab = tabs.value.find((item) => item.key === key)
    if (!tab) return
    tab.sessionMode = mode
    tab.tmuxName = tmuxName
  }

  function setConnectionState(key: string, state: TerminalLinkState) {
    const tab = tabs.value.find((item) => item.key === key)
    if (tab && tab.connectionState !== state) tab.connectionState = state
  }

  return {
    tabs,
    activeKey,
    activeTab,
    open,
    close,
    closeOthers,
    setActive,
    setMode,
    updateOS,
    updateHost,
    setSession,
    setSessionOffset,
    setSessionMeta,
    setConnectionState,
  }
})
