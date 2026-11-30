<script setup lang="ts">
import { computed } from 'vue'
import { useTerminalPrefsStore } from '@/stores/terminalPrefs'
import { terminalThemes } from '@/utils/terminalThemes'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()
const prefs = useTerminalPrefsStore()

const fontLabel = computed(() => `${prefs.fontSize}px`)
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="终端外观"
    width="560px"
    append-to-body
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="settings-section">
      <div class="section-head">
        <div>
          <strong>字号</strong>
          <p>调整后立即应用到所有终端窗口</p>
        </div>
        <span class="font-value mono">{{ fontLabel }}</span>
      </div>
      <el-slider
        :model-value="prefs.fontSize"
        :min="12"
        :max="22"
        :step="1"
        :show-tooltip="false"
        @update:model-value="prefs.setFontSize(Number($event))"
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
      <el-button type="primary" @click="emit('update:modelValue', false)">完成</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.settings-section + .settings-section {
  margin-top: 24px;
  padding-top: 22px;
  border-top: 1px solid #eef2f5;
}

.section-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 14px;
}

.section-head strong {
  color: #2c4054;
  font-size: 13px;
  font-weight: 650;
}

.section-head p {
  margin: 4px 0 0;
  color: #97a6b4;
  font-size: 10px;
}

.font-value {
  padding: 4px 8px;
  border-radius: 6px;
  background: #eef7f5;
  color: #178c78;
  font-size: 10px;
}

.font-scale {
  display: flex;
  justify-content: space-between;
  color: #a3afba;
  font-size: 8px;
  margin-top: 2px;
}

.theme-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 9px;
}

.theme-card {
  position: relative;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px;
  border: 1px solid #e4ebf1;
  border-radius: 10px;
  background: #fff;
  text-align: left;
  cursor: pointer;
  transition: all 0.16s ease;
}

.theme-card:hover {
  border-color: #cfe2dd;
  background: #fbfdfd;
}

.theme-card.active {
  border-color: #9fd5cb;
  background: #f5fbfa;
  box-shadow: 0 0 0 3px rgba(13, 157, 136, 0.06);
}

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

.theme-preview i {
  width: 6px;
  height: 17px;
  border-radius: 2px;
  opacity: 0.8;
}

.theme-preview b {
  width: 16px;
  height: 2px;
  position: absolute;
  left: 9px;
  top: 13px;
  opacity: 0.7;
}

.theme-copy {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.theme-copy strong {
  color: #465a6e;
  font-size: 10.5px;
  font-weight: 600;
}

.theme-copy small {
  color: #9ba9b5;
  font-size: 8.5px;
}

.theme-check {
  position: absolute;
  top: 7px;
  right: 8px;
  color: #15927c;
  font-size: 10px;
  font-weight: 700;
}

@media (max-width: 560px) {
  .theme-grid {
    grid-template-columns: 1fr;
  }
}
</style>
