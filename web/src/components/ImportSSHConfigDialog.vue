<script setup lang="ts">
import { computed, h, ref, watch } from 'vue'
import {
  NButton,
  NCheckbox,
  NDataTable,
  NIcon,
  NInput,
  NInputNumber,
  NModal,
  NSelect,
  NSpace,
  type DataTableColumns,
} from 'naive-ui'
import { Files, Upload } from 'lucide-vue-next'
import { hostsApi } from '@/api/hosts'
import { apiError } from '@/api/client'
import { message } from '@/utils/naiveApi'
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
const groupOptions = computed(() => props.groups.map((group) => ({ label: group, value: group })))
const credentialOptions = computed(() => props.credentials.map((credential) => ({
  label: `${credential.name} · ${credential.auth_type === 'key' ? '密钥' : '密码'}`,
  value: credential.id,
})))
const columns: DataTableColumns<PreviewRow> = [
  {
    key: 'selected', width: 42,
    render: (row) => h(NCheckbox, { checked: row.selected, 'onUpdate:checked': (value: boolean) => { row.selected = value } }),
  },
  {
    title: 'Host', key: 'name', width: 150,
    render: (row) => h(NInput, { value: row.name, size: 'small', 'onUpdate:value': (value: string) => { row.name = value } }),
  },
  {
    title: '主机地址', key: 'host', minWidth: 190,
    render: (row) => h(NInput, { value: row.host, size: 'small', class: 'mono', 'onUpdate:value': (value: string) => { row.host = value } }),
  },
  {
    title: '端口', key: 'port', width: 90,
    render: (row) => h(NInputNumber, {
      value: row.port, size: 'small', min: 1, max: 65535, showButton: false, class: 'mono full-width',
      'onUpdate:value': (value: number | null) => { row.port = value || 22 },
    }),
  },
  {
    title: 'SSH 用户', key: 'username', width: 150,
    render: (row) => h(NInput, { value: row.username, size: 'small', placeholder: '必填', 'onUpdate:value': (value: string) => { row.username = value } }),
  },
]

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
    message.warning('请粘贴 SSH config 内容')
    return
  }
  parsing.value = true
  try {
    const parsed = await hostsApi.importSSHConfig(content.value)
    rows.value = parsed.map((host) => ({ ...host, selected: true }))
    if (!rows.value.length) {
      message.warning('没有解析到可导入的 Host')
      return
    }
    step.value = 2
  } catch (error) {
    message.error(apiError(error))
  } finally {
    parsing.value = false
  }
}

function readFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  if (file.size > 1024 * 1024) {
    message.warning('配置文件不能超过 1 MB')
    return
  }
  const reader = new FileReader()
  reader.onload = () => {
    content.value = String(reader.result || '')
    message.success('配置文件已载入')
  }
  reader.readAsText(file)
  input.value = ''
}

async function importHosts() {
  const selected = rows.value.filter((row) => row.selected)
  if (!selected.length) return
  if (!selectedCredential.value) {
    message.warning('请先在凭据库创建并选择认证凭据')
    return
  }
  if (selected.some((row) => !row.username.trim())) {
    message.warning('请为每台主机填写 SSH 用户')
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
    message.success(`成功导入 ${success} 台主机${failed ? `，${failed} 台失败` : ''}`)
    emit('imported')
    emit('update:modelValue', false)
  } else {
    message.error('导入失败，请检查主机地址或名称是否合法')
  }
}
</script>

