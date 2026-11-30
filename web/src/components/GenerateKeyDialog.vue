<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { CopyDocument, Key } from '@element-plus/icons-vue'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { copyText } from '@/utils/clipboard'
import type { Credential } from '@/types'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  created: [credential: Credential]
}>()
const form = reactive({ name: '', passphrase: '' })
const generating = ref(false)
const publicKey = ref('')
const created = ref<Credential | null>(null)

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    form.name = ''
    form.passphrase = ''
    publicKey.value = ''
    created.value = null
  },
)

async function generate() {
  generating.value = true
  try {
    const result = await credentialsApi.generateKey(form.name.trim(), form.passphrase)
    created.value = result.credential
    publicKey.value = result.public_key
    emit('created', result.credential)
    ElMessage.success('Ed25519 密钥已生成并保存到凭据库')
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    generating.value = false
  }
}

async function copyPublicKey() {
  if (await copyText(publicKey.value)) ElMessage.success('公钥已复制')
  else ElMessage.error('复制失败，请手动选择复制')
}

function close() {
  emit('update:modelValue', false)
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="生成 Ed25519 密钥"
    width="620px"
    append-to-body
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="key-hero">
      <span class="key-icon"><el-icon><Key /></el-icon></span>
      <div>
        <strong>服务端生成 OpenSSH 密钥对</strong>
        <p>私钥直接使用 AES-256-GCM 加密存入凭据库；公钥可复制后手工追加，也可在主机上使用一键部署。</p>
      </div>
    </div>

    <el-form label-position="top">
      <el-form-item label="凭据名称">
        <el-input v-model="form.name" :disabled="Boolean(publicKey)" placeholder="留空自动生成名称" maxlength="120" />
      </el-form-item>
      <el-form-item label="私钥口令（可选）">
        <el-input
          v-model="form.passphrase"
          type="password"
          show-password
          :disabled="Boolean(publicKey)"
          placeholder="为空表示私钥不加密"
        />
      </el-form-item>
    </el-form>

    <div v-if="publicKey" class="public-key-box">
      <div class="public-key-head">
        <span>PUBLIC KEY</span>
        <button type="button" @click="copyPublicKey"><el-icon><CopyDocument /></el-icon>复制公钥</button>
      </div>
      <code>{{ publicKey }}</code>
    </div>

    <template #footer>
      <el-button v-if="publicKey" type="primary" @click="close">完成</el-button>
      <template v-else>
        <el-button @click="close">取消</el-button>
        <el-button type="primary" :loading="generating" @click="generate">生成并保存</el-button>
      </template>
    </template>
  </el-dialog>
</template>

<style scoped>
.key-hero {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  margin-bottom: 18px;
  padding: 13px 14px;
  border-radius: 10px;
  border: 1px solid #e2f0ec;
  background: #f5fbfa;
}

.key-icon {
  width: 34px;
  height: 34px;
  flex: 0 0 34px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  background: #e8f6f2;
  color: #178b77;
  font-size: 15px;
}

.key-hero strong {
  color: #3d5e57;
  font-size: 11.5px;
  font-weight: 650;
}

.key-hero p {
  margin: 4px 0 0;
  color: #849b95;
  font-size: 9.5px;
  line-height: 1.6;
}

.public-key-box {
  border-radius: 9px;
  border: 1px solid #183244;
  background: #0a1725;
  overflow: hidden;
}

.public-key-head {
  height: 31px;
  padding: 0 11px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid #183244;
  color: #54778b;
  font-family: var(--font-mono);
  font-size: 7px;
  letter-spacing: 0.08em;
}

.public-key-head button {
  height: 22px;
  padding: 0 7px;
  display: inline-flex;
  align-items: center;
  gap: 3px;
  border: 1px solid #21465a;
  border-radius: 4px;
  background: #102838;
  color: #76a0b3;
  font-size: 7.5px;
  cursor: pointer;
}

.public-key-box code {
  display: block;
  padding: 12px;
  color: #a9d6cd;
  font-family: var(--font-mono);
  font-size: 9px;
  line-height: 1.7;
  word-break: break-all;
}
</style>
