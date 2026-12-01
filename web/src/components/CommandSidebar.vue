<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowLeft,
  ArrowRight,
  Collection,
  Cpu,
  RefreshRight,
  Search,
  Share,
  User,
  VideoPlay,
} from '@element-plus/icons-vue'
import { ElMessage } from 'element-plus'
import { commandsApi, type CommandScope } from '@/api/commands'
import { apiError } from '@/api/client'
import { osLabel, osPresets, targetLabel, versionsFor } from '@/utils/osPresets'
import type { CommandItem } from '@/types'
import CommandParamsDialog from './CommandParamsDialog.vue'
import { parseCommandTemplate } from '@/utils/commandTemplate'
import { wrapNohupCommand } from '@/utils/nohup'

const props = defineProps<{
  osName: string
  osVersion: string
  prettyName: string
  collapsed: boolean
}>()

const emit = defineEmits<{
  'update:collapsed': [value: boolean]
  execute: [content: string]
}>()

const scope = ref<CommandScope>('personal')
const commands = ref<CommandItem[]>([])
const loading = ref(false)
const errorMessage = ref('')
const search = ref('')
const selectedId = ref<number | null>(null)
const executing = ref(false)
const nohup = ref(false)
const paramsOpen = ref(false)
const parameterContent = ref('')
const parameterTitle = ref('')
const filterOpen = ref(false)
const manualFilter = ref(false)
const effectiveOS = ref(props.osName)
const effectiveVersion = ref(props.osVersion)
const width = ref(306)
let requestSequence = 0
let resizing = false
let resizeStartX = 0
let resizeStartWidth = 0

const detectedLabel = computed(() => {
  if (!props.osName) return '系统待探测'
  return `${osLabel(props.osName)} ${props.osVersion || ''}`.trim()
})

const filterLabel = computed(() => {
  if (!effectiveOS.value) return '全部系统'
  return `${osLabel(effectiveOS.value)} ${effectiveVersion.value || '全部版本'}`
})

const filteredCommands = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  if (!keyword) return commands.value
  return commands.value.filter((command) =>
    [command.title, command.content, command.description].join(' ').toLowerCase().includes(keyword),
  )
})

const selectedCommand = computed(() => commands.value.find((command) => command.id === selectedId.value) || null)
const draftOS = ref(effectiveOS.value)
const draftVersion = ref(effectiveVersion.value)
const draftVersions = computed(() => versionsFor(draftOS.value))

watch(
  () => [props.osName, props.osVersion] as const,
  ([name, version]) => {
    if (!manualFilter.value) {
      effectiveOS.value = name
      effectiveVersion.value = version
    }
  },
)

watch([scope, effectiveOS, effectiveVersion], () => {
  selectedId.value = null
  void load()
})

watch(scope, () => {
  search.value = ''
})

