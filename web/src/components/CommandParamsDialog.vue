<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { parseCommandTemplate } from '@/utils/commandTemplate'

const props = defineProps<{
  modelValue: boolean
  content: string
  commandTitle?: string
  nohup?: boolean
  showNohup?: boolean
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  'update:nohup': [value: boolean]
  confirm: [command: string]
}>()

const values = reactive<Record<string, string>>({})
const valuesRevision = ref(0)
const parsed = computed(() => parseCommandTemplate(props.content))
const missing = computed(() =>
  parsed.value.parameters.filter((parameter) => parameter.required && !values[parameter.name]?.trim()),
)
const preview = computed(() => {
  void valuesRevision.value
  return parsed.value.render({ ...values })
})

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    for (const key of Object.keys(values)) delete values[key]
    for (const parameter of parsed.value.parameters) {
      values[parameter.name] = parameter.defaultValue ?? ''
    }
    valuesRevision.value++
  },
  { immediate: true },
)

watch(
  () => values,
  () => {
    valuesRevision.value++
  },
  { deep: true },
)

function confirm() {
  if (missing.value.length) {
    ElMessage.warning(`请填写参数：${missing.value.map((item) => item.name).join('、')}`)
    return
  }
  emit('confirm', preview.value)
  emit('update:modelValue', false)
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="填写指令参数"
    width="590px"
    append-to-body
    class="command-params-dialog"
    @update:model-value="emit('update:modelValue', $event)"
    @keyup.ctrl.enter="confirm"
  >
    <div class="param-intro">
      <span class="intro-icon">&gt;_</span>
      <div>
        <strong>{{ commandTitle || '执行前确认参数' }}</strong>
        <p>指令包含 {{ parsed.parameters.length }} 个可替换参数，填写后实时生成最终命令。</p>
      </div>
    </div>

    <div class="param-list">
      <el-form label-position="top" @submit.prevent="confirm">
        <el-form-item
          v-for="parameter in parsed.parameters"
          :key="parameter.name"
          :required="parameter.required"
        >
          <template #label>
            <span class="param-label">
              <code>{{ parameter.name }}</code>
              <span v-if="!parameter.required" class="optional">默认 {{ parameter.defaultValue || '空' }}</span>
            </span>
          </template>
          <el-input
            v-model="values[parameter.name]"
            :placeholder="parameter.required ? '必填参数' : `留空使用默认值 ${parameter.defaultValue || ''}`"
            clearable
            @keyup.enter="confirm"
          />
        </el-form-item>
      </el-form>
    </div>

    <el-checkbox
      v-if="showNohup"
      class="nohup-check"
      :model-value="nohup"
      @update:model-value="emit('update:nohup', Boolean($event))"
    >
      后台防断连执行 (nohup)
      <span class="nohup-hint">任务脱离终端运行，输出写入 /tmp/ac_task_*.log</span>
    </el-checkbox>

    <div class="preview-block">
      <div class="preview-head">
        <span><i /> 最终命令预览</span>
        <span class="preview-hint">Ctrl + Enter 执行</span>
      </div>
      <pre>{{ preview }}</pre>
    </div>

    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :disabled="missing.length > 0" @click="confirm">
        执行指令
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.param-intro {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  margin-bottom: 18px;
  padding: 12px 14px;
  border-radius: 9px;
  border: 1px solid #e2efec;
  background: #f6fbfa;
}

.intro-icon {
  width: 30px;
  height: 30px;
  flex: 0 0 30px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 7px;
  background: #e6f5f2;
  color: #138e79;
  font-family: var(--font-mono);
  font-size: 10px;
  font-weight: 700;
}

.param-intro strong {
  display: block;
  color: #39544e;
  font-size: 12px;
  font-weight: 650;
}

.param-intro p {
  margin: 4px 0 0;
  color: #849a94;
  font-size: 9.5px;
  line-height: 1.6;
}

.param-list {
  max-height: 310px;
  overflow-y: auto;
  padding-right: 4px;
}

.param-list :deep(.el-form-item) {
  margin-bottom: 15px;
}

.param-label {
  display: flex;
  align-items: center;
  gap: 7px;
}

.param-label code {
  color: #147e6e;
  font-family: var(--font-mono);
  font-size: 10.5px;
  font-weight: 600;
}

.optional {
  color: #9babb7;
  font-size: 8.5px;
  font-weight: 400;
}

.nohup-check {
  margin: 0 0 10px;
}

.nohup-check :deep(.el-checkbox__label) {
  color: #637b89;
  font-size: 9.5px;
}

.nohup-hint {
  margin-left: 5px;
  color: #9eacb6;
  font-size: 8px;
}

.preview-block {
  border-radius: 9px;
  overflow: hidden;
  border: 1px solid #183244;
  background: #0a1725;
}

.preview-head {
  height: 30px;
  padding: 0 11px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid #183244;
  color: #58778b;
  font-family: var(--font-mono);
  font-size: 7.5px;
  letter-spacing: 0.05em;
}

.preview-head > span:first-child {
  display: flex;
  align-items: center;
  gap: 5px;
}

.preview-head i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #2ed3b6;
}

.preview-hint {
  color: #3f5e72;
}

.preview-block pre {
  margin: 0;
  padding: 12px;
  max-height: 150px;
  overflow: auto;
  color: #a8d8cf;
  font-family: var(--font-mono);
  font-size: 10.5px;
  line-height: 1.65;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
