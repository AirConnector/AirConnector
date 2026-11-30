<script setup lang="ts">
import { computed } from 'vue'
import { Box, Close, Connection, Delete, Download, Upload } from '@element-plus/icons-vue'
import { useTransferStore } from '@/stores/transferQueue'
import { formatBytes, formatPercent } from '@/utils/format'
import type { TransferTask } from '@/types'

const props = defineProps<{
  modelValue: boolean
  hostId: number
}>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()
const transfers = useTransferStore()

const tasks = computed(() => transfers.tasksForHost(props.hostId))
const activeCount = computed(
  () => tasks.value.filter((task) => ['queued', 'uploading', 'downloading', 'transferring'].includes(task.status)).length,
)
const finished = computed(() => tasks.value.filter((task) => ['done', 'error', 'canceled'].includes(task.status)).length)

const statusLabels: Record<string, string> = {
  queued: '等待中',
  uploading: '上传中',
  downloading: '下载中',
  transferring: '传输中',
  done: '已完成',
  error: '失败',
  canceled: '已取消',
}

function progress(task: TransferTask): number {
  if (task.status === 'done') return 100
  return formatPercent(task.loaded, task.total)
}

function isActive(task: TransferTask): boolean {
  return ['uploading', 'downloading', 'transferring'].includes(task.status)
}

function isFinished(task: TransferTask): boolean {
  return ['done', 'error', 'canceled'].includes(task.status)
}

function taskIcon(task: TransferTask) {
  if (task.direction === 'server') return Connection
  if (task.direction === 'archive') return Box
  return task.direction === 'upload' ? Upload : Download
}

function directionLabel(task: TransferTask) {
  if (task.direction === 'server') return '跨服直传'
  if (task.direction === 'archive') return '打包下载'
  return task.direction === 'upload' ? '上传' : '下载'
}
</script>

<template>
  <Transition name="transfer-panel">
    <section v-if="modelValue" class="transfer-drawer">
      <header class="transfer-head">
        <div class="transfer-title">
          <span class="transfer-mark"><el-icon><Upload /></el-icon></span>
          <div>
            <h4>传输队列</h4>
            <p>{{ activeCount ? `${activeCount} 个任务进行中` : tasks.length ? `${tasks.length} 个任务 · ${finished} 个已结束` : '暂无传输任务' }}</p>
          </div>
        </div>
        <div class="transfer-head-actions">
          <button v-if="finished" type="button" class="head-action" @click="transfers.clearFinished(hostId)">清除已完成</button>
          <button type="button" class="close-transfer" aria-label="关闭" @click="emit('update:modelValue', false)">
            <el-icon><Close /></el-icon>
          </button>
        </div>
      </header>

      <div class="transfer-list">
        <div v-if="!tasks.length" class="transfer-empty">
          <div class="empty-tray"><el-icon><Download /></el-icon><el-icon><Upload /></el-icon></div>
          <strong>还没有传输任务</strong>
          <p>拖入文件或文件夹，上传与下载进度会显示在这里。</p>
        </div>

        <article v-for="task in tasks" v-else :key="task.id" class="transfer-item" :class="task.status">
          <div class="task-icon">
            <el-icon><component :is="taskIcon(task)" /></el-icon>
          </div>
          <div class="task-main">
            <div class="task-top">
              <span class="task-name" :title="task.name">{{ task.name }}</span>
              <span class="task-status">{{ statusLabels[task.status] }}</span>
            </div>
            <div class="task-progress">
              <div class="progress-track">
                <span :style="{ width: `${progress(task)}%` }" />
              </div>
              <span class="progress-value mono">{{ progress(task) }}%</span>
            </div>
            <div class="task-meta">
              <span class="direction">
                <template v-if="task.direction === 'server'">跨服直传 · {{ task.hostName }} → {{ task.destHostName }}</template>
                <template v-else>{{ directionLabel(task) }} · {{ task.hostName }}</template>
              </span>
              <span class="task-size mono">{{ formatBytes(task.loaded) }} / {{ formatBytes(task.total) }}</span>
            </div>
            <div v-if="task.error" class="task-error" :title="task.error">{{ task.error }}</div>
          </div>
          <div class="task-actions">
            <button
              v-if="!isFinished(task)"
              type="button"
              class="task-action cancel"
              title="取消传输"
              @click="transfers.cancel(task.id)"
            >
              <el-icon><Close /></el-icon>
            </button>
            <button
              v-else
              type="button"
              class="task-action"
              title="移除记录"
              @click="transfers.removeTask(task.id)"
            >
              <el-icon><Delete /></el-icon>
            </button>
          </div>
        </article>
      </div>

      <footer class="transfer-foot">
        <span><i :class="{ active: activeCount }" /> 最多 3 个并发任务</span>
        <span class="mono">SFTP STREAM</span>
      </footer>
    </section>
  </Transition>
</template>

<style scoped>
.transfer-drawer {
  position: absolute;
  z-index: 30;
  right: 12px;
  bottom: 39px;
  width: min(430px, calc(100% - 24px));
  max-height: min(440px, calc(100% - 70px));
  display: flex;
  flex-direction: column;
  border-radius: 12px;
  border: 1px solid #dbe5ec;
  background: rgba(255, 255, 255, 0.98);
  box-shadow: 0 24px 60px rgba(16, 37, 56, 0.2);
  backdrop-filter: blur(16px);
  overflow: hidden;
}