async function load() {
  const sequence = ++requestSequence
  loading.value = true
  errorMessage.value = ''
  try {
    const result = await commandsApi.match(scope.value, effectiveOS.value, effectiveVersion.value)
    if (sequence !== requestSequence) return
    commands.value = result
    if (selectedId.value && !result.some((command) => command.id === selectedId.value)) {
      selectedId.value = null
    }
  } catch (error) {
    if (sequence === requestSequence) {
      errorMessage.value = apiError(error)
      commands.value = []
    }
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}

function chooseCommand(command: CommandItem) {
  selectedId.value = selectedId.value === command.id ? null : command.id
}

function executeSelected() {
  if (!selectedCommand.value) return
  const parsed = parseCommandTemplate(selectedCommand.value.content)
  if (parsed.parameters.length > 0) {
    parameterContent.value = selectedCommand.value.content
    parameterTitle.value = selectedCommand.value.title
    paramsOpen.value = true
    return
  }
  runCommand(selectedCommand.value.content)
}

function runCommand(content: string) {
  executing.value = true
  emit('execute', nohup.value ? wrapNohupCommand(content) : content)
  window.setTimeout(() => {
    executing.value = false
  }, 650)
}

function confirmParameters(command: string) {
  runCommand(command)
}

function toggleFilter() {
  draftOS.value = effectiveOS.value
  draftVersion.value = effectiveVersion.value
  filterOpen.value = !filterOpen.value
}

watch(draftOS, (value) => {
  const versions = versionsFor(value)
  if (!versions.includes(draftVersion.value)) draftVersion.value = versions[0] || ''
})

function applyFilter() {
  manualFilter.value = Boolean(draftOS.value)
  effectiveOS.value = draftOS.value.trim().toLowerCase()
  effectiveVersion.value = draftVersion.value.trim()
  filterOpen.value = false
}

function resetFilter() {
  manualFilter.value = false
  effectiveOS.value = props.osName
  effectiveVersion.value = props.osVersion
  draftOS.value = props.osName
  draftVersion.value = props.osVersion
  filterOpen.value = false
}

function startResize(event: PointerEvent) {
  if (props.collapsed) return
  resizing = true
  resizeStartX = event.clientX
  resizeStartWidth = width.value
  document.body.style.cursor = 'col-resize'
  document.body.style.userSelect = 'none'
  window.addEventListener('pointermove', onResize)
  window.addEventListener('pointerup', stopResize)
}

function onResize(event: PointerEvent) {
  if (!resizing) return
  const next = resizeStartWidth + (resizeStartX - event.clientX)
  width.value = Math.min(430, Math.max(280, next))
}

function stopResize() {
  resizing = false
  document.body.style.cursor = ''
  document.body.style.userSelect = ''
  window.removeEventListener('pointermove', onResize)
  window.removeEventListener('pointerup', stopResize)
}

const savedWidth = Number(localStorage.getItem('airconnector.sidebar.width'))
if (savedWidth >= 280 && savedWidth <= 430) width.value = savedWidth
watch(width, (value) => localStorage.setItem('airconnector.sidebar.width', String(value)))

onMounted(() => {
  void load()
})

onBeforeUnmount(stopResize)

defineExpose({ refresh: load })
</script>

<template>
  <aside
    class="command-sidebar"
    :class="{ collapsed }"
    :style="{ width: collapsed ? '46px' : `${width}px` }"
  >
    <div v-if="!collapsed" class="resize-handle" @pointerdown="startResize" />

    <div v-if="collapsed" class="collapsed-rail">
      <button type="button" class="rail-button expand" title="展开指令面板" @click="emit('update:collapsed', false)">
        <el-icon><ArrowLeft /></el-icon>
      </button>
      <div class="rail-icon"><el-icon><Collection /></el-icon></div>
      <div class="rail-text">快捷指令</div>
      <span class="rail-count">{{ commands.length }}</span>
      <div class="rail-spacer" />
      <button type="button" class="rail-button mini" title="刷新指令" @click="load">
        <el-icon><RefreshRight /></el-icon>
      </button>
    </div>

    <template v-else>
      <header class="sidebar-header">
        <div class="sidebar-title">
          <span class="sidebar-mark"><el-icon><Collection /></el-icon></span>
          <div>
            <h3>快捷指令</h3>
            <p>{{ scope === 'personal' ? '个人指令库' : '共享指令库' }} · {{ filteredCommands.length }}</p>
          </div>
        </div>
        <button type="button" class="collapse-button" title="收起面板" @click="emit('update:collapsed', true)">
          <el-icon><ArrowRight /></el-icon>
        </button>
      </header>

      <div class="sidebar-controls">
        <div class="scope-row">
          <span class="control-label">指令库</span>
          <el-select v-model="scope" size="small" class="scope-select">
            <el-option label="个人库" value="personal" />
            <el-option label="共享库" value="shared" />
          </el-select>
        </div>

        <div class="os-row">
          <span class="control-label">当前系统</span>
          <button
            type="button"
            class="os-chip"
            :class="{ manual: manualFilter, unknown: !effectiveOS, open: filterOpen }"
            @click="toggleFilter"
          >
            <el-icon><Cpu /></el-icon>
            <span>{{ filterLabel }}</span>
            <span v-if="manualFilter" class="manual-badge">手动</span>
          </button>
        </div>

        <Transition name="os-filter">
          <div v-if="filterOpen" class="os-filter-panel">
            <div class="filter-panel-head">
              <div>
                <strong>临时切换过滤条件</strong>
                <p>仅影响当前面板，不修改主机记录。</p>
              </div>
              <button type="button" class="filter-close" @click="filterOpen = false">×</button>
            </div>
            <div class="filter-line">
              <label>
                <span>系统</span>
                <el-select
                  v-model="draftOS"
                  size="small"
                  filterable
                  allow-create
                  clearable
                  default-first-option
                  placeholder="全部系统"
                >
                  <el-option v-for="os in osPresets" :key="os.name" :label="os.label" :value="os.name" />
                </el-select>
              </label>
              <label>
                <span>版本</span>
                <el-select
                  v-model="draftVersion"
                  size="small"
                  filterable
                  allow-create
                  clearable
                  default-first-option
                  placeholder="全部版本"
                  :disabled="!draftOS"
                >
                  <el-option
                    v-for="version in draftVersions"
                    :key="version"
                    :label="version === '*' ? '全部版本' : version"
                    :value="version"
                  />
                </el-select>
              </label>
            </div>
            <div class="filter-panel-actions">
              <el-button size="small" text @click="resetFilter">跟随探测</el-button>
              <el-button size="small" type="primary" @click="applyFilter">应用过滤</el-button>
            </div>
          </div>
        </Transition>

        <el-input
          v-model="search"
          size="small"
          class="command-search"
          placeholder="搜索名称或命令内容"
          clearable
          :prefix-icon="Search"
        />
      </div>

      <div class="sidebar-list">
        <div v-if="loading" class="sidebar-loading">
          <span class="loading-dots"><i /><i /><i /></span>
          正在匹配系统指令…
        </div>

        <div v-else-if="errorMessage" class="sidebar-error">
          <p>{{ errorMessage }}</p>
          <el-button size="small" text @click="load">重试</el-button>
        </div>

        <div v-else-if="!filteredCommands.length" class="sidebar-empty">
          <div class="empty-prompt">&gt;_</div>
          <strong>{{ search ? '没有匹配的指令' : '暂无可用指令' }}</strong>
          <p>
            {{
              search
                ? '换个关键词试试。'
                : effectiveOS
                  ? `没有适配 ${filterLabel} 的${scope === 'personal' ? '个人' : '共享'}指令。`
                  : '连接主机并等待系统探测完成，或前往指令库添加。'
            }}
          </p>
        </div>

        <div v-else class="command-items">
          <button
            v-for="command in filteredCommands"
            :key="command.id"
            type="button"
            class="command-item"
            :class="{ selected: selectedId === command.id }"
            @click="chooseCommand(command)"
          >
            <div class="item-top">
              <span class="item-icon" :class="{ shared: scope === 'shared' }">
                <el-icon><component :is="scope === 'shared' ? Share : User" /></el-icon>
              </span>
              <span class="item-title">{{ command.title }}</span>
              <span class="item-check">
                <span v-if="selectedId === command.id">✓</span>
              </span>
            </div>
            <el-tooltip :content="command.content" placement="left" :show-after="550" popper-class="command-tooltip">
              <code class="item-preview">{{ command.content }}</code>
            </el-tooltip>
            <div class="item-meta">
              <span v-if="command.description" class="item-desc">{{ command.description }}</span>
              <span class="item-targets">{{ command.targets.length }} 个适配项</span>
            </div>
          </button>
        </div>
      </div>

      <div v-if="selectedCommand" class="selected-dock">
        <div class="dock-head">
          <span><i /> 已选指令</span>
          <strong>{{ selectedCommand.title }}</strong>
        </div>
        <pre class="dock-preview">{{ selectedCommand.content }}</pre>
        <div class="dock-targets">
          <span v-for="target in selectedCommand.targets.slice(0, 3)" :key="`${target.os_name}-${target.os_version}`">
            {{ targetLabel(target.os_name, target.os_version) }}
          </span>
          <span v-if="selectedCommand.targets.length > 3">+{{ selectedCommand.targets.length - 3 }}</span>
        </div>
        <el-checkbox v-model="nohup" class="nohup-toggle">
          后台防断连执行 (nohup)
          <span>任务脱离终端运行，输出写入 /tmp/ac_task_*.log</span>
        </el-checkbox>
        <el-button type="primary" class="execute-button" :loading="executing" :icon="VideoPlay" @click="executeSelected">
          在终端中执行
        </el-button>
      </div>

      <CommandParamsDialog
        v-model="paramsOpen"
        v-model:nohup="nohup"
        :content="parameterContent"
        :command-title="parameterTitle"
        show-nohup
        @confirm="confirmParameters"
      />

      <footer class="sidebar-footer">
        <span class="footer-system">{{ detectedLabel }}</span>
        <span class="footer-hint">点击执行并回车</span>
      </footer>
    </template>
  </aside>
</template>

<style scoped>
.command-sidebar {
  position: relative;
  min-width: 46px;
  max-width: 430px;
  flex: 0 0 auto;
  display: flex;
  flex-direction: column;
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 12px;
  overflow: hidden;
  box-shadow: var(--shadow-sm);
  transition: width 0.18s ease;
}

.command-sidebar.collapsed {
  min-width: 46px;
  transition: width 0.18s ease;
}

.resize-handle {
  position: absolute;
  z-index: 6;
  left: 0;
  top: 0;
  bottom: 0;
  width: 5px;
  cursor: col-resize;
}

.resize-handle::after {
  content: '';
  position: absolute;
  left: 2px;
  top: 44%;
  width: 1px;
  height: 54px;
  background: #e5edf2;
  transition: background 0.15s ease;
}

.resize-handle:hover::after {
  background: #9ad8cc;
}

.sidebar-header {
  height: 60px;
  flex: 0 0 60px;
  padding: 0 13px 0 15px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-bottom: 1px solid #eef3f6;
}

.sidebar-title {
  display: flex;
  align-items: center;
  gap: 9px;
}

.sidebar-mark {
  width: 31px;
  height: 31px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  background: #eef8f6;
  border: 1px solid #e0f0ec;
  color: var(--teal);
  font-size: 14px;
}

.sidebar-title h3 {
  margin: 0;
  font-size: 12.5px;
  font-weight: 650;
  color: #1d2d40;
}

.sidebar-title p {
  margin: 3px 0 0;
  color: #98a7b6;
  font-size: 8.5px;
}

.collapse-button,
.rail-button {
  border: 0;
  border-radius: 6px;
  background: transparent;
  color: #9aabba;
  width: 25px;
  height: 25px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  font-size: 12px;
}

.collapse-button:hover,
.rail-button:hover {
  background: #f2f6f8;
  color: #536a7e;
}

.sidebar-controls {
  padding: 12px 13px 10px;
  border-bottom: 1px solid #f1f5f7;
  display: flex;
  flex-direction: column;
  gap: 9px;
}

.scope-row,
.os-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.control-label {
  flex: 0 0 52px;
  color: #9aa8b5;
  font-size: 9px;
}

.scope-select {
  flex: 1;
}

.os-chip {
  min-width: 0;
  flex: 1;
  height: 27px;
  padding: 0 9px;
  border-radius: 6px;
  border: 1px solid #e5ecef;
  background: #f8fafb;
  color: #536b7a;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 9.5px;
  cursor: pointer;
  overflow: hidden;
}

.os-chip span:not(.manual-badge) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.os-chip .el-icon {
  color: #5aa294;
  flex: 0 0 auto;
}

.os-chip:hover {
  border-color: #cde5e0;
  background: #f4fbf9;
}

.os-chip.manual {
  border-color: #d8e2f4;
  background: #f5f7fd;
  color: #5a6f9d;
}

.os-chip.unknown {
  color: #a2afbc;
}

.os-chip.open {
  border-color: #b9e0d8;
  background: #f2fbf8;
  box-shadow: 0 0 0 3px rgba(13, 157, 136, 0.06);
}

.os-filter-panel {
  margin-top: 2px;
  padding: 10px;
  border-radius: 9px;
  border: 1px solid #dbeae6;
  background:
    linear-gradient(180deg, #f8fcfb, #fbfdfc);
}

.filter-panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 6px;
  margin-bottom: 9px;
}

.filter-panel-head strong {
  display: block;
  color: #3e5e57;
  font-size: 9.5px;
  font-weight: 650;
}

.filter-panel-head p {
  margin: 3px 0 0;
  color: #94a7a1;
  font-size: 7.5px;
  line-height: 1.45;
}

.filter-close {
  width: 18px;
  height: 18px;
  flex: 0 0 18px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: #9aada7;
  cursor: pointer;
  font-size: 12px;
  line-height: 1;
}

.filter-close:hover {
  background: #e8f2ef;
  color: #5e8178;
}

.filter-line {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 7px;
}

.filter-line label {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.filter-line label > span {
  color: #9aaaa5;
  font-size: 7px;
}

.filter-panel-actions {
  display: flex;
  justify-content: flex-end;
  gap: 4px;
  margin-top: 8px;
}

.os-filter-enter-active,
.os-filter-leave-active {
  transition:
    opacity 0.16s ease,
    transform 0.16s ease;
}

.os-filter-enter-from,
.os-filter-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}

.manual-badge {
  margin-left: auto;
  padding: 1px 4px;
  border-radius: 3px;
  background: #e8edfb;
  color: #697fc0;
  font-size: 7px;
}

.command-search :deep(.el-input__wrapper) {
  height: 30px;
  border-radius: 7px;
  background: #f8fafb;
  box-shadow: 0 0 0 1px #edf2f5 inset;
}

.sidebar-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 6px 8px 10px;
}

