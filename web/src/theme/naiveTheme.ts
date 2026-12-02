import { computed } from 'vue'
import type { GlobalThemeOverrides } from 'naive-ui'
import { useTerminalPrefsStore } from '@/stores/terminalPrefs'

// AirConnector brand palette (matches the logo). Dynamic CSS variables below
// keep both Naive UI and the custom terminal/SFTP panes on the same tokens.
const brand = {
  primary: '#4FA8E8',
  accent: '#F27435',
  success: '#34D399',
  warning: '#FBBF24',
  error: '#F87171',
}

export const darkThemeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: brand.primary,
    primaryColorHover: '#6AB8EE',
    primaryColorPressed: '#3B8EC9',
    primaryColorSuppl: brand.primary,
    warningColor: brand.accent,
    warningColorHover: '#F58A54',
    warningColorPressed: '#D96124',
    successColor: brand.success,
    errorColor: brand.error,
    infoColor: brand.primary,
    bodyColor: '#0F1722',
    cardColor: '#162231',
    modalColor: '#162231',
    popoverColor: '#1B2A3D',
    tableColor: '#162231',
    inputColor: '#111B27',
    borderColor: '#26384E',
    dividerColor: '#26384E',
    borderRadius: '6px',
    borderRadiusSmall: '4px',
    fontFamily: 'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
    fontFamilyMono: '"JetBrains Mono", "Fira Code", Menlo, Monaco, Consolas, monospace',
    fontSize: '13px',
  },
  DataTable: {
    thColor: '#131E2C',
    tdColorHover: '#1B2A3D',
    borderColor: '#223247',
  },
  Tabs: {
    tabColor: '#131E2C',
    tabColorSegment: '#162231',
  },
}

export const lightThemeOverrides: GlobalThemeOverrides = {
  common: {
    primaryColor: brand.primary,
    primaryColorHover: '#3B8EC9',
    primaryColorPressed: '#2D78AE',
    primaryColorSuppl: brand.primary,
    warningColor: brand.accent,
    warningColorHover: '#F58A54',
    warningColorPressed: '#D96124',
    successColor: '#10B981',
    errorColor: '#EF4444',
    bodyColor: '#F3F6FA',
    cardColor: '#FFFFFF',
    modalColor: '#FFFFFF',
    popoverColor: '#FFFFFF',
    tableColor: '#FFFFFF',
    inputColor: '#F8FAFC',
    borderColor: '#D7E1EC',
    dividerColor: '#D7E1EC',
    borderRadius: '6px',
    borderRadiusSmall: '4px',
    fontFamily: darkThemeOverrides.common?.fontFamily,
    fontFamilyMono: darkThemeOverrides.common?.fontFamilyMono,
    fontSize: '13px',
  },
  DataTable: {
    thColor: '#EDF2F7',
    tdColorHover: '#EDF4FA',
    borderColor: '#D7E1EC',
  },
}

// Shared CSS custom properties for hand-built surfaces (terminal, SFTP,
// status bars). These are derived from the brand palette, never hardcoded in
// individual components.
export function applyBrandVariables(dark: boolean, root: HTMLElement = document.documentElement) {
  const vars = dark
    ? {
        '--ac-canvas': '#0F1722',
        '--ac-panel': '#162231',
        '--ac-panel-raised': '#1B2A3D',
        '--ac-panel-inset': '#111B27',
        '--ac-border': '#26384E',
        '--ac-border-soft': '#223247',
        '--ac-text': '#DCE7F2',
        '--ac-text-secondary': '#91A5BA',
        '--ac-text-muted': '#647B91',
        '--ac-hover': '#1B2A3D',
        '--ac-terminal-bg': '#0A1420',
        '--ac-editor-bg': '#0D1926',
      }
    : {
        '--ac-canvas': '#F3F6FA',
        '--ac-panel': '#FFFFFF',
        '--ac-panel-raised': '#EDF4FA',
        '--ac-panel-inset': '#F8FAFC',
        '--ac-border': '#D7E1EC',
        '--ac-border-soft': '#E4EBF3',
        '--ac-text': '#203247',
        '--ac-text-secondary': '#526A80',
        '--ac-text-muted': '#8296A8',
        '--ac-hover': '#EDF4FA',
        '--ac-terminal-bg': '#0A1420',
        '--ac-editor-bg': '#FFFFFF',
      }
  for (const [key, value] of Object.entries(vars)) root.style.setProperty(key, value)
  root.style.setProperty('--ac-primary', brand.primary)
  root.style.setProperty('--ac-accent', brand.accent)
  root.style.setProperty('--ac-success', brand.success)
  root.style.setProperty('--ac-warning', brand.warning)
  root.style.setProperty('--ac-error', brand.error)
  root.dataset.theme = dark ? 'dark' : 'light'
}

export function useAppTheme() {
  const prefs = useTerminalPrefsStore()
  const dark = computed({
    get: () => prefs.darkMode,
    set: (value: boolean) => prefs.setDarkMode(value),
  })
  const overrides = computed(() => (dark.value ? darkThemeOverrides : lightThemeOverrides))
  return { dark, overrides }
}
