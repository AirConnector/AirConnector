<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { CopyDocument, Key, MagicStick } from '@element-plus/icons-vue'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { copyText } from '@/utils/clipboard'
import type { Credential, Host } from '@/types'

const props = defineProps<{
  modelValue: boolean
  host: Host | null
  credentials: Credential[]
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  deployed: []
}>()

const saving = ref(false)
const publicKey = ref('')
const form = reactive({
  mode: 'existing' as 'existing' | 'generate',
  credentialId: 0,
  credentialName: '',
  switchHost: true,
})
const keyCredentials = computed(() => props.credentials.filter((item) => item.auth_type === 'key'))
const canDeploy = computed(() => props.host?.auth_type === 'password')

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    publicKey.value = ''
    form.mode = keyCredentials.value.length ? 'existing' : 'generate'
    form.credentialId = keyCredentials.value[0]?.id || 0
    form.credentialName = props.host ? `${props.host.name}-ed25519` : ''
    form.switchHost = true
  },
)

async function deploy() {
  if (!props.host) return
  saving.value = true
  publicKey.value = ''
  try {
    const result = await credentialsApi.deployKey(props.host.id, {
      credential_id: form.mode === 'existing' ? form.credentialId : null,
      credential_name: form.credentialName.trim() || undefined,
      switch_host: form.switchHost,
    })
    publicKey.value = result.public_key
    ElMessage.success(result.message)
    emit('deployed')
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    saving.value = false
  }
}

async function copyKey() {
  if (await copyText(publicKey.value)) ElMessage.success('公钥已复制')
  else ElMessage.error('复制失败')
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="一键部署 SSH 公钥"
    width="600px"
    append-to-body
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="deploy-host">
      <span class="host-key"><el-icon><Key /></el-icon></span>
      <div>
        <strong>{{ host?.name }}</strong>
        <p>使用当前密码凭据连接目标主机，将公钥追加到 ~/.ssh/authorized_keys，并验证密钥登录。</p>
      </div>
    </div>

    <el-alert v-if="!canDeploy" type="warning" :closable="false" show-icon title="该主机当前不是密码认证，无法执行一键部署" />

    <el-form v-else label-position="top">
      <el-form-item label="目标密钥凭据">
        <div class="mode-options">
          <label :class="{ active: form.mode === 'existing' }" :class-disabled="!keyCredentials.length">
            <input v-model="form.mode" type="radio" value="existing" :disabled="!keyCredentials.length" />
            <span>使用凭据库已有密钥</span>
          </label>
          <label :class="{ active: form.mode === 'generate' }">
            <input v-model="form.mode" type="radio" value="generate" />
            <span><el-icon><MagicStick /></el-icon>自动生成 Ed25519</span>
          </label>
        </div>
      </el-form-item>

      <el-form-item v-if="form.mode === 'existing'" label="选择密钥">
        <el-select v-model="form.credentialId" placeholder="选择密钥凭据" style="width: 100%">
          <el-option v-for="item in keyCredentials" :key="item.id" :label="item.name" :value="item.id" />
        </el-select>
      </el-form-item>
      <el-form-item v-else label="新凭据名称">
        <el-input v-model="form.credentialName" placeholder="自动生成名称" maxlength="120" />
      </el-form-item>

      <el-checkbox v-model="form.switchHost">部署并验证成功后，将主机认证方式切换为该密钥</el-checkbox>
    </el-form>

    <div v-if="publicKey" class="deployed-key">
      <div class="deployed-head">
        <span>PUBLIC KEY</span>
        <button type="button" @click="copyKey"><el-icon><CopyDocument /></el-icon>复制</button>
      </div>
      <code>{{ publicKey }}</code>
    </div>

    <template #footer>
      <el-button @click="emit('update:modelValue', false)">关闭</el-button>
      <el-button v-if="canDeploy && !publicKey" type="primary" :loading="saving" @click="deploy">部署公钥</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.deploy-host {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  margin-bottom: 16px;
  padding: 12px;
  border-radius: 9px;
  border: 1px solid #e1edea;
  background: #f6fbfa;
}

.host-key {
  width: 31px;
  height: 31px;
  flex: 0 0 31px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 7px;
  background: #e6f4f1;
  color: #208d79;
  font-size: 14px;
}

.deploy-host strong {
  color: #405c56;
  font-size: 11px;
  font-weight: 650;
}

.deploy-host p {
  margin: 4px 0 0;
  color: #8da29c;
  font-size: 9px;
  line-height: 1.6;
}

.mode-options {
  display: flex;
  gap: 8px;
}

.mode-options label {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 9px;
  border: 1px solid #e2eaf0;
  border-radius: 7px;
  color: #6e8192;
  font-size: 9.5px;
  cursor: pointer;
}

.mode-options label.active {
  border-color: #bfe2db;
  background: #f5fbf9;
  color: #398174;
}

.mode-options input {
  accent-color: var(--teal);
}

.deployed-key {
  margin-top: 14px;
  border-radius: 8px;
  border: 1px solid #183244;
  background: #0a1725;
  overflow: hidden;
}

.deployed-head {
  height: 28px;
  padding: 0 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid #183244;
  color: #58798d;
  font-family: var(--font-mono);
  font-size: 7px;
}

.deployed-head button {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  border: 0;
  background: transparent;
  color: #69a99d;
  font-size: 7.5px;
  cursor: pointer;
}

.deployed-key code {
  display: block;
  padding: 10px;
  color: #a8d8cf;
  font-family: var(--font-mono);
  font-size: 8.5px;
  line-height: 1.7;
  word-break: break-all;
}
</style>