.sidebar-loading {
  padding: 35px 10px;
  text-align: center;
  color: #9babb8;
  font-size: 9.5px;
}

.loading-dots {
  display: flex;
  justify-content: center;
  gap: 3px;
  margin-bottom: 10px;
}

.loading-dots i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #6fcabc;
  animation: pulse 1s ease-in-out infinite;
}

.loading-dots i:nth-child(2) {
  animation-delay: 0.15s;
}

.loading-dots i:nth-child(3) {
  animation-delay: 0.3s;
}

@keyframes pulse {
  0%,
  100% {
    opacity: 0.3;
    transform: translateY(0);
  }
  50% {
    opacity: 1;
    transform: translateY(-2px);
  }
}

.sidebar-error {
  padding: 26px 10px;
  text-align: center;
  color: #b05b62;
  font-size: 9.5px;
}

.sidebar-error p {
  margin: 0 0 6px;
  line-height: 1.7;
}

.sidebar-empty {
  padding: 42px 14px;
  text-align: center;
}

.empty-prompt {
  margin-bottom: 12px;
  color: #b8d7d1;
  font-family: var(--font-mono);
  font-size: 19px;
}

.sidebar-empty strong {
  display: block;
  color: #728596;
  font-size: 10.5px;
  font-weight: 600;
}

