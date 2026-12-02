<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { NButton, NForm, NFormItem, NIcon, NInput, NModal, NSelect, NSpace, NTag, type FormInst, type FormRules, type SelectOption } from 'naive-ui'
import { Plus, X } from 'lucide-vue-next'
import { commandsApi, type CommandScope } from '@/api/commands'
import { apiError } from '@/api/client'
import { message } from '@/utils/naiveApi'
import { osLabel, osPresets, targetLabel, versionsFor } from '@/utils/osPresets'
import type { CommandItem, CommandPayload, OSTarget } from '@/types'

const props = defineProps<{ modelValue: boolean; command: CommandItem | null; scope: CommandScope }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; saved: [] }>()
const formRef = ref<FormInst | null>(null)
const saving = ref(false)
const selectedOS = ref('ubuntu')
const selectedVersion = ref('22.04')
const form = reactive<CommandPayload>({ is_shared: props.scope === 'shared', title: '', content: '', description: '', targets: [] })
const isEdit = computed(() => Boolean(props.command))
const osOptions = computed<SelectOption[]>(() => osPresets.map((os) => ({ label: os.label, value: os.name })))
const versionOptions = computed<SelectOption[]>(() => versionsFor(selectedOS.value).map((version) => ({ label: version === '*' ? '全部版本' : version, value: version })))
const quickTargets = [
  { name: 'ubuntu', version: '22.04' }, { name: 'ubuntu', version: '24.04' },
  { name: 'debian', version: '12' }, { name: 'centos', version: '7' },
  { name: 'rocky', version: '9' }, { name: 'alpine', version: '3.20' }, { name: '*', version: '*' },
]
const rules: FormRules = {
  title: [{ required: true, message: '请填写指令名称', trigger: 'blur' }],
  content: [{ required: true, message: '请填写 Shell 指令内容', trigger: 'blur' }],
}
watch(() => props.modelValue, (open) => {
  if (!open) return
  form.is_shared = props.scope === 'shared'
  form.title = props.command?.title || ''
  form.content = props.command?.content || ''
  form.description = props.command?.description || ''
  form.targets = props.command?.targets.map((target) => ({ ...target })) || []
  selectedOS.value = 'ubuntu'
  selectedVersion.value = '22.04'
  void nextTick(() => formRef.value?.restoreValidation())
})
watch(selectedOS, (value) => {
  const versions = versionsFor(value)
  if (!versions.includes(selectedVersion.value)) selectedVersion.value = versions[0] || '*'
})
function addTarget(name = selectedOS.value, version = selectedVersion.value) {
  name = name.trim().toLowerCase()
  version = version.trim()
  if (!name || !version) { message.warning('请选择系统与版本'); return }
  if (form.targets.some((target) => target.os_name === name && target.os_version === version)) { message.info('该适配项已存在'); return }
  form.targets.push({ os_name: name, os_version: version })
}
function removeTarget(target: OSTarget) {
  form.targets = form.targets.filter((item) => !(item.os_name === target.os_name && item.os_version === target.os_version))
}
async function submit() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().then(() => true).catch(() => false)
  if (!valid) return
  if (!form.targets.length) { message.warning('请至少添加一个适配系统'); return }
  saving.value = true
  const payload: CommandPayload = {
    is_shared: props.scope === 'shared', title: form.title.trim(),
    content: form.content.replace(/\r\n/g, '\n').trimEnd(), description: form.description.trim(), targets: form.targets,
  }
  try {
    if (props.command) await commandsApi.update(props.command.id, payload)
    else await commandsApi.create(payload)
    message.success(isEdit.value ? '指令已更新' : '指令已创建')
    emit('saved')
    emit('update:modelValue', false)
  } catch (error) { message.error(apiError(error)) }
  finally { saving.value = false }
}
</script>