.transfer-head {
  flex: 0 0 auto;
  padding: 13px 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid #edf2f5;
  background: linear-gradient(180deg, #fbfdfd, #fff);
}

.transfer-title {
  display: flex;
  align-items: center;
  gap: 9px;
}

.transfer-mark {
  width: 31px;
  height: 31px;
  border-radius: 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: #eaf7f4;
  border: 1px solid #dcefeb;
  color: var(--teal);
  font-size: 14px;
}

.transfer-title h4 {
  margin: 0;
  font-size: 12px;
  font-weight: 650;
}

.transfer-title p {
  margin: 3px 0 0;
  color: #96a5b3;
  font-size: 8.5px;
}

.transfer-head-actions {
  display: flex;
  align-items: center;
  gap: 5px;
}

.head-action {
  border: 0;
  background: transparent;
  color: #95a4b2;
  font-size: 8.5px;
  cursor: pointer;
  padding: 4px 6px;
  border-radius: 4px;
}

.head-action:hover {
  background: #f2f6f8;
  color: #657b8f;
}

.close-transfer {
  width: 24px;
  height: 24px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: #9aa9b7;
  cursor: pointer;
  font-size: 11px;
}

.close-transfer:hover {
  background: #f4e8e9;
  color: #b54b53;
}

.transfer-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.transfer-item {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  padding: 11px 13px;
  border-bottom: 1px solid #f1f5f7;
}

.task-icon {
  width: 26px;
  height: 26px;
  flex: 0 0 26px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  background: #eef8f6;
  color: #42a18f;
  font-size: 11px;
  margin-top: 1px;
}

.transfer-item.error .task-icon {
  background: #fdf1f2;
  color: #cf6068;
}

.transfer-item.canceled .task-icon {
  background: #f3f5f7;
  color: #9ba9b5;
}

.task-main {
  flex: 1;
  min-width: 0;
}

.task-top {
  display: flex;
  align-items: center;
  gap: 7px;
}

.task-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #374c60;
  font-size: 10.5px;
  font-weight: 550;
}

.task-status {
  flex: 0 0 auto;
  color: #93a2b0;
  font-size: 8px;
}

.transfer-item.done .task-status {
  color: #249b84;
}

.transfer-item.error .task-status {
  color: #c1565e;
}

.task-progress {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 6px;
}

.progress-track {
  flex: 1;
  height: 4px;
  border-radius: 4px;
  background: #edf2f5;
  overflow: hidden;
}

.progress-track span {
  display: block;
  height: 100%;
  border-radius: 4px;
  background: linear-gradient(90deg, #1bb49d, #5dcfbc);
  transition: width 0.18s linear;
}

.transfer-item.done .progress-track span {
  background: #52bfa9;
}

.transfer-item.error .progress-track span {
  background: #e08389;
}

.transfer-item.canceled .progress-track span {
  background: #c0cbd5;
}

.progress-value {
  flex: 0 0 34px;
  text-align: right;
  color: #8c9dab;
  font-size: 8px;
}

.task-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 4px;
  color: #a7b3be;
  font-size: 7.5px;
}

.direction {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.task-size {
  flex: 0 0 auto;
}

.task-error {
  margin-top: 5px;
  color: #bd555d;
  font-size: 8px;
  line-height: 1.5;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.task-actions {
  flex: 0 0 auto;
  padding-top: 1px;
}

.task-action {
  width: 22px;
  height: 22px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: #a4b1bd;
  cursor: pointer;
  font-size: 10px;
}

.task-action:hover {
  background: #f2f5f7;
  color: #60788b;
}

.task-action.cancel:hover {
  background: #fdf0f1;
  color: #c5575f;
}

.transfer-empty {
  padding: 32px 16px 34px;
  text-align: center;
}

.empty-tray {
  display: inline-flex;
  gap: 7px;
  margin-bottom: 10px;
  color: #a9c8c2;
  font-size: 20px;
}

.transfer-empty strong {
  display: block;
  color: #65798c;
  font-size: 10.5px;
  font-weight: 600;
}

.transfer-empty p {
  margin: 5px 0 0;
  color: #a5b1bd;
  font-size: 8.5px;
}

.transfer-foot {
  flex: 0 0 30px;
  padding: 0 13px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-top: 1px solid #f0f4f7;
  color: #a3afbb;
  font-size: 7.5px;
}

.transfer-foot span:first-child {
  display: flex;
  align-items: center;
  gap: 5px;
}

.transfer-foot i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #c2ccd5;
}

.transfer-foot i.active {
  background: var(--teal);
  box-shadow: 0 0 0 2px rgba(13, 157, 136, 0.1);
}

.transfer-panel-enter-active,
.transfer-panel-leave-active {
  transition:
    opacity 0.18s ease,
    transform 0.18s ease;
}

.transfer-panel-enter-from,
.transfer-panel-leave-to {
  opacity: 0;
  transform: translateY(8px) scale(0.985);
}
</style>
