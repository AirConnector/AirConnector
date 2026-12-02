import { createDiscreteApi } from 'naive-ui'
import { computed } from 'vue'
import { useTerminalPrefsStore } from '@/stores/terminalPrefs'
import { darkThemeOverrides, lightThemeOverrides } from '@/theme/naiveTheme'

// Discrete API for axios interceptors and Pinia stores that live outside the
// component setup tree. The same theme overrides are applied so notifications
// and dialogs match the current application theme.
export const naive = createDiscreteApi(['message', 'dialog', 'notification', 'loadingBar'], {
  configProviderProps: computed(() => {
    const prefs = useTerminalPrefsStore()
    return { themeOverrides: prefs.darkMode ? darkThemeOverrides : lightThemeOverrides }
  }),
})

export const message = naive.message
export const dialog = naive.dialog
export const notification = naive.notification
