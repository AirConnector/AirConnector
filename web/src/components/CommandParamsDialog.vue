<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { NButton, NCheckbox, NForm, NFormItem, NInput, NModal, NSpace } from 'naive-ui'
import { parseCommandTemplate } from '@/utils/commandTemplate'
import { message } from '@/utils/naiveApi'

const props = defineProps<{ modelValue: boolean; content: string; commandTitle?: string; nohup?: boolean; showNohup?: boolean }>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  'update:nohup': [value: boolean]
  confirm: [command: string]
}>()
const values = reactive<Record<string, string>>({})
const valuesRevision = ref(0)
const parsed = computed(() => parseCommandTemplate(props.content))
const missing = computed(() => parsed.value.parameters.filter((parameter) => parameter.required && !values[parameter.name]?.trim()))
const preview = computed(() => { void valuesRevision.value; return parsed.value.render({ ...values }) })
watch(() => props.modelValue, (open) => {
  if (!open) return
  for (const key of Object.keys(values)) delete values[key]
  for (const parameter of parsed.value.parameters) values[parameter.name] = parameter.defaultValue ?? ''
  valuesRevision.value++
}, { immediate: true })
watch(() => values, () => { valuesRevision.value++ }, { deep: true })
function confirm() {
  if (missing.value.length) { message.warning(`请填写参数：${missing.value.map((item) => item.name).join('、')}`); return }
  emit('confirm', preview.value)
  emit('update:modelValue', false)
}
</script>

<template>
  <NModal :show="modelValue" preset="card" size="small" title="填写指令参数" aria-label="填写指令参数" class="command-params-modal" @update:show="emit('update:modelValue', $event)">
    <div @keyup.ctrl.enter="confirm">
      <div class="param-intro"><span class="intro-icon mono">&gt;_</span><div><strong>{{ commandTitle || '执行前确认参数' }}</strong><p>指令包含 {{ parsed.parameters.length }} 个可替换参数，填写后实时生成最终命令。</p></div></div>
      <div class="param-list">
        <NForm label-placement="top" @submit.prevent="confirm">
          <NFormItem v-for="parameter in parsed.parameters" :key="parameter.name" :required="parameter.required">
            <template #label><span class="param-label"><code class="mono">{{ parameter.name }}</code><span v-if="!parameter.required" class="optional">默认 {{ parameter.defaultValue || '空' }}</span></span></template>
            <NInput v-model:value="values[parameter.name]" :placeholder="parameter.required ? '必填参数' : `留空使用默认值 ${parameter.defaultValue || ''}`" :input-props="{ 'aria-label': parameter.required ? parameter.name : `${parameter.name} 默认 ${parameter.defaultValue || '空'}` }" clearable @keyup.enter="confirm" />
          </NFormItem>
        </NForm>
      </div>
      <NCheckbox v-if="showNohup" class="nohup-check" :checked="nohup" @update:checked="emit('update:nohup', Boolean($event))">
        后台防断连执行 (nohup)<span class="nohup-hint">任务脱离终端运行，输出写入 /tmp/ac_task_*.log</span>
      </NCheckbox>
      <div class="preview-block"><div class="preview-head"><span><i /> 最终命令预览</span><span>Ctrl + Enter 执行</span></div><pre class="mono">{{ preview }}</pre></div>
    </div>
    <template #footer><NSpace justify="end"><NButton size="small" @click="emit('update:modelValue', false)">取消</NButton><NButton size="small" type="primary" :disabled="missing.length > 0" @click="confirm">执行指令</NButton></NSpace></template>
  </NModal>
</template>

<style scoped>
.command-params-modal { width: min(590px, calc(100vw - 32px)); }
.param-intro { display: flex; gap: 10px; align-items: flex-start; margin-bottom: 18px; padding: 12px 14px; border-radius: 9px; border: 1px solid var(--ac-border); background: var(--ac-panel-inset); }
.intro-icon { width: 30px; height: 30px; flex: 0 0 30px; display: inline-flex; align-items: center; justify-content: center; border-radius: 7px; background: var(--ac-panel-raised); color: var(--ac-primary); font-size: 11px; font-weight: 700; }
.param-intro strong { display: block; color: var(--ac-text); font-size: 12px; }
.param-intro p { margin: 4px 0 0; color: var(--ac-text-secondary); font-size: 11px; line-height: 1.6; }
.param-list { max-height: 310px; overflow-y: auto; padding-right: 4px; }
.param-label { display: flex; align-items: center; gap: 7px; }
.param-label code { color: var(--ac-primary); font-size: 11px; font-weight: 600; }
.optional, .nohup-hint { color: var(--ac-text-muted); font-size: 10px; font-weight: 400; }
.nohup-check { margin: 0 0 10px; }
.nohup-hint { margin-left: 5px; }
.preview-block { border-radius: 9px; overflow: hidden; border: 1px solid var(--ac-border); background: var(--ac-terminal-bg); }
.preview-head { padding: 8px 11px; display: flex; align-items: center; justify-content: space-between; border-bottom: 1px solid var(--ac-border); color: var(--ac-text-secondary); font: 10px var(--font-mono); }
.preview-head > span:first-child { display: flex; align-items: center; gap: 5px; }
.preview-head i { width: 4px; height: 4px; border-radius: 50%; background: var(--ac-success); }
.preview-block pre { margin: 0; padding: 12px; max-height: 150px; overflow: auto; color: var(--ac-success); font-size: 11px; line-height: 1.65; white-space: pre-wrap; word-break: break-word; }
</style>
