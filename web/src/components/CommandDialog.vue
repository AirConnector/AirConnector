<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Close, Plus } from '@element-plus/icons-vue'
import { commandsApi, type CommandScope } from '@/api/commands'
import { apiError } from '@/api/client'
import { osLabel, osPresets, targetLabel, versionsFor } from '@/utils/osPresets'
import type { CommandItem, CommandPayload, OSTarget } from '@/types'

const props = defineProps<{
  modelValue: boolean
  command: CommandItem | null
  scope: CommandScope
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: []
}>()

const formRef = ref<FormInstance>()
const saving = ref(false)
const selectedOS = ref('ubuntu')
const selectedVersion = ref('22.04')
const form = reactive<CommandPayload>({
  is_shared: props.scope === 'shared',
  title: '',
  content: '',
  description: '',
  targets: [],
})

const isEdit = computed(() => Boolean(props.command))
const versionOptions = computed(() => versionsFor(selectedOS.value))
const quickTargets = [
  { name: 'ubuntu', version: '22.04' },
  { name: 'ubuntu', version: '24.04' },
  { name: 'debian', version: '12' },
  { name: 'centos', version: '7' },
  { name: 'rocky', version: '9' },
  { name: 'alpine', version: '3.20' },
  { name: '*', version: '*' },
]

const rules: FormRules = {
  title: [{ required: true, message: '请填写指令名称', trigger: 'blur' }],
  content: [{ required: true, message: '请填写 Shell 指令内容', trigger: 'blur' }],
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    form.is_shared = props.scope === 'shared'
    form.title = props.command?.title || ''
    form.content = props.command?.content || ''
    form.description = props.command?.description || ''
    form.targets = props.command?.targets.map((target) => ({ ...target })) || []
    selectedOS.value = 'ubuntu'
    selectedVersion.value = '22.04'
    formRef.value?.clearValidate()
  },
)

watch(selectedOS, (value) => {
  const versions = versionsFor(value)
  if (!versions.includes(selectedVersion.value)) selectedVersion.value = versions[0] || '*'
})

function addTarget(name = selectedOS.value, version = selectedVersion.value) {
  name = name.trim().toLowerCase()
  version = version.trim()
  if (!name || !version) {
    ElMessage.warning('请选择系统与版本')
    return
  }
  if (form.targets.some((target) => target.os_name === name && target.os_version === version)) {
    ElMessage.info('该适配项已存在')
    return
  }
  form.targets.push({ os_name: name, os_version: version })
}

function removeTarget(target: OSTarget) {
  form.targets = form.targets.filter((item) => !(item.os_name === target.os_name && item.os_version === target.os_version))
}

async function submit() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return
  if (!form.targets.length) {
    ElMessage.warning('请至少添加一个适配系统')
    return
  }
  saving.value = true
  const payload: CommandPayload = {
    is_shared: props.scope === 'shared',
    title: form.title.trim(),
    content: form.content.replace(/\r\n/g, '\n').trimEnd(),
    description: form.description.trim(),
    targets: form.targets,
  }
  try {
    if (props.command) await commandsApi.update(props.command.id, payload)
    else await commandsApi.create(payload)
    ElMessage.success(isEdit.value ? '指令已更新' : '指令已创建')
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
    :title="isEdit ? '编辑指令' : scope === 'shared' ? '新增共享指令' : '新增个人指令'"
    width="780px"
    top="5vh"
    append-to-body
    destroy-on-close
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" class="command-form">
      <div class="form-grid">
        <el-form-item label="指令名称" prop="title">
          <el-input v-model="form.title" maxlength="120" placeholder="例如：查看磁盘使用率" />
        </el-form-item>
        <el-form-item label="指令说明">
          <el-input v-model="form.description" maxlength="1000" placeholder="这条指令用来做什么（可选）" />
        </el-form-item>
      </div>

      <el-form-item label="Shell 指令" prop="content">
        <el-input
          v-model="form.content"
          type="textarea"
          :rows="9"
          class="content-editor"
          spellcheck="false"
          placeholder="df -h --output=source,size,used,avail,pcent,target"
        />
        <div class="field-hint">支持多行指令；执行时会自动追加回车并发送到当前终端。</div>
      </el-form-item>

      <div class="target-heading">
        <div>
          <strong>适配系统</strong>
          <span>仅在匹配的系统与版本上显示</span>
        </div>
        <span class="target-count">{{ form.targets.length }} 项</span>
      </div>

      <div class="target-picker">
        <el-select v-model="selectedOS" filterable allow-create default-first-option placeholder="系统" class="os-select">
          <el-option v-for="os in osPresets" :key="os.name" :label="os.label" :value="os.name" />
        </el-select>
        <span class="picker-slash">/</span>
        <el-select v-model="selectedVersion" filterable allow-create default-first-option placeholder="版本" class="version-select">
          <el-option v-for="version in versionOptions" :key="version" :label="version === '*' ? '全部版本' : version" :value="version" />
        </el-select>
        <el-button type="primary" plain :icon="Plus" @click="addTarget()">添加</el-button>
      </div>

      <div class="quick-targets">
        <span>快捷添加</span>
        <button
          v-for="preset in quickTargets"
          :key="`${preset.name}-${preset.version}`"
          type="button"
          class="quick-pill"
          @click="addTarget(preset.name, preset.version)"
        >
          + {{ targetLabel(preset.name, preset.version) }}
        </button>
      </div>

      <div v-if="form.targets.length" class="target-list">
        <span v-for="target in form.targets" :key="`${target.os_name}-${target.os_version}`" class="target-tag">
          <span class="os-dot" :class="{ wildcard: target.os_name === '*' }" />
          <b>{{ osLabel(target.os_name) }}</b>
          <span>{{ target.os_version === '*' ? '全部版本' : target.os_version }}</span>
          <button type="button" aria-label="移除" @click="removeTarget(target)">
            <el-icon><Close /></el-icon>
          </button>
        </span>
      </div>
      <div v-else class="target-empty">尚未添加适配系统，该指令不会出现在终端快捷面板中。</div>
    </el-form>

    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="submit">{{ isEdit ? '保存修改' : '创建指令' }}</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.command-form {
  max-height: 70vh;
  overflow-y: auto;
  padding-right: 4px;
}

.form-grid {
  display: grid;
  grid-template-columns: 1fr 1.25fr;
  gap: 16px;
}

.content-editor :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 12px;
  line-height: 1.7;
  background: #fbfcfd;
}

