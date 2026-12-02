<script setup lang="ts">
import { computed, h, onMounted, ref, watch } from 'vue'
import { NButton, NDataTable, NIcon, NInput, NRadioButton, NRadioGroup, NSpace, NTag, type DataTableColumns } from 'naive-ui'
import { BookOpen, LockKeyhole, Pencil, Plus, Search, Share2, SquareTerminal, Trash2, UserRound } from 'lucide-vue-next'
import { commandsApi, type CommandScope } from '@/api/commands'
import { apiError } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { targetLabel } from '@/utils/osPresets'
import { relativeTime } from '@/utils/format'
import { dialog, message } from '@/utils/naiveApi'
import CommandDialog from '@/components/CommandDialog.vue'
import type { CommandItem } from '@/types'

const auth = useAuthStore()
const scope = ref<CommandScope>('personal')
const commands = ref<CommandItem[]>([])
const loading = ref(false)
const search = ref('')
const dialogOpen = ref(false)
const editingCommand = ref<CommandItem | null>(null)
const canEdit = computed(() => scope.value === 'personal' || auth.isAdmin)
const filteredCommands = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  if (!keyword) return commands.value
  return commands.value.filter((command) => [command.title, command.content, command.description].join(' ').toLowerCase().includes(keyword))
})
const personalDescription = computed(() => scope.value === 'personal' ? '仅你自己可见、可修改。连接终端时默认展示个人库。' : auth.isAdmin ? '所有用户可见，仅管理员可维护。' : '所有用户可见，由管理员统一维护，你拥有只读权限。')
const columns = computed<DataTableColumns<CommandItem>>(() => [
  {
    title: '指令', key: 'title', minWidth: 280,
    render: (row) => h('div', { class: 'command-cell' }, [
      h(NSpace, { align: 'center', size: 8, wrap: false }, () => [h(NIcon, { size: 16, class: 'command-icon' }, () => h(SquareTerminal)), h('strong', row.title), h('span', { class: 'muted-text' }, relativeTime(row.updated_at))]),
      h('code', { class: 'command-preview mono', title: row.content }, row.content),
      row.description ? h('p', { class: 'command-description' }, row.description) : null,
    ]),
  },
  {
    title: '适配系统', key: 'targets', minWidth: 190,
    render: (row) => h('div', { class: 'command-targets' }, row.targets.length
      ? row.targets.map((target) => h(NTag, { key: `${target.os_name}-${target.os_version}`, size: 'small', bordered: false }, () => targetLabel(target.os_name, target.os_version)))
      : h('span', { class: 'muted-text' }, '未配置适配系统')),
  },
  {
    title: '操作', key: 'actions', width: 150, fixed: 'right',
    render: (row) => canEdit.value
      ? h(NSpace, { size: 4, wrap: false }, () => [
          h(NButton, { size: 'small', quaternary: true, onClick: () => openEdit(row) }, { icon: () => h(NIcon, null, () => h(Pencil)), default: () => '编辑' }),
          h(NButton, { size: 'small', quaternary: true, type: 'error', onClick: () => removeCommand(row) }, { icon: () => h(NIcon, null, () => h(Trash2)), default: () => '删除' }),
        ])
      : h(NSpace, { size: 4, wrap: false, align: 'center', class: 'muted-text' }, () => [h(NIcon, null, () => h(LockKeyhole)), '管理员维护']),
  },
])
async function load() {
  loading.value = true
  try { commands.value = await commandsApi.list(scope.value) }
  catch (error) { message.error(apiError(error)) }
  finally { loading.value = false }
}
function switchScope(next: CommandScope) { if (scope.value !== next) scope.value = next }
function openCreate() { editingCommand.value = null; dialogOpen.value = true }
function openEdit(command: CommandItem) { editingCommand.value = command; dialogOpen.value = true }
function removeCommand(command: CommandItem) {
  dialog.warning({
    title: '删除指令', content: `确认删除指令「${command.title}」？`, positiveText: '确认删除', negativeText: '取消',
    onPositiveClick: async () => {
      try { await commandsApi.remove(command.id); message.success('指令已删除'); await load() }
      catch (error) { message.error(apiError(error)); return false }
    },
  })
}
watch(scope, () => {
  search.value = ''
  if (!canEdit.value) { dialogOpen.value = false; editingCommand.value = null }
  void load()
})
onMounted(load)
</script>

