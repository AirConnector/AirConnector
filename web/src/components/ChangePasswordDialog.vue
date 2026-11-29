<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Lock } from '@element-plus/icons-vue'
import { authApi } from '@/api/auth'
import { apiError } from '@/api/client'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const formRef = ref<FormInstance>()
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
      validator: (_rule, value, callback) => {
        if (value !== form.next) callback(new Error('两次输入的新密码不一致'))
        else callback()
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
      formRef.value?.clearValidate()
    }
  },
)

async function submit() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return
  saving.value = true
  try {
    const result = await authApi.changePassword(form.current, form.next)
    ElMessage.success(result.message || '密码已更新')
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
    title="修改登录密码"
    width="430px"
    append-to-body
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="dialog-intro">
      <span class="icon-wrap"><el-icon><Lock /></el-icon></span>
      <p>更新密码后，当前 JWT 仍会保持有效直到过期。请使用至少 6 个字符。</p>
    </div>
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top" @submit.prevent="submit">
      <el-form-item label="当前密码" prop="current">
        <el-input v-model="form.current" type="password" show-password autocomplete="current-password" />
      </el-form-item>
      <el-form-item label="新密码" prop="next">
        <el-input v-model="form.next" type="password" show-password autocomplete="new-password" />
      </el-form-item>
      <el-form-item label="确认新密码" prop="confirm">
        <el-input v-model="form.confirm" type="password" show-password autocomplete="new-password" @keyup.enter="submit" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="submit">确认修改</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.dialog-intro {
  display: flex;
  align-items: flex-start;
  gap: 11px;
  margin-bottom: 18px;
  padding: 12px 14px;
  border-radius: 10px;
  background: #f6fbfa;
  border: 1px solid #e0f0ed;
}

.icon-wrap {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  flex: 0 0 28px;
  border-radius: 8px;
  background: var(--teal-soft);
  color: var(--teal);
}

.dialog-intro p {
  margin: 1px 0 0;
  color: #5a726d;
  font-size: 12px;
  line-height: 1.6;
}
</style>
