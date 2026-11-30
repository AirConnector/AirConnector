<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { Key, Lock } from '@element-plus/icons-vue'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import type { Credential, CredentialPayload } from '@/types'

const props = defineProps<{ modelValue: boolean; credential: Credential | null }>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: []
}>()

const formRef = ref<FormInstance>()
const saving = ref(false)
const form = reactive<CredentialPayload>({
  name: '',
  auth_type: 'password',
  password: '',
  private_key: '',
  passphrase: '',
})
const isEdit = computed(() => Boolean(props.credential))
const rules: FormRules = {
  name: [{ required: true, message: '请填写凭据名称', trigger: 'blur' }],
  password: [
    {
      validator: (_rule, value, callback) => {
        if (form.auth_type === 'password' && !value && !props.credential?.has_password) callback(new Error('请输入密码'))
        else callback()
      },
      trigger: 'blur',
    },
  ],
  private_key: [
    {
      validator: (_rule, value, callback) => {
        if (form.auth_type === 'key' && !value && !props.credential?.has_private_key) callback(new Error('请输入私钥'))
        else callback()
      },
      trigger: 'blur',
    },
  ],
}

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    form.name = props.credential?.name || ''
    form.auth_type = props.credential?.auth_type || 'password'
    form.password = ''
    form.private_key = ''
    form.passphrase = ''
    formRef.value?.clearValidate()
  },
)

async function submit() {
  if (!formRef.value) return
  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return
  saving.value = true
  try {
    const payload = { ...form, name: form.name.trim() }
    if (props.credential) await credentialsApi.update(props.credential.id, payload)
    else await credentialsApi.create(payload)
    ElMessage.success(isEdit.value ? '凭据已更新' : '凭据已创建')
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
    :title="isEdit ? '编辑凭据' : '新建凭据'"
    width="600px"
    append-to-body
    @update:model-value="emit('update:modelValue', $event)"
  >
    <el-form ref="formRef" :model="form" :rules="rules" label-position="top">
      <el-form-item label="凭据名称" prop="name">
        <el-input v-model="form.name" placeholder="例如：生产环境通用密钥" maxlength="120" />
      </el-form-item>
      <el-form-item label="认证方式">
        <el-radio-group v-model="form.auth_type" class="type-switch">
          <el-radio-button value="password"><el-icon><Lock /></el-icon> 密码</el-radio-button>
          <el-radio-button value="key"><el-icon><Key /></el-icon> 私钥</el-radio-button>
        </el-radio-group>
      </el-form-item>
      <template v-if="form.auth_type === 'password'">
        <el-form-item label="密码" prop="password">
          <el-input
            v-model="form.password"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="isEdit && credential?.has_password ? '留空保留原密码' : '输入登录密码'"
          />
        </el-form-item>
      </template>
      <template v-else>
        <el-form-item label="私钥内容" prop="private_key">
          <el-input
            v-model="form.private_key"
            type="textarea"
            :rows="7"
            class="key-input"
            :placeholder="isEdit && credential?.has_private_key ? '留空保留原私钥' : '-----BEGIN OPENSSH PRIVATE KEY-----'"
          />
        </el-form-item>
        <el-form-item label="私钥口令（可选）">
          <el-input
            v-model="form.passphrase"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="isEdit && credential?.has_passphrase ? '留空保留原口令' : '私钥未加密时留空'"
          />
        </el-form-item>
      </template>
      <div class="vault-hint">
        凭据库中的密码、私钥和口令均使用 AES-256-GCM 加密存储，可绑定到多台主机。
      </div>
    </el-form>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="submit">{{ isEdit ? '保存修改' : '创建凭据' }}</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.type-switch :deep(.el-radio-button__inner) {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 100px;
  justify-content: center;
}

.key-input :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 10.5px;
  line-height: 1.6;
}

.vault-hint {
  padding: 10px 12px;
  border-radius: 8px;
  background: #f6fbfa;
  border: 1px solid #e3f0ed;
  color: #789187;
  font-size: 9.5px;
  line-height: 1.6;
}
</style>