.sidebar-empty p {
  margin: 7px auto 0;
  max-width: 190px;
  color: #a5b1bd;
  font-size: 9px;
  line-height: 1.65;
}

.command-items {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.command-item {
  width: 100%;
  padding: 9px 9px 8px;
  border: 1px solid transparent;
  border-radius: 8px;
  background: transparent;
  text-align: left;
  cursor: pointer;
  transition:
    background 0.15s ease,
    border-color 0.15s ease;
}

.command-item:hover {
  background: #f8fbfa;
  border-color: #edf3f1;
}

.command-item.selected {
  background: #f2faf8;
  border-color: #bde5dc;
  box-shadow: inset 2px 0 var(--teal);
}

.item-top {
  display: flex;
  align-items: center;
  gap: 5px;
}

.item-icon {
  width: 18px;
  height: 18px;
  flex: 0 0 18px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 5px;
  background: #f0f6f5;
  color: #5b9e91;
  font-size: 9px;
}

.item-icon.shared {
  background: #f0f3fb;
  color: #657bc2;
}

.item-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #36495c;
  font-size: 10.5px;
  font-weight: 600;
}

.command-item.selected .item-title {
  color: #0c7463;
}

.item-check {
  flex: 0 0 14px;
  text-align: right;
  color: var(--teal);
  font-size: 9px;
  font-weight: 700;
}

