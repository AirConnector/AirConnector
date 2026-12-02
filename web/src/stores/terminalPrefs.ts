import { computed, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import { getTerminalTheme, type TerminalThemeName } from '@/utils/terminalThemes'

const STORAGE_KEY = 'airconnector.terminal.prefs'

interface StoredPrefs {
  fontSize: number
  theme: TerminalThemeName
  darkMode?: boolean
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
      darkMode: parsed.darkMode !== false,
    }
  } catch {
    return { fontSize: 13, theme: 'default-dark', darkMode: true }
  }
}

export const useTerminalPrefsStore = defineStore('terminalPrefs', () => {
  const saved = loadPrefs()
  const fontSize = ref(saved.fontSize)
  const themeName = ref<TerminalThemeName>(saved.theme)
  const darkMode = ref(saved.darkMode !== false)
  const theme = computed(() => getTerminalTheme(themeName.value))

  watch(
    [fontSize, themeName, darkMode],
    () => {
      localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({ fontSize: fontSize.value, theme: themeName.value, darkMode: darkMode.value }),
      )
    },
    { deep: true },
  )

  function setFontSize(value: number) {
    fontSize.value = Math.min(22, Math.max(12, Math.round(value)))
  }

  function setDarkMode(value: boolean) {
    darkMode.value = value
  }

  return { fontSize, themeName, theme, darkMode, setFontSize, setDarkMode }
})
