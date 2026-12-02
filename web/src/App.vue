<script setup lang="ts">
import { watch } from 'vue'
import { RouterView } from 'vue-router'
import {
  NConfigProvider,
  NDialogProvider,
  NLoadingBarProvider,
  NMessageProvider,
  NNotificationProvider,
  darkTheme,
  dateZhCN,
  zhCN,
} from 'naive-ui'
import { useTerminalPrefsStore } from '@/stores/terminalPrefs'
import { applyBrandVariables, darkThemeOverrides, lightThemeOverrides } from '@/theme/naiveTheme'

const prefs = useTerminalPrefsStore()
watch(
  () => prefs.darkMode,
  (dark) => applyBrandVariables(dark),
  { immediate: true },
)
</script>

<template>
  <NConfigProvider
    :theme="prefs.darkMode ? darkTheme : null"
    :theme-overrides="prefs.darkMode ? darkThemeOverrides : lightThemeOverrides"
    :locale="zhCN"
    :date-locale="dateZhCN"
    style="height: 100%"
  >
    <NLoadingBarProvider>
      <NDialogProvider>
        <NNotificationProvider :max="4">
          <NMessageProvider :max="4">
            <RouterView />
          </NMessageProvider>
        </NNotificationProvider>
      </NDialogProvider>
    </NLoadingBarProvider>
  </NConfigProvider>
</template>
