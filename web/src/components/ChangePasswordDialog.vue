<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { NButton, NForm, NFormItem, NInput, NModal, type FormInst, type FormItemRule, type FormRules } from 'naive-ui'
import { LockKeyhole } from 'lucide-vue-next'
import { authApi } from '@/api/auth'
import { apiError } from '@/api/client'
import { message } from '@/utils/naiveApi'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const formRef = ref<FormInst | null>(null)
const saving = ref(false)
const form = reactive({
  current: '',
  next: '',
  confirm: '',
})

const rules: FormRules = {
  current: [{ required: true, message: '请输入当前密码', trigger: 'blur' }],
  next: [
    { required: true, message: '请输入新密码', trigger: 'blur' },
    { min: 6, message: '新密码至少 6 个字符', trigger: 'blur' },
  ],
  confirm: [
    { required: true, message: '请再次输入新密码', trigger: 'blur' },
    {
      validator: (_rule: FormItemRule, value: string) => {
        if (value !== form.next) return new Error('两次输入的新密码不一致')
        return true
      },
      trigger: 'blur',
    },
  ],
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) {
      form.current = ''
      form.next = ''
      form.confirm = ''
      formRef.value?.restoreValidation()
    }
  },
)

async function submit() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().then(() => true).catch(() => false)
  if (!valid) return
  saving.value = true
  try {
    const result = await authApi.changePassword(form.current, form.next)
    message.success(result.message || '密码已更新')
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
    title="修改登录密码"
    class="password-dialog"
    :mask-closable="false"
    @update:show="emit('update:modelValue', $event)"
  >
    <div class="dialog-intro">
      <span class="icon-wrap"><LockKeyhole :size="16" /></span>
      <p>更新密码后，当前 JWT 仍会保持有效直到过期。请使用至少 6 个字符。</p>
    </div>
    <NForm ref="formRef" :model="form" :rules="rules" label-placement="top" @submit.prevent="submit">
      <NFormItem label="当前密码" path="current">
        <NInput v-model:value="form.current" type="password" show-password-on="click" autocomplete="current-password" />
      </NFormItem>
      <NFormItem label="新密码" path="next">
        <NInput v-model:value="form.next" type="password" show-password-on="click" autocomplete="new-password" />
      </NFormItem>
      <NFormItem label="确认新密码" path="confirm">
        <NInput
          v-model:value="form.confirm"
          type="password"
          show-password-on="click"
          autocomplete="new-password"
          @keyup.enter="submit"
        />
      </NFormItem>
    </NForm>
    <template #footer>
      <div class="dialog-actions">
        <NButton size="small" @click="emit('update:modelValue', false)">取消</NButton>
        <NButton size="small" type="primary" :loading="saving" @click="submit">确认修改</NButton>
      </div>
    </template>
  </NModal>
</template>

<style scoped>
.dialog-intro {
  display: flex;
  align-items: flex-start;
  gap: 11px;
  margin-bottom: 18px;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--ac-panel-inset);
  border: 1px solid var(--ac-border-soft);
}
.icon-wrap {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  flex: 0 0 28px;
  border-radius: 8px;
  background: color-mix(in srgb, var(--ac-primary) 12%, var(--ac-panel));
  color: var(--ac-primary);
}
.dialog-intro p {
  margin: 1px 0 0;
  color: var(--ac-text-secondary);
  font-size: 12px;
  line-height: 1.6;
}
.dialog-actions { display: flex; justify-content: flex-end; gap: 8px; }
</style>
