<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Files, Upload } from '@element-plus/icons-vue'
import { hostsApi } from '@/api/hosts'
import { apiError } from '@/api/client'
import type { Credential, HostPayload, SSHConfigImportHost } from '@/types'

interface PreviewRow extends SSHConfigImportHost {
  selected: boolean
}

const props = defineProps<{
  modelValue: boolean
  credentials: Credential[]
  groups: string[]
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  imported: []
}>()

const step = ref<1 | 2>(1)
const content = ref('')
const parsing = ref(false)
const importing = ref(false)
const rows = ref<PreviewRow[]>([])
const groupName = ref('默认分组')
const credentialId = ref(0)
const fileInput = ref<HTMLInputElement>()
const selectedCredential = computed(() => props.credentials.find((item) => item.id === credentialId.value) || null)
const selectedCount = computed(() => rows.value.filter((row) => row.selected).length)

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    step.value = 1
    content.value = ''
    rows.value = []
    groupName.value = props.groups[0] || '默认分组'
    credentialId.value = props.credentials[0]?.id || 0
  },
)

async function parse() {
  if (!content.value.trim()) {
    ElMessage.warning('请粘贴 SSH config 内容')
    return
  }
  parsing.value = true
  try {
    const parsed = await hostsApi.importSSHConfig(content.value)
    rows.value = parsed.map((host) => ({ ...host, selected: true }))
    if (!rows.value.length) {
      ElMessage.warning('没有解析到可导入的 Host')
      return
    }
    step.value = 2
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    parsing.value = false
  }
}

function readFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  if (file.size > 1024 * 1024) {
    ElMessage.warning('配置文件不能超过 1 MB')
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    content.value = String(reader.result || '')
    ElMessage.success('配置文件已载入')
  }
  reader.readAsText(file)
  input.value = ''
}

