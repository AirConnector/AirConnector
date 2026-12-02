<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  NButton,
  NCheckbox,
  NIcon,
  NInput,
  NPopover,
  NScrollbar,
  NSelect,
  NTag,
  NTooltip,
} from 'naive-ui'
import {
  ArrowLeft,
  ArrowRight,
  Check,
  Cpu,
  Library,
  Play,
  RefreshCw,
  Search,
  Share2,
  UserRound,
  X,
} from 'lucide-vue-next'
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
let requestSequence = 0

const scopeOptions = [
  { label: '个人库', value: 'personal' },
  { label: '共享库', value: 'shared' },
]
const osOptions = computed(() => osPresets.map((os) => ({ label: os.label, value: os.name })))
const versionOptions = computed(() => draftVersions.value.map((version) => ({
  label: version === '*' ? '全部版本' : version,
  value: version,
})))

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


onMounted(() => {
  void load()
})



defineExpose({ refresh: load })
</script>

<template>
  <aside class="command-sidebar" :class="{ collapsed }">
    <div v-if="collapsed" class="collapsed-rail">
      <NButton quaternary circle class="rail-button expand" title="展开指令面板" @click="emit('update:collapsed', false)">
        <template #icon><NIcon><ArrowLeft /></NIcon></template>
      </NButton>
      <div class="rail-icon"><NIcon><Library /></NIcon></div>
      <div class="rail-text">快捷指令</div>
      <span class="rail-count mono">{{ commands.length }}</span>
      <div class="rail-spacer" />
      <NButton quaternary circle class="rail-button" title="刷新指令" @click="load">
        <template #icon><NIcon><RefreshCw /></NIcon></template>
      </NButton>
    </div>

    <template v-else>
      <header class="sidebar-header">
        <div class="sidebar-title">
          <span class="sidebar-mark"><NIcon><Library /></NIcon></span>
          <div>
            <h3>快捷指令</h3>
            <p>{{ scope === 'personal' ? '个人指令库' : '共享指令库' }} · {{ filteredCommands.length }}</p>
          </div>
        </div>
        <NButton quaternary circle size="small" title="收起面板" @click="emit('update:collapsed', true)">
          <template #icon><NIcon><ArrowRight /></NIcon></template>
        </NButton>
      </header>

      <div class="sidebar-controls">
        <div class="scope-row">
          <NSelect v-model:value="scope" size="small" class="scope-select" :options="scopeOptions" />
          <NPopover v-model:show="filterOpen" trigger="click" placement="bottom-start" :show-arrow="false" style="max-width: 280px">
            <template #trigger>
              <button type="button" class="os-trigger" :class="{ manual: manualFilter, open: filterOpen }" @click="toggleFilter">
                <NTag size="small" :bordered="false" :type="manualFilter ? 'info' : 'default'">
                  <template #icon><NIcon><Cpu /></NIcon></template>
                  <span class="os-label">{{ filterLabel }}</span>
                  <span v-if="manualFilter" class="manual-badge">手动</span>
                </NTag>
              </button>
            </template>
            <div class="os-filter-panel">
              <div class="filter-panel-head">
                <div>
                  <strong>临时切换过滤条件</strong>
                  <p>仅影响当前面板，不修改主机记录。</p>
                </div>
                <NButton quaternary circle size="tiny" aria-label="关闭过滤" @click="filterOpen = false">
                  <template #icon><NIcon><X /></NIcon></template>
                </NButton>
              </div>
              <div class="filter-line">
                <label>
                  <span>系统</span>
                  <NSelect v-model:value="draftOS" size="small" filterable tag clearable :options="osOptions" placeholder="全部系统" />
                </label>
                <label>
                  <span>版本</span>
                  <NSelect v-model:value="draftVersion" size="small" filterable tag clearable :disabled="!draftOS" :options="versionOptions" placeholder="全部版本" />
                </label>
              </div>
              <div class="filter-panel-actions">
                <NButton size="small" quaternary @click="resetFilter">跟随探测</NButton>
                <NButton size="small" type="primary" @click="applyFilter">应用过滤</NButton>
              </div>
            </div>
          </NPopover>
        </div>

        <NInput v-model:value="search" size="small" class="command-search" placeholder="搜索名称或命令内容" clearable>
          <template #prefix><NIcon><Search /></NIcon></template>
        </NInput>
      </div>

      <NScrollbar class="sidebar-list">
        <div class="sidebar-list-content">
          <div v-if="loading" class="sidebar-loading">
            <span class="loading-dots"><i /><i /><i /></span>
            正在匹配系统指令…
          </div>

          <div v-else-if="errorMessage" class="sidebar-error">
            <p>{{ errorMessage }}</p>
            <NButton size="small" quaternary @click="load">重试</NButton>
          </div>

          <div v-else-if="!filteredCommands.length" class="sidebar-empty">
            <div class="empty-prompt mono">&gt;_</div>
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
                  <NIcon><component :is="scope === 'shared' ? Share2 : UserRound" /></NIcon>
                </span>
                <span class="item-title">{{ command.title }}</span>
                <NIcon v-if="selectedId === command.id" class="item-check"><Check /></NIcon>
              </div>
              <NTooltip placement="left" :delay="550" class="command-tooltip">
                <template #trigger><code class="item-preview mono">{{ command.content }}</code></template>
                <span class="mono tooltip-content">{{ command.content }}</span>
              </NTooltip>
              <div class="item-meta">
                <span v-if="command.description" class="item-desc">{{ command.description }}</span>
                <span class="item-targets">{{ command.targets.length }} 个适配项</span>
              </div>
            </button>
          </div>
        </div>
      </NScrollbar>

      <div v-if="selectedCommand" class="selected-dock">
        <div class="dock-head">
          <span><i /> 已选指令</span>
          <strong>{{ selectedCommand.title }}</strong>
        </div>
        <pre class="dock-preview mono">{{ selectedCommand.content }}</pre>
        <div class="dock-targets">
          <NTag v-for="target in selectedCommand.targets.slice(0, 3)" :key="`${target.os_name}-${target.os_version}`" size="tiny" :bordered="false">
            {{ targetLabel(target.os_name, target.os_version) }}
          </NTag>
          <NTag v-if="selectedCommand.targets.length > 3" size="tiny" :bordered="false">+{{ selectedCommand.targets.length - 3 }}</NTag>
        </div>
        <NCheckbox v-model:checked="nohup" class="nohup-toggle">
          <span class="nohup-copy">后台防断连执行 (nohup)<small>任务脱离终端运行，输出写入 /tmp/ac_task_*.log</small></span>
        </NCheckbox>
        <NButton type="primary" size="small" block class="execute-button" :loading="executing" @click="executeSelected">
          <template #icon><NIcon><Play /></NIcon></template>
          在终端中执行
        </NButton>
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
.mono { font-family: var(--font-mono, monospace); }
.command-sidebar {
  position: relative;
  width: 100% !important;
  min-width: 0;
  max-width: none;
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  color: var(--ac-text);
  background: var(--ac-panel);
  border: 1px solid var(--ac-border);
  border-radius: 6px;
  overflow: hidden;
}
.command-sidebar.collapsed { min-width: 46px; max-width: 46px; }
/* Resizing is owned by the parent NSplit; the legacy handle is not rendered. */
.resize-handle { position: absolute; z-index: 6; inset: 0 auto 0 0; width: 5px; cursor: col-resize; }
.resize-handle::after { content: ''; position: absolute; left: 2px; top: 44%; width: 1px; height: 54px; background: var(--ac-border); }
.resize-handle:hover::after { background: var(--ac-primary); }
.sidebar-header { height: 60px; flex: 0 0 60px; padding: 0 13px 0 15px; display: flex; align-items: center; justify-content: space-between; border-bottom: 1px solid var(--ac-border-soft); }
.sidebar-title { display: flex; align-items: center; gap: 9px; }
.sidebar-mark { width: 31px; height: 31px; display: flex; align-items: center; justify-content: center; border-radius: 8px; background: var(--ac-panel-raised); border: 1px solid var(--ac-border); color: var(--ac-primary); }
.sidebar-title h3 { margin: 0; font-size: 12.5px; font-weight: 650; color: var(--ac-text); }
.sidebar-title p { margin: 3px 0 0; color: var(--ac-text-muted); font-size: 8.5px; }
.sidebar-controls { padding: 12px 13px 10px; border-bottom: 1px solid var(--ac-border-soft); display: flex; flex-direction: column; gap: 9px; }
.scope-row { display: flex; align-items: center; gap: 8px; }
.scope-select { width: 96px; flex: 0 0 96px; }
.os-trigger { min-width: 0; flex: 1; padding: 0; border: 0; background: transparent; text-align: left; cursor: pointer; }
.os-trigger :deep(.n-tag) { width: 100%; max-width: 100%; }
.os-trigger :deep(.n-tag__content) { min-width: 0; display: flex; align-items: center; }
.os-label { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.manual-badge { margin-left: auto; padding-left: 5px; flex: 0 0 auto; font-size: 8px; }
.os-trigger.manual :deep(.n-tag), .os-trigger.open :deep(.n-tag) { color: var(--ac-primary); }
.filter-panel-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 6px; margin-bottom: 9px; }
.filter-panel-head strong { color: var(--ac-text); font-size: 11px; }
.filter-panel-head p { margin: 3px 0 0; color: var(--ac-text-muted); font-size: 9px; }
.filter-line { display: grid; grid-template-columns: 1fr 1fr; gap: 7px; }
.filter-line label { display: flex; flex-direction: column; gap: 4px; }
.filter-line label > span { color: var(--ac-text-muted); font-size: 9px; }
.filter-panel-actions { display: flex; justify-content: flex-end; gap: 4px; margin-top: 10px; }
.sidebar-list { flex: 1; min-height: 0; }
.sidebar-list-content { padding: 6px 8px 10px; }
.sidebar-loading, .sidebar-error { padding: 35px 10px; text-align: center; color: var(--ac-text-muted); font-size: 10px; }
.sidebar-error { color: var(--ac-error); }
.sidebar-error p { margin: 0 0 6px; line-height: 1.7; }
.loading-dots { display: flex; justify-content: center; gap: 3px; margin-bottom: 10px; }
.loading-dots i { width: 4px; height: 4px; border-radius: 50%; background: var(--ac-primary); animation: pulse 1s ease-in-out infinite; }
.loading-dots i:nth-child(2) { animation-delay: .15s; }
.loading-dots i:nth-child(3) { animation-delay: .3s; }
@keyframes pulse { 50% { opacity: .3; transform: translateY(-2px); } }
.sidebar-empty { padding: 42px 14px; text-align: center; }
.empty-prompt { margin-bottom: 12px; color: var(--ac-primary); font-size: 19px; }
.sidebar-empty strong { color: var(--ac-text-secondary); font-size: 10.5px; }
.sidebar-empty p { margin: 7px auto 0; max-width: 190px; color: var(--ac-text-muted); font-size: 9px; line-height: 1.65; }
.command-items { display: flex; flex-direction: column; gap: 5px; }
.command-item { width: 100%; padding: 8px; border: 1px solid transparent; border-radius: 8px; background: transparent; color: var(--ac-text); text-align: left; cursor: pointer; transition: background .15s, border-color .15s; }
.command-item:hover { background: var(--ac-hover); border-color: var(--ac-border-soft); }
.command-item.selected { background: var(--ac-panel-raised); border-color: var(--ac-primary); }
.item-top { display: flex; align-items: center; gap: 6px; }
.item-icon { width: 17px; height: 17px; flex: 0 0 17px; display: inline-flex; align-items: center; justify-content: center; color: var(--ac-primary); }
.item-icon.shared { color: var(--ac-accent); }
.item-title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11px; font-weight: 600; }
.item-check { flex: 0 0 auto; color: var(--ac-primary); }
.item-preview { display: block; margin-top: 6px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text-muted); font-size: 9px; line-height: 1.45; }
.item-meta { display: flex; align-items: center; gap: 6px; margin-top: 5px; }
.item-desc { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text-muted); font-size: 8px; }
.item-targets { margin-left: auto; flex: 0 0 auto; color: var(--ac-text-muted); font-size: 7.5px; }
.selected-dock { flex: 0 0 auto; margin: 0 8px 8px; padding: 10px; border-radius: 9px; border: 1px solid var(--ac-border); background: var(--ac-panel-inset); }
.dock-head { display: flex; align-items: center; gap: 6px; margin-bottom: 7px; }
.dock-head > span { display: flex; align-items: center; gap: 4px; color: var(--ac-text-muted); font-size: 8px; white-space: nowrap; }
.dock-head i { width: 4px; height: 4px; border-radius: 50%; background: var(--ac-primary); }
.dock-head strong { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 10px; }
.dock-preview { margin: 0; max-height: 86px; overflow: auto; padding: 7px 8px; border-radius: 6px; background: var(--ac-terminal-bg); color: var(--ac-accent); font-size: 9px; line-height: 1.55; white-space: pre-wrap; word-break: break-word; }
.dock-targets { display: flex; gap: 4px; margin-top: 6px; overflow: hidden; }
.nohup-toggle { margin-top: 8px; }
.nohup-copy { color: var(--ac-text-secondary); font-size: 9px; }
.nohup-copy small { display: block; margin-top: 2px; color: var(--ac-text-muted); font-size: 7px; }
.execute-button { margin-top: 9px; }
.sidebar-footer { height: 30px; flex: 0 0 30px; padding: 0 12px; display: flex; align-items: center; justify-content: space-between; gap: 5px; border-top: 1px solid var(--ac-border-soft); color: var(--ac-text-muted); font-size: 7.5px; }
.footer-system { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.footer-hint { flex: 0 0 auto; }
.collapsed-rail { height: 100%; display: flex; flex-direction: column; align-items: center; padding: 10px 0; background: var(--ac-panel-inset); }
.rail-button.expand { margin-bottom: 16px; color: var(--ac-primary); }
.rail-icon { width: 28px; height: 28px; display: flex; align-items: center; justify-content: center; border-radius: 7px; background: var(--ac-panel); border: 1px solid var(--ac-border); color: var(--ac-primary); }
.rail-text { margin-top: 11px; writing-mode: vertical-rl; color: var(--ac-text-secondary); font-size: 9px; letter-spacing: .12em; }
.rail-count { margin-top: 10px; min-width: 18px; height: 18px; padding: 0 4px; border-radius: 5px; background: var(--ac-panel-raised); color: var(--ac-primary); font-size: 8px; display: inline-flex; align-items: center; justify-content: center; }
.rail-spacer { flex: 1; }
.tooltip-content { display: block; max-width: 320px; white-space: pre-wrap; word-break: break-all; font-size: 10px; line-height: 1.6; }
@media (max-width: 900px) {
  .command-sidebar { position: absolute; z-index: 25; top: 0; right: 0; bottom: 0; }
  .command-sidebar.collapsed { position: relative; inset: auto; width: 42px !important; min-width: 42px; max-width: 42px; flex: 0 0 42px; }
}
</style>