<template>
  <NModal :show="modelValue" preset="card" size="small" :title="isEdit ? '编辑指令' : scope === 'shared' ? '新增共享指令' : '新增个人指令'" class="command-modal" @update:show="emit('update:modelValue', $event)">
    <NForm ref="formRef" :model="form" :rules="rules" label-placement="top" class="command-form">
      <div class="form-grid">
        <NFormItem label="指令名称" path="title"><NInput v-model:value="form.title" maxlength="120" placeholder="例如：查看磁盘使用率" /></NFormItem>
        <NFormItem label="指令说明"><NInput v-model:value="form.description" maxlength="1000" placeholder="这条指令用来做什么（可选）" /></NFormItem>
      </div>
      <NFormItem label="Shell 指令" path="content">
        <NInput v-model:value="form.content" type="textarea" :rows="9" class="mono" spellcheck="false" placeholder="df -h --output=source,size,used,avail,pcent,target" />
        <template #feedback>支持多行指令；执行时会自动追加回车并发送到当前终端。</template>
      </NFormItem>
      <div class="target-heading"><div><strong>适配系统</strong><span>仅在匹配的系统与版本上显示</span></div><NTag size="small" :bordered="false">{{ form.targets.length }} 项</NTag></div>
      <NSpace align="center" :size="8" class="target-picker">
        <NSelect v-model:value="selectedOS" filterable tag :options="osOptions" placeholder="系统" class="os-select" />
        <span class="mono">/</span>
        <NSelect v-model:value="selectedVersion" filterable tag :options="versionOptions" placeholder="版本" class="version-select" />
        <NButton size="small" type="primary" secondary @click="addTarget()"><template #icon><NIcon><Plus /></NIcon></template>添加</NButton>
      </NSpace>
      <NSpace align="center" :size="6" class="quick-targets"><span>快捷添加</span><NButton v-for="preset in quickTargets" :key="`${preset.name}-${preset.version}`" size="tiny" dashed @click="addTarget(preset.name, preset.version)">+ {{ targetLabel(preset.name, preset.version) }}</NButton></NSpace>
      <NSpace v-if="form.targets.length" :size="7" class="target-list">
        <NTag v-for="target in form.targets" :key="`${target.os_name}-${target.os_version}`" size="small" closable @close="removeTarget(target)">{{ osLabel(target.os_name) }} <span class="mono">{{ target.os_version === '*' ? '全部版本' : target.os_version }}</span></NTag>
      </NSpace>
      <div v-else class="target-empty">尚未添加适配系统，该指令不会出现在终端快捷面板中。</div>
    </NForm>
    <template #footer><NSpace justify="end"><NButton size="small" @click="emit('update:modelValue', false)">取消</NButton><NButton size="small" type="primary" :loading="saving" @click="submit">{{ isEdit ? '保存修改' : '创建指令' }}</NButton></NSpace></template>
  </NModal>
</template>

<style scoped>
.command-modal { width: min(780px, calc(100vw - 32px)); }
.command-form { max-height: 70vh; overflow-y: auto; padding-right: 4px; }
.form-grid { display: grid; grid-template-columns: 1fr 1.25fr; gap: 16px; }
.target-heading { display: flex; align-items: center; justify-content: space-between; margin: 6px 0 12px; padding-top: 17px; border-top: 1px dashed var(--ac-border); }
.target-heading strong { display: block; font-size: 13px; }
.target-heading span { display: block; margin-top: 3px; color: var(--ac-text-muted); font-size: 11px; }
.os-select { width: 190px; }
.version-select { width: 150px; }
.quick-targets { margin-top: 11px; color: var(--ac-text-muted); font-size: 10px; }
.target-list { margin-top: 15px; }
.target-list .mono { margin-left: 5px; }
.target-empty { margin-top: 15px; padding: 11px 13px; border-radius: 8px; background: var(--ac-panel-inset); border: 1px dashed var(--ac-border); color: var(--ac-warning); font-size: 11px; }
@media (max-width: 660px) { .form-grid { grid-template-columns: 1fr; gap: 0; } .os-select, .version-select { width: 130px; } }
</style>