async function importHosts() {
  const selected = rows.value.filter((row) => row.selected)
  if (!selected.length) return
  if (!selectedCredential.value) {
    ElMessage.warning('请先在凭据库创建并选择认证凭据')
    return
  }
  if (selected.some((row) => !row.username.trim())) {
    ElMessage.warning('请为每台主机填写 SSH 用户')
    return
  }
  importing.value = true
  let success = 0
  let failed = 0
  for (const row of selected) {
    const payload: HostPayload = {
      name: row.name.trim(),
      group_name: groupName.value.trim() || '默认分组',
      host: row.host.trim(),
      port: row.port || 22,
      username: row.username.trim(),
      auth_type: selectedCredential.value.auth_type,
      password: '',
      private_key: '',
      passphrase: '',
      credential_id: selectedCredential.value.id,
      os_name: '',
      os_version: '',
      remark: 'Imported from ssh config',
      persist_session: true,
    }
    try {
      await hostsApi.create(payload)
      success++
    } catch {
      failed++
    }
  }
  importing.value = false
  if (success) {
    ElMessage.success(`成功导入 ${success} 台主机${failed ? `，${failed} 台失败` : ''}`)
    emit('imported')
    emit('update:modelValue', false)
  } else {
    ElMessage.error('导入失败，请检查主机地址或名称是否合法')
  }
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="导入 SSH Config"
    width="820px"
    top="5vh"
    append-to-body
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="import-steps">
      <span :class="{ active: step === 1, done: step === 2 }"><i>1</i>粘贴配置</span>
      <b />
      <span :class="{ active: step === 2 }"><i>2</i>预览并导入</span>
    </div>

    <template v-if="step === 1">
      <el-input
        v-model="content"
        type="textarea"
        :rows="14"
        class="config-input"
        spellcheck="false"
        placeholder="Host web1&#10;  HostName 10.0.0.10&#10;  Port 22&#10;  User deploy"
      />
      <div class="import-toolbar">
        <el-button :icon="Upload" @click="fileInput?.click()">上传 config 文件</el-button>
        <span>跳过包含 * 或 ? 的 Host；仅解析 HostName / Port / User</span>
      </div>
      <input ref="fileInput" type="file" hidden @change="readFile" />
    </template>

    <template v-else>
      <div class="batch-settings">
        <div>
          <span>统一分组</span>
          <el-select v-model="groupName" filterable allow-create default-first-option style="width: 100%">
            <el-option v-for="group in groups" :key="group" :label="group" :value="group" />
          </el-select>
        </div>
        <div>
          <span>统一认证凭据</span>
          <el-select v-model="credentialId" placeholder="选择凭据库凭据" style="width: 100%">
            <el-option
              v-for="credential in credentials"
              :key="credential.id"
              :label="`${credential.name} · ${credential.auth_type === 'key' ? '密钥' : '密码'}`"
              :value="credential.id"
            />
          </el-select>
        </div>
        <div class="credential-required" :class="{ ready: selectedCredential }">
          <el-icon><Files /></el-icon>
          <span>{{ selectedCredential ? `认证方式：${selectedCredential.auth_type}` : '请先在凭据库创建凭据' }}</span>
        </div>
      </div>

      <el-table :data="rows" max-height="390" class="preview-table">
        <el-table-column width="42">
          <template #default="{ row }"><el-checkbox v-model="row.selected" /></template>
        </el-table-column>
        <el-table-column label="Host" width="150">
          <template #default="{ row }"><el-input v-model="row.name" size="small" /></template>
        </el-table-column>
        <el-table-column label="主机地址" min-width="190">
          <template #default="{ row }"><el-input v-model="row.host" size="small" /></template>
        </el-table-column>
        <el-table-column label="端口" width="90">
          <template #default="{ row }">
            <el-input-number v-model="row.port" :min="1" :max="65535" size="small" controls-position="right" style="width: 100%" />
          </template>
        </el-table-column>
        <el-table-column label="SSH 用户" width="150">
          <template #default="{ row }">
            <el-input v-model="row.username" size="small" placeholder="必填" />
          </template>
        </el-table-column>
      </el-table>
    </template>

    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button v-if="step === 2" @click="step = 1">返回</el-button>
      <el-button v-if="step === 1" type="primary" :loading="parsing" @click="parse">解析预览</el-button>
      <el-button v-else type="primary" :loading="importing" :disabled="!selectedCount || !selectedCredential" @click="importHosts">
        导入 {{ selectedCount }} 台主机
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.import-steps {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 16px;
}

.import-steps span {
  display: flex;
  align-items: center;
  gap: 6px;
  color: #9aa9b5;
  font-size: 9.5px;
}

.import-steps span i {
  width: 20px;
  height: 20px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  background: #f0f4f7;
  font-family: var(--font-mono);
  font-size: 8px;
  font-style: normal;
}

.import-steps span.active {
  color: #237e6f;
}

.import-steps span.active i {
  background: #dff4ef;
  color: #178b76;
}

.import-steps span.done i {
  background: #0d9d88;
  color: #fff;
}

.import-steps b {
  flex: 1;
  height: 1px;
  background: #e9eff3;
}

.config-input :deep(textarea) {
  font-family: var(--font-mono);
  font-size: 10.5px;
  line-height: 1.7;
  background: #fbfcfd;
}

.import-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-top: 10px;
  color: #9ba9b6;
  font-size: 8.5px;
}

.batch-settings {
  display: grid;
  grid-template-columns: 1fr 1.35fr 1fr;
  gap: 10px;
  align-items: end;
  margin-bottom: 14px;
  padding: 12px;
  border-radius: 9px;
  border: 1px solid #e8eef3;
  background: #fafcfd;
}

.batch-settings > div > span {
  display: block;
  margin-bottom: 5px;
  color: #7e8f9f;
  font-size: 8.5px;
}

.credential-required {
  height: 31px;
  display: flex;
  align-items: center;
  gap: 5px;
  padding: 0 9px;
  border-radius: 6px;
  background: #fbf5ea;
  color: #a58551;
  font-size: 8.5px;
}

.credential-required.ready {
  background: #eef8f5;
  color: #428476;
}

.preview-table {
  border: 1px solid #edf1f4;
  border-radius: 8px;
}

.preview-table :deep(.el-table__header th) {
  background: #f9fbfc;
  font-size: 8.5px;
}

.preview-table :deep(td.el-table__cell) {
  padding: 5px 0;
}

@media (max-width: 700px) {
  .batch-settings {
    grid-template-columns: 1fr;
    align-items: stretch;
  }
}
</style>
