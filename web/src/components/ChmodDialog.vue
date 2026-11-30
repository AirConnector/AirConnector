<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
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
    ElMessage.warning('请输入合法的八进制权限，例如 0755')
    return
  }
  const mode = props.entry.mode
  const normalized = `0${modeFromPerms()}`
  saving.value = true
  try {
    await sftpApi.chmod(props.hostId, props.entry.path, normalized, recursive.value && recursiveAllowed.value)
    ElMessage.success('权限已更新')
    emit('saved')
    emit('update:modelValue', false)
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="修改文件权限"
    width="470px"
    append-to-body
    @update:model-value="emit('update:modelValue', $event)"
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
        <el-checkbox v-model="perms[group.key].read" @change="syncFromCheckboxes">r</el-checkbox>
        <el-checkbox v-model="perms[group.key].write" @change="syncFromCheckboxes">w</el-checkbox>
        <el-checkbox v-model="perms[group.key].execute" @change="syncFromCheckboxes">x</el-checkbox>
      </div>
    </div>

    <div class="octal-row">
      <div>
        <strong>八进制权限</strong>
        <p>支持三位或 0 前缀四位形式</p>
      </div>
      <el-input v-model="octalInput" class="octal-input mono" :class="{ invalid }" maxlength="4" @input="onOctalInput" />
    </div>

    <el-checkbox v-if="recursiveAllowed" v-model="recursive" class="recursive-check">
      递归应用到所有子文件与子目录
    </el-checkbox>

    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" :disabled="invalid" @click="submit">应用权限</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.file-summary {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 11px 12px;
  margin-bottom: 18px;
  border-radius: 9px;
  border: 1px solid #e5edf2;
  background: #f8fafc;
}

.file-badge {
  padding: 4px 5px;
  border-radius: 4px;
  background: #eaf4f2;
  color: #298e7e;
  font-family: var(--font-mono);
  font-size: 7px;
}

.file-summary strong {
  display: block;
  color: #3b5064;
  font-size: 11px;
  font-weight: 600;
}

.file-summary code {
  display: block;
  margin-top: 3px;
  color: #97a6b3;
  font-family: var(--font-mono);
  font-size: 8px;
}

.perm-table {
  border: 1px solid #e7edf2;
  border-radius: 9px;
  overflow: hidden;
}

.perm-row {
  display: grid;
  grid-template-columns: 1.5fr 0.7fr 0.7fr 0.7fr;
  align-items: center;
  min-height: 43px;
  padding: 0 13px;
  border-bottom: 1px solid #f0f4f6;
}

.perm-row:last-child {
  border-bottom: 0;
}

.perm-row.header {
  min-height: 30px;
  background: #f9fbfc;
  color: #98a6b3;
  font-size: 8px;
  letter-spacing: 0.04em;
}

.role b {
  display: block;
  color: #53677a;
  font-family: var(--font-mono);
  font-size: 9px;
  font-weight: 600;
}

.role small {
  color: #a2afba;
  font-size: 8px;
}

.perm-row :deep(.el-checkbox__label) {
  font-family: var(--font-mono);
  font-size: 8px;
  color: #7c8e9e;
  padding-left: 4px;
}

.octal-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-top: 17px;
  padding: 12px 13px;
  border-radius: 9px;
  background: #f6fbfa;
  border: 1px solid #e4f0ed;
}

.octal-row strong {
  color: #4d665f;
  font-size: 10.5px;
  font-weight: 650;
}

.octal-row p {
  margin: 3px 0 0;
  color: #94a49f;
  font-size: 8px;
}

.octal-input {
  width: 100px;
}

.octal-input :deep(.el-input__wrapper) {
  font-family: var(--font-mono);
  font-size: 13px;
  letter-spacing: 0.12em;
}

.octal-input.invalid :deep(.el-input__wrapper) {
  box-shadow: 0 0 0 1px #e17f86 inset;
}

.recursive-check {
  margin-top: 15px;
}

.recursive-check :deep(.el-checkbox__label) {
  color: #6c8091;
  font-size: 10px;
}
</style>
