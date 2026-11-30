<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Connection, Right } from '@element-plus/icons-vue'
import { hostsApi } from '@/api/hosts'
import { apiError } from '@/api/client'
import { useTransferStore } from '@/stores/transferQueue'
import type { Host, SFTPEntry } from '@/types'

const props = defineProps<{
  modelValue: boolean
  host: Host
  entry: SFTPEntry | null
  currentPath: string
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  started: [void]
}>()

const transfer = useTransferStore()
const hosts = ref<Host[]>([])
const loadingHosts = ref(false)
const starting = ref(false)
const form = reactive({ destHostId: 0, destDir: '/tmp' })

const destHost = computed(() => hosts.value.find((host) => host.id === form.destHostId) || null)
const sourceName = computed(() => props.entry?.name || '')

watch(
  () => props.modelValue,
  async (open) => {
    if (!open) return
    loadingHosts.value = true
    try {
      hosts.value = await hostsApi.list()
      const candidates = hosts.value.filter((host) => host.id !== props.host.id)
      form.destHostId = candidates[0]?.id || props.host.id
      form.destDir = form.destHostId === props.host.id ? (props.currentPath || '/tmp') : '/tmp'
    } catch (error) {
      ElMessage.error(apiError(error))
    } finally {
      loadingHosts.value = false
    }
  },
)

async function start() {
  if (!props.entry || !destHost.value) return
  if (!form.destDir.trim().startsWith('/')) {
    ElMessage.warning('目标目录必须是绝对路径')
    return
  }
  starting.value = true
  try {
    await transfer.enqueueServerTransfer(props.host, destHost.value, props.entry.path, form.destDir.trim())
    ElMessage.success('跨服传输任务已创建')
    emit('started')
    emit('update:modelValue', false)
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    starting.value = false
  }
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="跨服务器直传"
    width="540px"
    append-to-body
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="transfer-flow">
      <div class="endpoint-card source">
        <span class="endpoint-label">SOURCE</span>
        <strong>{{ host.name }}</strong>
        <code>{{ entry?.path }}</code>
      </div>
      <span class="flow-arrow"><el-icon><Right /></el-icon></span>
      <div class="endpoint-card target">
        <span class="endpoint-label">DESTINATION</span>
        <strong>{{ destHost?.name || '选择目标主机' }}</strong>
        <code>{{ form.destDir || '/tmp' }}</code>
      </div>
    </div>

    <el-form label-position="top" class="transfer-form">
      <el-form-item label="目标主机">
        <el-select v-model="form.destHostId" :loading="loadingHosts" filterable placeholder="选择目标主机">
          <el-option v-for="item in hosts" :key="item.id" :label="`${item.name} · ${item.username}@${item.host}`" :value="item.id" />
        </el-select>
      </el-form-item>
      <el-form-item label="目标目录">
        <el-input v-model="form.destDir" placeholder="/home/user" class="mono-input">
          <template #prefix><el-icon><Connection /></el-icon></template>
        </el-input>
      </el-form-item>
    </el-form>

    <div class="transfer-note">
      <strong>{{ sourceName }}</strong>
      <span v-if="entry?.is_dir">将递归同步整个目录，数据通过服务端 SFTP 直接传输，不经过浏览器或本机磁盘。</span>
      <span v-else>文件将在目标目录中保留原文件名，数据不经过浏览器或本机磁盘。</span>
    </div>

    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="starting" :disabled="!destHost" @click="start">开始传输</el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.transfer-flow {
  display: grid;
  grid-template-columns: 1fr 28px 1fr;
  align-items: center;
  gap: 7px;
  margin-bottom: 18px;
}

.endpoint-card {
  min-width: 0;
  padding: 11px 12px;
  border-radius: 9px;
  border: 1px solid #e3edeb;
  background: #f7fbfa;
}

.endpoint-card.target {
  border-color: #e5e9f6;
  background: #f8f9fd;
}

.endpoint-label {
  display: block;
  color: #9aada7;
  font-family: var(--font-mono);
  font-size: 6.5px;
  letter-spacing: 0.09em;
}

.endpoint-card strong {
  display: block;
  margin-top: 4px;
  color: #3c5c55;
  font-size: 10.5px;
  font-weight: 650;
}

.endpoint-card.target strong {
  color: #4f5c82;
}

.endpoint-card code {
  display: block;
  margin-top: 4px;
  color: #92a49f;
  font-family: var(--font-mono);
  font-size: 7.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.flow-arrow {
  color: #aab8c3;
  font-size: 13px;
  text-align: center;
}

.transfer-form :deep(.el-form-item) {
  margin-bottom: 14px;
}

.mono-input :deep(.el-input__inner) {
  font-family: var(--font-mono);
  font-size: 11px;
}

.transfer-note {
  padding: 11px 13px;
  border-radius: 8px;
  border: 1px solid #edf1f5;
  background: #fbfcfd;
  color: #8b9aa7;
  font-size: 9px;
  line-height: 1.6;
}

.transfer-note strong {
  display: block;
  margin-bottom: 2px;
  color: #5c7080;
  font-family: var(--font-mono);
  font-size: 9px;
}
</style>