<template>
  <NModal
    :show="modelValue"
    preset="card"
    size="small"
    title="导入 SSH Config"
    class="import-modal"
    @update:show="emit('update:modelValue', $event)"
  >
    <div class="import-steps">
      <span :class="{ active: step === 1, done: step === 2 }"><i>1</i>粘贴配置</span>
      <b />
      <span :class="{ active: step === 2 }"><i>2</i>预览并导入</span>
    </div>

    <template v-if="step === 1">
      <NInput
        v-model:value="content"
        size="small"
        type="textarea"
        :rows="14"
        class="config-input"
        spellcheck="false"
        placeholder="Host web1&#10;  HostName 10.0.0.10&#10;  Port 22&#10;  User deploy"
      />
      <div class="import-toolbar">
        <NButton size="small" @click="fileInput?.click()"><template #icon><NIcon><Upload /></NIcon></template>上传 config 文件</NButton>
        <span>跳过包含 * 或 ? 的 Host；仅解析 HostName / Port / User</span>
      </div>
      <input ref="fileInput" type="file" hidden @change="readFile" />
    </template>

    <template v-else>
      <div class="batch-settings">
        <div>
          <span>统一分组</span>
          <NSelect v-model:value="groupName" size="small" :options="groupOptions" filterable tag />
        </div>
        <div>
          <span>统一认证凭据</span>
          <NSelect v-model:value="credentialId" size="small" :options="credentialOptions" placeholder="选择凭据库凭据" />
        </div>
        <div class="credential-required" :class="{ ready: selectedCredential }">
          <NIcon :size="14"><Files /></NIcon>
          <span>{{ selectedCredential ? `认证方式：${selectedCredential.auth_type}` : '请先在凭据库创建凭据' }}</span>
        </div>
      </div>

      <NDataTable size="small" :columns="columns" :data="rows" max-height="390" :scroll-x="572" class="preview-table" />
    </template>

    <template #footer>
      <NSpace justify="end" :size="8">
        <NButton size="small" @click="emit('update:modelValue', false)">取消</NButton>
        <NButton v-if="step === 2" size="small" @click="step = 1">返回</NButton>
        <NButton v-if="step === 1" size="small" type="primary" :loading="parsing" @click="parse">解析预览</NButton>
        <NButton v-else size="small" type="primary" :loading="importing" :disabled="!selectedCount || !selectedCredential" @click="importHosts">
          导入 {{ selectedCount }} 台主机
        </NButton>
      </NSpace>
    </template>
  </NModal>
</template>

<style scoped>
.import-modal { width: 820px; max-width: calc(100vw - 32px); margin-top: 4vh; }
.import-steps { display: flex; align-items: center; gap: 10px; margin-bottom: 16px; }
.import-steps span { display: flex; align-items: center; gap: 6px; color: var(--ac-text-muted); font-size: 9.5px; }
.import-steps span i { width: 20px; height: 20px; display: inline-flex; align-items: center; justify-content: center; border-radius: 50%; background: var(--ac-panel-raised); font-family: var(--font-mono, monospace); font-size: 8px; font-style: normal; }
.import-steps span.active { color: var(--ac-primary); }
.import-steps span.active i { background: var(--ac-panel-raised); color: var(--ac-primary); }
.import-steps span.done i { background: var(--ac-primary); color: var(--ac-canvas); }
.import-steps b { flex: 1; height: 1px; background: var(--ac-border); }
.config-input :deep(textarea) { font-family: var(--font-mono, monospace); font-size: 10.5px; line-height: 1.7; background: var(--ac-canvas); }
.import-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-top: 10px; color: var(--ac-text-secondary); font-size: 8.5px; }
.batch-settings { display: grid; grid-template-columns: 1fr 1.35fr 1fr; gap: 10px; align-items: end; margin-bottom: 14px; padding: 12px; border-radius: 8px; border: 1px solid var(--ac-border); background: var(--ac-panel-raised); }
.batch-settings > div > span { display: block; margin-bottom: 5px; color: var(--ac-text-secondary); font-size: 8.5px; }
.credential-required { height: 30px; display: flex; align-items: center; gap: 5px; padding: 0 9px; border-radius: 6px; background: var(--ac-panel); color: var(--ac-warning); font-size: 8.5px; }
.credential-required.ready { color: var(--ac-success); }
.credential-required > span { margin: 0; color: inherit; }
.preview-table { border: 1px solid var(--ac-border); border-radius: 8px; }
.full-width { width: 100%; }
.mono { font-family: var(--font-mono, monospace); }
@media (max-width: 700px) { .batch-settings { grid-template-columns: 1fr; align-items: stretch; } }
</style>
