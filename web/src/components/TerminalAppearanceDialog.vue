<script setup lang="ts">
import { computed } from 'vue'
import { NButton, NModal, NSlider } from 'naive-ui'
import { useTerminalPrefsStore } from '@/stores/terminalPrefs'
import { terminalThemes } from '@/utils/terminalThemes'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()
const prefs = useTerminalPrefsStore()

const fontLabel = computed(() => `${prefs.fontSize}px`)
</script>

<template>
  <NModal
    :show="modelValue"
    preset="card"
    size="small"
    title="终端外观"
    aria-label="终端外观"
    :bordered="false"
    style="width: 560px"
    @update:show="emit('update:modelValue', $event)"
  >
    <div class="settings-section">
      <div class="section-head">
        <div>
          <strong>字号</strong>
          <p>调整后立即应用到所有终端窗口</p>
        </div>
        <span class="font-value mono">{{ fontLabel }}</span>
      </div>
      <NSlider
        :value="prefs.fontSize"
        :min="12"
        :max="22"
        :step="1"
        :tooltip="false"
        @update:value="prefs.setFontSize(Number($event))"
      />
      <div class="font-scale">
        <span>12px</span><span>16px</span><span>22px</span>
      </div>
    </div>

    <div class="settings-section">
      <div class="section-head">
        <div>
          <strong>配色方案</strong>
          <p>选择适合当前环境与显示器的终端主题</p>
        </div>
      </div>
      <div class="theme-grid">
        <button
          v-for="option in terminalThemes"
          :key="option.id"
          type="button"
          class="theme-card"
          :class="{ active: prefs.themeName === option.id }"
          @click="prefs.themeName = option.id"
        >
          <span
            class="theme-preview"
            :style="{
              background: option.theme.background,
              borderColor: prefs.themeName === option.id ? option.theme.cursor : 'transparent',
            }"
          >
            <i :style="{ background: option.theme.green }" />
            <i :style="{ background: option.theme.yellow }" />
            <i :style="{ background: option.theme.blue }" />
            <b :style="{ background: option.theme.foreground }" />
          </span>
          <span class="theme-copy">
            <strong>{{ option.label }}</strong>
            <small>{{ option.description }}</small>
          </span>
          <span v-if="prefs.themeName === option.id" class="theme-check">✓</span>
        </button>
      </div>
    </div>

    <template #footer>
      <NButton size="small" type="primary" @click="emit('update:modelValue', false)">完成</NButton>
    </template>
  </NModal>
</template>

<style scoped>
.settings-section + .settings-section { margin-top: 24px; padding-top: 22px; border-top: 1px solid var(--ac-border-soft); }
.section-head { display: flex; align-items: flex-start; justify-content: space-between; margin-bottom: 14px; }
.section-head strong { color: var(--ac-text); font-size: 13px; font-weight: 650; }
.section-head p { margin: 4px 0 0; color: var(--ac-text-muted); font-size: 10px; }
.font-value { padding: 4px 8px; border-radius: 6px; background: var(--ac-panel-raised); color: var(--ac-primary); font-size: 10px; }
.font-scale { display: flex; justify-content: space-between; color: var(--ac-text-muted); font-size: 8px; margin-top: 2px; }
.theme-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 9px; }
.theme-card {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px;
  border: 1px solid var(--ac-border);
  border-radius: 10px;
  background: var(--ac-panel);
  text-align: left;
  cursor: pointer;
  transition: all 0.16s ease;
}
.theme-card:hover { border-color: var(--ac-primary); background: var(--ac-panel-inset); }
.theme-card.active { border-color: var(--ac-primary); background: var(--ac-panel-raised); }
.theme-preview {
  position: relative;
  width: 74px;
  height: 48px;
  flex: 0 0 74px;
  display: flex;
  align-items: flex-end;
  gap: 3px;
  padding: 9px;
  border-radius: 7px;
  border: 2px solid transparent;
  overflow: hidden;
}
.theme-preview i { width: 6px; height: 17px; border-radius: 2px; opacity: 0.8; }
.theme-preview b { width: 16px; height: 2px; position: absolute; left: 9px; top: 13px; opacity: 0.7; }
.theme-copy { min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.theme-copy strong { color: var(--ac-text); font-size: 10.5px; font-weight: 600; }
.theme-copy small { color: var(--ac-text-muted); font-size: 8.5px; }
.theme-check { position: absolute; top: 7px; right: 8px; color: var(--ac-primary); font-size: 10px; font-weight: 700; }
@media (max-width: 560px) { .theme-grid { grid-template-columns: 1fr; } }
</style>
