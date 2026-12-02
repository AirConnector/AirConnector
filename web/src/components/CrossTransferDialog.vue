<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { NButton, NForm, NFormItem, NIcon, NInput, NModal, NSelect } from 'naive-ui'
import { ArrowRight, Link2 } from 'lucide-vue-next'
import { message } from '@/utils/naiveApi'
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

const hostOptions = computed(() => hosts.value.map((item) => ({
  label: `${item.name} · ${item.username}@${item.host}`,
  value: item.id,
})))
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
      message.error(apiError(error))
    } finally {
      loadingHosts.value = false
    }
  },
)

async function start() {
  if (!props.entry || !destHost.value) return
  if (!form.destDir.trim().startsWith('/')) {
    message.warning('目标目录必须是绝对路径')
    return
  }
  starting.value = true
  try {
    await transfer.enqueueServerTransfer(props.host, destHost.value, props.entry.path, form.destDir.trim())
    message.success('跨服传输任务已创建')
    emit('started')
    emit('update:modelValue', false)
  } catch (error) {
    message.error(apiError(error))
  } finally {
    starting.value = false
  }
}
</script>

<template>
  <NModal
    :show="modelValue"
    preset="card"
    size="small"
    title="跨服务器直传"
    :bordered="false"
    style="width: 540px"
    @update:show="emit('update:modelValue', $event)"
  >
    <div class="transfer-flow">
      <div class="endpoint-card source">
        <span class="endpoint-label">SOURCE</span>
        <strong>{{ host.name }}</strong>
        <code>{{ entry?.path }}</code>
      </div>
      <span class="flow-arrow"><NIcon :size="15"><ArrowRight /></NIcon></span>
      <div class="endpoint-card target">
        <span class="endpoint-label">DESTINATION</span>
        <strong>{{ destHost?.name || '选择目标主机' }}</strong>
        <code>{{ form.destDir || '/tmp' }}</code>
      </div>
    </div>

    <NForm label-placement="top" size="small" class="transfer-form">
      <NFormItem label="目标主机">
        <NSelect v-model:value="form.destHostId" :options="hostOptions" :loading="loadingHosts" filterable placeholder="选择目标主机" />
      </NFormItem>
      <NFormItem label="目标目录">
        <NInput v-model:value="form.destDir" placeholder="/home/user" class="mono-input">
          <template #prefix><NIcon :size="15"><Link2 /></NIcon></template>
        </NInput>
      </NFormItem>
    </NForm>

    <div class="transfer-note">
      <strong>{{ sourceName }}</strong>
      <span v-if="entry?.is_dir">将递归同步整个目录，数据通过服务端 SFTP 直接传输，不经过浏览器或本机磁盘。</span>
      <span v-else>文件将在目标目录中保留原文件名，数据不经过浏览器或本机磁盘。</span>
    </div>

    <template #footer>
      <NButton size="small" @click="emit('update:modelValue', false)">取消</NButton>
      <NButton size="small" type="primary" :loading="starting" :disabled="!destHost" @click="start">开始传输</NButton>
    </template>
  </NModal>
</template>

<style scoped>
.transfer-flow { display: grid; grid-template-columns: 1fr 28px 1fr; align-items: center; gap: 7px; margin-bottom: 18px; }
.endpoint-card { min-width: 0; padding: 11px 12px; border-radius: 9px; border: 1px solid var(--ac-border); background: var(--ac-panel-inset); }
.endpoint-card.target { background: var(--ac-panel-raised); }
.endpoint-label { display: block; color: var(--ac-text-muted); font-family: var(--font-mono, monospace); font-size: 6.5px; letter-spacing: 0.09em; }
.endpoint-card strong { display: block; margin-top: 4px; color: var(--ac-text); font-size: 10.5px; font-weight: 650; }
.endpoint-card.target strong { color: var(--ac-primary); }
.endpoint-card code {
  display: block;
  margin-top: 4px;
  color: var(--ac-text-muted);
  font-family: var(--font-mono, monospace);
  font-size: 7.5px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.flow-arrow { color: var(--ac-text-muted); text-align: center; }
.mono-input { font-family: var(--font-mono, monospace); font-size: 11px; }
.transfer-note {
  padding: 11px 13px;
  border-radius: 8px;
  border: 1px solid var(--ac-border-soft);
  background: var(--ac-panel-inset);
  color: var(--ac-text-secondary);
  font-size: 9px;
  line-height: 1.6;
}
.transfer-note strong { display: block; margin-bottom: 2px; color: var(--ac-text); font-family: var(--font-mono, monospace); font-size: 9px; }
</style>
