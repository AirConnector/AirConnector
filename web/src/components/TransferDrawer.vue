<script setup lang="ts">
import { computed } from 'vue'
import { NButton, NCard, NIcon, NProgress } from 'naive-ui'
import { Archive, ArrowDownToLine, ArrowUpFromLine, Server, Trash2, X } from 'lucide-vue-next'
import { useTransferStore } from '@/stores/transferQueue'
import { formatBytes, formatPercent } from '@/utils/format'
import type { TransferTask } from '@/types'

const props = defineProps<{ modelValue: boolean; hostId: number }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()
const transfers = useTransferStore()
const tasks = computed(() => transfers.tasksForHost(props.hostId))
const activeCount = computed(() => tasks.value.filter((task) => ['queued', 'uploading', 'downloading', 'transferring'].includes(task.status)).length)
const finished = computed(() => tasks.value.filter((task) => ['done', 'error', 'canceled'].includes(task.status)).length)
const statusLabels: Record<string, string> = { queued: '等待中', uploading: '上传中', downloading: '下载中', transferring: '传输中', done: '已完成', error: '失败', canceled: '已取消' }
function progress(task: TransferTask): number {
  if (task.status === 'done') return 100
  return formatPercent(task.loaded, task.total)
}
function isFinished(task: TransferTask): boolean { return ['done', 'error', 'canceled'].includes(task.status) }
function taskIcon(task: TransferTask) {
  if (task.direction === 'server') return Server
  if (task.direction === 'archive') return Archive
  return task.direction === 'upload' ? ArrowUpFromLine : ArrowDownToLine
}
function directionLabel(task: TransferTask) {
  if (task.direction === 'server') return '跨服直传'
  if (task.direction === 'archive') return '打包下载'
  return task.direction === 'upload' ? '上传' : '下载'
}
function progressStatus(task: TransferTask) {
  if (task.status === 'error') return 'error'
  if (task.status === 'done') return 'success'
  if (task.status === 'canceled') return 'warning'
  return 'default'
}
</script>

<template>
  <Transition name="transfer-panel">
    <NCard v-if="modelValue" class="transfer-drawer" :bordered="false" size="small" content-style="padding: 0; min-height: 0; overflow: hidden;">
      <header class="transfer-head">
        <div class="transfer-title">
          <span class="transfer-mark"><NIcon :size="17"><ArrowUpFromLine /></NIcon></span>
          <div><h4>传输队列</h4><p>{{ activeCount ? `${activeCount} 个任务进行中` : tasks.length ? `${tasks.length} 个任务 · ${finished} 个已结束` : '暂无传输任务' }}</p></div>
        </div>
        <div class="transfer-head-actions">
          <NButton v-if="finished" size="small" quaternary @click="transfers.clearFinished(hostId)">清除已完成</NButton>
          <NButton size="small" quaternary circle aria-label="关闭" @click="emit('update:modelValue', false)"><template #icon><NIcon><X /></NIcon></template></NButton>
        </div>
      </header>
      <div class="transfer-list">
        <div v-if="!tasks.length" class="transfer-empty">
          <div class="empty-tray"><NIcon><ArrowDownToLine /></NIcon><NIcon><ArrowUpFromLine /></NIcon></div>
          <strong>还没有传输任务</strong><p>拖入文件或文件夹，上传与下载进度会显示在这里。</p>
        </div>
        <article v-for="task in tasks" v-else :key="task.id" class="transfer-item" :class="task.status">
          <div class="task-icon"><NIcon :size="15"><component :is="taskIcon(task)" /></NIcon></div>
          <div class="task-main">
            <div class="task-top"><span class="task-name" :title="task.name">{{ task.name }}</span><span class="task-status">{{ statusLabels[task.status] }}</span></div>
            <div class="task-progress">
              <NProgress type="line" :percentage="progress(task)" :show-indicator="false" :height="4" :border-radius="4" :status="progressStatus(task)" processing />
              <span class="progress-value mono">{{ progress(task) }}%</span>
            </div>
            <div class="task-meta">
              <span class="direction"><template v-if="task.direction === 'server'">跨服直传 · {{ task.hostName }} → {{ task.destHostName }}</template><template v-else>{{ directionLabel(task) }} · {{ task.hostName }}</template></span>
              <span class="task-size mono">{{ formatBytes(task.loaded) }} / {{ formatBytes(task.total) }}</span>
            </div>
            <div v-if="task.error" class="task-error" :title="task.error">{{ task.error }}</div>
          </div>
          <div class="task-actions">
            <NButton v-if="!isFinished(task)" size="small" quaternary circle class="task-action cancel" title="取消传输" @click="transfers.cancel(task.id)"><template #icon><NIcon><X /></NIcon></template></NButton>
            <NButton v-else size="small" quaternary circle class="task-action" title="移除记录" @click="transfers.removeTask(task.id)"><template #icon><NIcon><Trash2 /></NIcon></template></NButton>
          </div>
        </article>
      </div>
      <footer class="transfer-foot"><span><i :class="{ active: activeCount }" /> 最多 3 个并发任务</span><span class="mono">SFTP STREAM</span></footer>
    </NCard>
  </Transition>