.item-preview {
  display: block;
  margin-top: 6px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #8195a4;
  font-family: var(--font-mono);
  font-size: 8.5px;
  line-height: 1.45;
}

.command-item.selected .item-preview {
  color: #53756e;
}

.item-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 5px;
}

.item-desc {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #a9b4be;
  font-size: 8px;
}

.item-targets {
  margin-left: auto;
  flex: 0 0 auto;
  color: #b0bdc7;
  font-size: 7.5px;
}

.selected-dock {
  flex: 0 0 auto;
  margin: 0 8px 8px;
  padding: 10px;
  border-radius: 9px;
  border: 1px solid #d6ebe6;
  background:
    linear-gradient(180deg, #f6fcfa, #fbfdfc);
  box-shadow: 0 -8px 24px rgba(20, 60, 55, 0.025);
}

.dock-head {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 7px;
}

.dock-head > span {
  display: flex;
  align-items: center;
  gap: 4px;
  color: #7ca39a;
  font-size: 7.5px;
  white-space: nowrap;
}

.dock-head i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: var(--teal);
}

.dock-head strong {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #2a5d54;
  font-size: 9.5px;
  font-weight: 650;
}

.dock-preview {
  margin: 0;
  max-height: 86px;
  overflow: auto;
  padding: 7px 8px;
  border-radius: 6px;
  background: #0c1d28;
  color: #a7d2ca;
  font-family: var(--font-mono);
  font-size: 8.5px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-word;
}

