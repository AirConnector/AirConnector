<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { NButton, NCheckbox, NInput, NModal } from 'naive-ui'
import { message } from '@/utils/naiveApi'
import { sftpApi } from '@/api/sftp'
import { apiError } from '@/api/client'
import type { SFTPEntry } from '@/types'

const props = defineProps<{
  modelValue: boolean
  hostId: number
  entry: SFTPEntry | null
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: []
}>()

const groups = [
  { key: 'owner', label: 'Owner', hint: '所有者' },
  { key: 'group', label: 'Group', hint: '所属组' },
  { key: 'other', label: 'Other', hint: '其他用户' },
] as const

const perms = reactive({
  owner: { read: false, write: false, execute: false },
  group: { read: false, write: false, execute: false },
  other: { read: false, write: false, execute: false },
})
const octalInput = ref('0755')
const recursive = ref(false)
const saving = ref(false)
const invalid = computed(() => !/^0?[0-7]{3}$/.test(octalInput.value.trim()))
const recursiveAllowed = computed(() => Boolean(props.entry?.is_dir))

function parseMode(mode: string) {
  const value = mode.trim().slice(-3).padStart(3, '0')
  const digits = [...value].map((digit) => Number.parseInt(digit, 8))
  const keys = ['owner', 'group', 'other'] as const
  keys.forEach((key, index) => {
    perms[key].read = (digits[index] & 4) !== 0
    perms[key].write = (digits[index] & 2) !== 0
    perms[key].execute = (digits[index] & 1) !== 0
  })
  octalInput.value = `0${value}`
}

function modeFromPerms() {
  return (['owner', 'group', 'other'] as const)
    .map((key) => (perms[key].read ? 4 : 0) + (perms[key].write ? 2 : 0) + (perms[key].execute ? 1 : 0))
    .join('')
}

function syncFromCheckboxes() {
  octalInput.value = `0${modeFromPerms()}`
}

function onOctalInput() {
  if (invalid.value) return
  parseMode(octalInput.value)
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open || !props.entry) return
    recursive.value = false
    parseMode(props.entry.mode)
  },
)

async function submit() {
  if (!props.entry || invalid.value) {
    message.warning('请输入合法的八进制权限，例如 0755')
    return
  }
  const mode = props.entry.mode
  const normalized = `0${modeFromPerms()}`
  saving.value = true
  try {
    await sftpApi.chmod(props.hostId, props.entry.path, normalized, recursive.value && recursiveAllowed.value)
    message.success('权限已更新')
    emit('saved')
    emit('update:modelValue', false)
  } catch (error) {
    message.error(apiError(error))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <NModal
    :show="modelValue"
    preset="card"
    size="small"
    title="修改文件权限"
    :bordered="false"
    style="width: 470px"
    @update:show="emit('update:modelValue', $event)"
  >
    <div v-if="entry" class="file-summary">
      <span class="file-badge">{{ entry.is_dir ? 'DIR' : 'FILE' }}</span>
      <div>
        <strong>{{ entry.name }}</strong>
        <code>{{ entry.path }}</code>
      </div>
    </div>

    <div class="perm-table">
      <div class="perm-row header">
        <span>身份</span><span>Read</span><span>Write</span><span>Execute</span>
      </div>
      <div v-for="group in groups" :key="group.key" class="perm-row">
        <span class="role">
          <b>{{ group.label }}</b><small>{{ group.hint }}</small>
        </span>
        <NCheckbox :checked="perms[group.key].read" size="small" @update:checked="perms[group.key].read = $event; syncFromCheckboxes()">r</NCheckbox>
        <NCheckbox :checked="perms[group.key].write" size="small" @update:checked="perms[group.key].write = $event; syncFromCheckboxes()">w</NCheckbox>
        <NCheckbox :checked="perms[group.key].execute" size="small" @update:checked="perms[group.key].execute = $event; syncFromCheckboxes()">x</NCheckbox>
      </div>
    </div>

    <div class="octal-row">
      <div>
        <strong>八进制权限</strong>
        <p>支持三位或 0 前缀四位形式</p>
      </div>
      <NInput v-model:value="octalInput" size="small" class="octal-input mono" :status="invalid ? 'error' : undefined" maxlength="4" @update:value="onOctalInput" />
    </div>

    <NCheckbox v-if="recursiveAllowed" v-model:checked="recursive" size="small" class="recursive-check">
      递归应用到所有子文件与子目录
    </NCheckbox>

    <template #footer>
      <NButton size="small" @click="emit('update:modelValue', false)">取消</NButton>
      <NButton size="small" type="primary" :loading="saving" :disabled="invalid" @click="submit">应用权限</NButton>
    </template>
  </NModal>
</template>

<style scoped>
.file-summary {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 11px 12px;
  margin-bottom: 18px;
  border-radius: 9px;
  border: 1px solid var(--ac-border);
  background: var(--ac-panel-inset);
}
.file-badge { padding: 4px 5px; border-radius: 4px; background: var(--ac-panel-raised); color: var(--ac-primary); font-family: var(--font-mono, monospace); font-size: 7px; }
.file-summary strong { display: block; color: var(--ac-text); font-size: 11px; font-weight: 600; }
.file-summary code { display: block; margin-top: 3px; color: var(--ac-text-muted); font-family: var(--font-mono, monospace); font-size: 8px; }
.perm-table { border: 1px solid var(--ac-border); border-radius: 9px; overflow: hidden; }
.perm-row {
  display: grid;
  grid-template-columns: 1.5fr 0.7fr 0.7fr 0.7fr;
  align-items: center;
  min-height: 43px;
  padding: 0 13px;
  border-bottom: 1px solid var(--ac-border-soft);
}
.perm-row:last-child { border-bottom: 0; }
.perm-row.header { min-height: 30px; background: var(--ac-panel-inset); color: var(--ac-text-muted); font-size: 8px; letter-spacing: 0.04em; }
.role b { display: block; color: var(--ac-text); font-family: var(--font-mono, monospace); font-size: 9px; font-weight: 600; }
.role small { color: var(--ac-text-muted); font-size: 8px; }
.perm-row :deep(.n-checkbox__label) { font-family: var(--font-mono, monospace); font-size: 8px; color: var(--ac-text-secondary); }
.octal-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 17px;
  padding: 12px 13px;
  border-radius: 9px;
  background: var(--ac-panel-raised);
  border: 1px solid var(--ac-border);
}
.octal-row strong { color: var(--ac-text); font-size: 10.5px; font-weight: 650; }
.octal-row p { margin: 3px 0 0; color: var(--ac-text-muted); font-size: 8px; }
.octal-input { width: 100px; }
.octal-input :deep(input) { font-family: var(--font-mono, monospace); font-size: 13px; letter-spacing: 0.12em; }
.recursive-check { margin-top: 15px; }
.recursive-check :deep(.n-checkbox__label) { color: var(--ac-text-secondary); font-size: 10px; }
</style>