</template>

<style scoped>
.transfer-drawer { position: absolute; z-index: 30; right: 12px; bottom: 39px; width: min(430px, calc(100% - 24px)); max-height: min(440px, calc(100% - 70px)); border: 1px solid var(--ac-border); border-radius: 12px; background: var(--ac-panel); color: var(--ac-text); box-shadow: 0 24px 60px var(--ac-panel-inset); overflow: hidden; }
.transfer-head { padding: 8px 10px; display: flex; align-items: center; justify-content: space-between; border-bottom: 1px solid var(--ac-border-soft); }
.transfer-title { display: flex; align-items: center; gap: 9px; }
.transfer-mark { width: 31px; height: 31px; border-radius: 8px; display: inline-flex; align-items: center; justify-content: center; background: var(--ac-panel-raised); border: 1px solid var(--ac-border); color: var(--ac-primary); }
.transfer-title h4 { margin: 0; font-size: 12px; font-weight: 650; }
.transfer-title p { margin: 3px 0 0; color: var(--ac-text-muted); font-size: 8.5px; }
.transfer-head-actions { display: flex; align-items: center; gap: 5px; }
.transfer-list { max-height: 330px; overflow-y: auto; }
.transfer-item { display: flex; align-items: flex-start; gap: 9px; padding: 11px 13px; border-bottom: 1px solid var(--ac-border-soft); }
.task-icon { width: 26px; height: 26px; flex: 0 0 26px; display: flex; align-items: center; justify-content: center; border-radius: 6px; background: var(--ac-panel-raised); color: var(--ac-primary); margin-top: 1px; }
.transfer-item.error .task-icon { color: var(--ac-error); }
.transfer-item.canceled .task-icon { color: var(--ac-text-muted); }
.task-main { flex: 1; min-width: 0; }
.task-top { display: flex; align-items: center; gap: 7px; }
.task-name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text); font-size: 10.5px; font-weight: 550; }
.task-status { flex: 0 0 auto; color: var(--ac-text-muted); font-size: 8px; }
.transfer-item.done .task-status { color: var(--ac-success); }
.transfer-item.error .task-status { color: var(--ac-error); }
.task-progress { display: flex; align-items: center; gap: 8px; margin-top: 6px; }
.task-progress :deep(.n-progress) { flex: 1; }
.progress-value { flex: 0 0 34px; text-align: right; color: var(--ac-text-muted); font-size: 8px; }
.task-meta { display: flex; align-items: center; gap: 8px; margin-top: 4px; color: var(--ac-text-muted); font-size: 7.5px; }
.direction { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.task-size { flex: 0 0 auto; }
.task-error { margin-top: 5px; color: var(--ac-error); font-size: 8px; line-height: 1.5; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.task-actions { flex: 0 0 auto; }
.task-action.cancel:hover { color: var(--ac-error); }
.transfer-empty { padding: 32px 16px 34px; text-align: center; }
.empty-tray { display: inline-flex; gap: 7px; margin-bottom: 10px; color: var(--ac-text-muted); font-size: 20px; }
.transfer-empty strong { display: block; color: var(--ac-text-secondary); font-size: 10.5px; font-weight: 600; }
.transfer-empty p { margin: 5px 0 0; color: var(--ac-text-muted); font-size: 8.5px; }
.transfer-foot { height: 30px; padding: 0 13px; display: flex; align-items: center; justify-content: space-between; border-top: 1px solid var(--ac-border-soft); color: var(--ac-text-muted); font-size: 7.5px; }
.transfer-foot span:first-child { display: flex; align-items: center; gap: 5px; }
.transfer-foot i { width: 4px; height: 4px; border-radius: 50%; background: var(--ac-text-muted); }
.transfer-foot i.active { background: var(--ac-success); }
.transfer-panel-enter-active, .transfer-panel-leave-active { transition: opacity 0.18s ease, transform 0.18s ease; }
.transfer-panel-enter-from, .transfer-panel-leave-to { opacity: 0; transform: translateY(8px) scale(0.985); }
</style>