.dock-targets {
  display: flex;
  gap: 4px;
  margin-top: 6px;
  overflow: hidden;
}

.dock-targets span {
  flex: 0 0 auto;
  padding: 2px 5px;
  border-radius: 4px;
  background: #edf6f4;
  color: #6f9189;
  font-size: 7px;
}

.nohup-toggle {
  margin: 7px 0 0;
}

.nohup-toggle :deep(.el-checkbox__label) {
  color: #778c97;
  font-size: 8.5px;
}

.nohup-toggle :deep(.el-checkbox__label span) {
  display: block;
  margin-top: 2px;
  color: #a1aeb8;
  font-size: 7px;
}

.execute-button {
  width: 100%;
  height: 30px;
  margin-top: 8px;
  font-size: 9.5px;
  border-radius: 7px;
}

.sidebar-footer {
  height: 30px;
  flex: 0 0 30px;
  padding: 0 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  border-top: 1px solid #f0f4f6;
  color: #a5b1bc;
  font-size: 7.5px;
}

.footer-system {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.footer-hint {
  flex: 0 0 auto;
}

.collapsed-rail {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 10px 0;
  background: linear-gradient(180deg, #fbfdfc, #f6faf9);
}

.rail-button.expand {
  background: #eef7f5;
  color: var(--teal);
  margin-bottom: 16px;
}

.rail-button.mini {
  width: 26px;
  height: 26px;
}

.rail-icon {
  width: 28px;
  height: 28px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 7px;
  background: #fff;
  border: 1px solid #e2efec;
  color: var(--teal);
  font-size: 13px;
  box-shadow: 0 2px 6px rgba(14, 62, 55, 0.04);
}

.rail-text {
  margin-top: 11px;
  writing-mode: vertical-rl;
  color: #7f958f;
  font-size: 9px;
  letter-spacing: 0.12em;
}

.rail-count {
  margin-top: 10px;
  min-width: 18px;
  height: 18px;
  padding: 0 4px;
  border-radius: 5px;
  background: #e8f6f3;
  color: #1f8f7d;
  font-family: var(--font-mono);
  font-size: 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.rail-spacer {
  flex: 1;
}

@media (max-width: 900px) {
  .command-sidebar {
    position: absolute;
    z-index: 25;
    top: 0;
    right: 0;
    bottom: 0;
    box-shadow: -16px 0 40px rgba(17, 35, 57, 0.12);
  }

  .command-sidebar.collapsed {
    position: relative;
    top: auto;
    right: auto;
    bottom: auto;
    width: 42px !important;
    min-width: 42px;
    flex: 0 0 42px;
    box-shadow: var(--shadow-sm);
  }
}
</style>

<style>
.command-tooltip {
  max-width: 320px;
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, Consolas, monospace !important;
  font-size: 10px !important;
  line-height: 1.6 !important;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