<template>
  <div class="page-shell commands-page">
    <header class="page-heading">
      <div><h2>常用指令库</h2><p>为不同发行版维护 Shell 指令，终端右侧按当前系统自动过滤。</p></div>
    </header>
    <section class="section-card management-card">
      <NSpace justify="space-between" align="center" class="management-toolbar" :size="12">
        <NRadioGroup :value="scope" size="small" @update:value="switchScope">
          <NRadioButton value="personal"><NIcon><UserRound /></NIcon> 个人指令库</NRadioButton>
          <NRadioButton value="shared"><NIcon><Share2 /></NIcon> 共享指令库</NRadioButton>
        </NRadioGroup>
        <NSpace :size="8" align="center">
          <NInput v-model:value="search" class="search-input" placeholder="搜索指令名称或内容" clearable><template #prefix><NIcon><Search /></NIcon></template></NInput>
          <NButton v-if="canEdit" size="small" type="primary" @click="openCreate"><template #icon><NIcon><Plus /></NIcon></template>{{ scope === 'shared' ? '新增共享指令' : '新增个人指令' }}</NButton>
        </NSpace>
      </NSpace>
      <NSpace align="center" class="scope-note" :size="6"><NIcon><UserRound v-if="scope === 'personal'" /><Share2 v-else /></NIcon><span>{{ personalDescription }}</span><NTag v-if="!canEdit" size="small">只读模式</NTag></NSpace>
      <NDataTable size="small" :loading="loading" :columns="columns" :data="filteredCommands" :row-key="(row: CommandItem) => row.id" :scroll-x="720" />
      <NSpace justify="space-between" class="library-foot"><span><BookOpen :size="13" /> 共 {{ filteredCommands.length }} 条指令</span><span v-if="scope === 'shared'">共享库范围：全部已登录用户</span><span v-else>个人库范围：仅 {{ auth.user?.username }}</span></NSpace>
    </section>
    <CommandDialog v-model="dialogOpen" :command="editingCommand" :scope="scope" @saved="load" />
  </div>
</template>

<style scoped>
.commands-page { gap: 18px; }





.management-card { background: var(--ac-panel); border-color: var(--ac-border); }
.management-toolbar { padding: 14px 18px; border-bottom: 1px solid var(--ac-border); }
.search-input { width: 245px; }
.scope-note { padding: 10px 20px; color: var(--ac-text-secondary); background: var(--ac-panel-inset); border-bottom: 1px solid var(--ac-border); font-size: 11px; }
.command-cell { padding: 5px 0; }
.command-icon { color: var(--ac-primary); }
.command-cell strong { color: var(--ac-text); }
.muted-text { color: var(--ac-text-muted); font-size: 10px; }
.command-preview { display: block; margin-top: 7px; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text-secondary); background: var(--ac-panel-inset); border: 1px solid var(--ac-border); border-radius: 6px; padding: 5px 8px; font-size: 11px; }
.command-description { margin: 7px 0 0; color: var(--ac-text-secondary); font-size: 11px; }
.command-targets { display: flex; flex-wrap: wrap; gap: 5px; }
.library-foot { padding: 11px 20px; color: var(--ac-text-muted); font-size: 10px; border-top: 1px solid var(--ac-border); }
.library-foot span:first-child { display: flex; align-items: center; gap: 5px; }
@media (max-width: 1000px) { .library-visual { display: none; } }
@media (max-width: 700px) { .search-input { width: 210px; } .library-foot span:last-child { display: none; } }
</style>
