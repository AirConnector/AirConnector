import { computed, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import { getTerminalTheme, type TerminalThemeName } from '@/utils/terminalThemes'

const STORAGE_KEY = 'airconnector.terminal.prefs'

interface StoredPrefs {
  fontSize: number
  theme: TerminalThemeName
}

function loadPrefs(): StoredPrefs {
  try {
    const parsed = JSON.parse(localStorage.getItem(STORAGE_KEY) || '{}') as Partial<StoredPrefs>
    const size = Number(parsed.fontSize)
    return {
      fontSize: Number.isFinite(size) ? Math.min(22, Math.max(12, size)) : 13,
      theme: ['default-dark', 'one-dark', 'solarized-dark', 'dracula'].includes(String(parsed.theme))
        ? (parsed.theme as TerminalThemeName)
        : 'default-dark',
    }
  } catch {
    return { fontSize: 13, theme: 'default-dark' }
  }
}

export const useTerminalPrefsStore = defineStore('terminalPrefs', () => {
  const saved = loadPrefs()
  const fontSize = ref(saved.fontSize)
  const themeName = ref<TerminalThemeName>(saved.theme)
  const theme = computed(() => getTerminalTheme(themeName.value))

  watch(
    [fontSize, themeName],
    () => {
      localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({ fontSize: fontSize.value, theme: themeName.value }),
      )
    },
    { deep: true },
  )

  function setFontSize(value: number) {
    fontSize.value = Math.min(22, Math.max(12, Math.round(value)))
  }

  return { fontSize, themeName, theme, setFontSize }
})