.field-hint {
  margin-top: 5px;
  color: var(--muted);
  font-size: 10.5px;
}

.target-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 6px 0 12px;
  padding-top: 17px;
  border-top: 1px dashed var(--line);
}

.target-heading strong {
  display: block;
  font-size: 12.5px;
  font-weight: 650;
}

.target-heading span {
  display: block;
  margin-top: 3px;
  color: var(--muted);
  font-size: 10px;
}

.target-count {
  padding: 3px 8px;
  border-radius: 6px;
  background: #f0f6f5;
  color: var(--teal) !important;
  font-family: var(--font-mono);
  font-size: 9px !important;
}

.target-picker {
  display: flex;
  align-items: center;
  gap: 8px;
}

.os-select {
  width: 190px;
}

.version-select {
  width: 150px;
}

.picker-slash {
  color: #bdc9d5;
  font-family: var(--font-mono);
}

.quick-targets {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 11px;
}

.quick-targets > span {
  color: #98a7b6;
  font-size: 9.5px;
  margin-right: 2px;
}

.quick-pill {
  border: 1px dashed #dbe5ed;
  background: #fbfcfd;
  color: #75879a;
  border-radius: 6px;
  padding: 4px 8px;
  font-size: 9.5px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.quick-pill:hover {
  border-color: #a8d9d1;
  background: #f1faf8;
  color: #168975;
}

.target-list {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
  margin-top: 15px;
  min-height: 30px;
}

.target-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 29px;
  padding: 0 6px 0 10px;
  border-radius: 7px;
  border: 1px solid #dfebe8;
  background: #f5fbf9;
  color: #526c66;
  font-size: 10px;
}

.target-tag b {
  font-weight: 650;
  color: #3c5a53;
}

.target-tag > span:not(.os-dot) {
  color: #82948f;
  font-family: var(--font-mono);
  font-size: 9px;
}

.os-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--teal);
}

.os-dot.wildcard {
  background: var(--blue);
}

.target-tag button {
  width: 20px;
  height: 20px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: #9eaea9;
  cursor: pointer;
  font-size: 11px;
}

.target-tag button:hover {
  background: #e9f3f0;
  color: #b4474f;
}

.target-empty {
  margin-top: 15px;
  padding: 11px 13px;
  border-radius: 8px;
  background: #fbf8f2;
  border: 1px dashed #eddfc8;
  color: #a0804e;
  font-size: 10.5px;
}

@media (max-width: 660px) {
  .form-grid {
    grid-template-columns: 1fr;
    gap: 0;
  }

  .target-picker {
    flex-wrap: wrap;
  }

  .os-select,
  .version-select {
    flex: 1;
    width: auto;
    min-width: 120px;
  }
}
</style>
