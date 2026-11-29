<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  Collection,
  Delete,
  Edit,
  Lock,
  Plus,
  Search,
  Share,
  User,
} from '@element-plus/icons-vue'
import { commandsApi, type CommandScope } from '@/api/commands'
import { apiError } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { targetLabel } from '@/utils/osPresets'
import { relativeTime } from '@/utils/format'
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
  return commands.value.filter((command) =>
    [command.title, command.content, command.description]
      .join(' ')
      .toLowerCase()
      .includes(keyword),
  )
})

const personalDescription = computed(() =>
  scope.value === 'personal'
    ? '仅你自己可见、可修改。连接终端时默认展示个人库。'
    : auth.isAdmin
      ? '所有用户可见，仅管理员可维护。'
      : '所有用户可见，由管理员统一维护，你拥有只读权限。',
)

async function load() {
  loading.value = true
  try {
    commands.value = await commandsApi.list(scope.value)
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    loading.value = false
  }
}

function switchScope(next: CommandScope) {
  if (scope.value === next) return
  scope.value = next
  search.value = ''
  void load()
}

function openCreate() {
  editingCommand.value = null
  dialogOpen.value = true
}

function openEdit(command: CommandItem) {
  editingCommand.value = command
  dialogOpen.value = true
}

async function removeCommand(command: CommandItem) {
  try {
    await ElMessageBox.confirm(`确认删除指令「${command.title}」？`, '删除指令', {
      type: 'warning',
      confirmButtonText: '确认删除',
      cancelButtonText: '取消',
      confirmButtonClass: 'el-button--danger',
    })
    await commandsApi.remove(command.id)
    ElMessage.success('指令已删除')
    await load()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

watch(scope, () => {
  if (!canEdit.value) {
    dialogOpen.value = false
    editingCommand.value = null
  }
})

onMounted(load)
</script>

<template>
  <div class="page-shell commands-page">
    <section class="library-hero">
      <div class="library-copy">
        <div class="hero-kicker"><el-icon><Collection /></el-icon> COMMAND LIBRARY</div>
        <h2>把经验变成一键指令</h2>
        <p>为不同发行版维护常用 Shell 指令。进入终端后，右侧面板会按照当前系统自动过滤。</p>
      </div>
      <div class="library-visual">
        <div class="code-line"><span>01</span><i class="teal">sudo</i> systemctl status nginx</div>
        <div class="code-line"><span>02</span><i class="blue">df</i> -h --output=source,size,pcent</div>
        <div class="code-line"><span>03</span><i class="amber">journalctl</i> -u ssh -n 80 --no-pager</div>
        <div class="scanline" />
      </div>
    </section>

    <section class="section-card">
      <div class="library-toolbar">
        <div class="scope-switch">
          <button type="button" :class="{ active: scope === 'personal' }" @click="switchScope('personal')">
            <el-icon><User /></el-icon>
            <span>个人指令库</span>
            <small v-if="scope === 'personal'">{{ commands.length }}</small>
          </button>
          <button type="button" :class="{ active: scope === 'shared' }" @click="switchScope('shared')">
            <el-icon><Share /></el-icon>
            <span>共享指令库</span>
            <span v-if="scope === 'shared'" class="scope-lock">
              <el-icon><Lock v-if="!auth.isAdmin" /></el-icon>
              {{ auth.isAdmin ? '可维护' : '只读' }}
            </span>
          </button>
        </div>

        <div class="toolbar-right">
          <el-input v-model="search" class="search-box" placeholder="搜索指令名称或内容" clearable :prefix-icon="Search" />
          <el-button v-if="canEdit" type="primary" :icon="Plus" @click="openCreate">
            {{ scope === 'shared' ? '新增共享指令' : '新增个人指令' }}
          </el-button>
        </div>
      </div>

      <div class="scope-note">
        <span class="scope-icon" :class="scope">
          <el-icon><component :is="scope === 'personal' ? User : Share" /></el-icon>
        </span>
        <span>{{ personalDescription }}</span>
        <span class="scope-readonly" v-if="!canEdit"><el-icon><Lock /></el-icon> 只读模式</span>
      </div>

      <div v-loading="loading" class="command-list">
        <div v-for="command in filteredCommands" :key="command.id" class="command-row">
          <div class="command-icon" :class="{ shared: command.is_shared }">
            <span class="prompt">&gt;_</span>
          </div>
          <div class="command-main">
            <div class="command-title-line">
              <h4>{{ command.title }}</h4>
              <span class="command-time">{{ relativeTime(command.updated_at) }}</span>
            </div>
            <code class="command-preview">{{ command.content }}</code>
            <p v-if="command.description" class="command-description">{{ command.description }}</p>
            <div class="command-targets">
              <span v-for="target in command.targets" :key="`${target.os_name}-${target.os_version}`" class="target-chip">
                <span class="target-dot" :class="{ wildcard: target.os_name === '*' }" />
                {{ targetLabel(target.os_name, target.os_version) }}
              </span>
              <span v-if="!command.targets.length" class="target-chip empty">未配置适配系统</span>
            </div>
          </div>
          <div class="command-actions">
            <el-button v-if="canEdit" text :icon="Edit" @click="openEdit(command)">编辑</el-button>
            <el-button v-if="canEdit" text type="danger" :icon="Delete" @click="removeCommand(command)">删除</el-button>
            <span v-else class="readonly-label"><el-icon><Lock /></el-icon> 管理员维护</span>
          </div>
        </div>

        <div v-if="!loading && !filteredCommands.length" class="empty-command">
          <div class="empty-code"><span>~</span><i>$</i><b>_</b></div>
          <h3>{{ search ? '没有找到匹配的指令' : '指令库还是空的' }}</h3>
          <p>
            {{
              search
                ? '换一个关键词试试。'
                : scope === 'personal'
                  ? '添加常用命令，让终端操作快一步。'
                  : auth.isAdmin
                    ? '创建共享指令，供所有用户快速调用。'
                    : '管理员还没有添加共享指令。'
            }}
          </p>
          <el-button v-if="canEdit && !search" type="primary" :icon="Plus" @click="openCreate">创建第一条指令</el-button>
        </div>
      </div>

      <div class="library-foot">
        <span><el-icon><Collection /></el-icon> 共 {{ filteredCommands.length }} 条指令</span>
        <span v-if="scope === 'shared'">共享库范围：全部已登录用户</span>
        <span v-else>个人库范围：仅 {{ auth.user?.username }}</span>
      </div>
    </section>

    <CommandDialog v-model="dialogOpen" :command="editingCommand" :scope="scope" @saved="load" />
  </div>
</template>

<style scoped>
.commands-page {
  gap: 18px;
}

.library-hero {
  position: relative;
  min-height: 150px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 30px;
  padding: 26px 30px;
  border-radius: 15px;
  overflow: hidden;
  color: #dcebf4;
  background:
    linear-gradient(rgba(46, 93, 118, 0.1) 1px, transparent 1px),
    linear-gradient(90deg, rgba(46, 93, 118, 0.1) 1px, transparent 1px),
    radial-gradient(circle at 84% 0%, rgba(25, 185, 161, 0.17), transparent 38%),
    linear-gradient(120deg, #0b1726, #0d1e2e);
  background-size:
    32px 32px,
    32px 32px,
    auto,
    auto;
  box-shadow: 0 16px 40px rgba(12, 28, 43, 0.12);
}

.library-hero::after {
  content: '';
  position: absolute;
  width: 300px;
  height: 300px;
  right: -130px;
  top: -170px;
  border-radius: 50%;
  border: 1px solid rgba(25, 185, 161, 0.13);
  box-shadow: 0 0 0 50px rgba(25, 185, 161, 0.025);
}

.library-copy {
  position: relative;
  z-index: 1;
}

.hero-kicker {
  display: flex;
  align-items: center;
  gap: 6px;
  color: #568075;
  font-family: var(--font-mono);
  font-size: 8px;
  letter-spacing: 0.15em;
}

.hero-kicker .el-icon {
  color: var(--teal-bright);
}

.library-copy h2 {
  margin: 12px 0 7px;
  color: #f4fbff;
  font-size: 25px;
  letter-spacing: -0.04em;
  font-weight: 720;
}

.library-copy p {
  margin: 0;
  max-width: 520px;
  color: #7894a7;
  font-size: 11.5px;
  line-height: 1.7;
}

.library-visual {
  position: relative;
  width: 380px;
  flex: 0 0 380px;
  padding: 13px 15px;
  border-radius: 10px;
  border: 1px solid rgba(115, 162, 188, 0.13);
  background: rgba(6, 16, 26, 0.55);
  font-family: var(--font-mono);
  font-size: 9px;
  line-height: 2.1;
  overflow: hidden;
}

.code-line {
  position: relative;
  z-index: 1;
  color: #8099aa;
  white-space: nowrap;
}

.code-line span {
  display: inline-block;
  width: 26px;
  color: #385567;
}

.code-line i {
  font-style: normal;
  margin-right: 5px;
}

.code-line i.teal {
  color: #47cfb5;
}

.code-line i.blue {
  color: #6fa4e0;
}

.code-line i.amber {
  color: #dbb36f;
}

.scanline {
  position: absolute;
  inset: 0;
  background: linear-gradient(transparent 45%, rgba(25, 185, 161, 0.04) 50%, transparent 55%);
  background-size: 100% 40px;
  animation: scan 5s linear infinite;
}

@keyframes scan {
  from {
    background-position: 0 -40px;
  }
  to {
    background-position: 0 120px;
  }
}

.library-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 18px;
  border-bottom: 1px solid var(--line);
  flex-wrap: wrap;
}

.scope-switch {
  display: flex;
  padding: 3px;
  gap: 3px;
  border-radius: 10px;
  background: #f1f5f8;
  border: 1px solid #e9eff4;
}

.scope-switch button {
  height: 34px;
  padding: 0 13px;
  display: flex;
  align-items: center;
  gap: 6px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  color: #718397;
  cursor: pointer;
  font-size: 11.5px;
  font-weight: 550;
  transition: all 0.16s ease;
}

.scope-switch button.active {
  background: #fff;
  color: #1b6459;
  box-shadow: 0 2px 8px rgba(19, 41, 61, 0.08);
}

.scope-switch button small {
  min-width: 18px;
  height: 17px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 5px;
  background: #e7f6f3;
  color: #11907c;
  font-family: var(--font-mono);
  font-size: 8px;
}

.scope-lock {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  margin-left: 3px;
  padding: 2px 5px;
  border-radius: 4px;
  background: #f0f3f7;
  color: #8495a6;
  font-size: 8px;
}

.toolbar-right {
  display: flex;
  align-items: center;
  gap: 9px;
}

.search-box {
  width: 245px;
}

.scope-note {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 20px;
  color: #7d8f9f;
  font-size: 10.5px;
  background: #fbfcfd;
  border-bottom: 1px solid #eef3f6;
}

.scope-icon {
  width: 21px;
  height: 21px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  background: #edf6f4;
  color: var(--teal);
  font-size: 11px;
}

.scope-icon.shared {
  background: #eef1fb;
  color: #4f6bcc;
}

.scope-readonly {
  margin-left: auto;
  display: flex;
  align-items: center;
  gap: 4px;
  color: #a0acb9;
}

.command-list {
  min-height: 300px;
}

.command-row {
  display: flex;
  align-items: flex-start;
  gap: 14px;
  padding: 18px 20px;
  border-bottom: 1px solid #f0f4f7;
  transition: background 0.15s ease;
}

.command-row:hover {
  background: #fbfdfd;
}

.command-icon {
  width: 38px;
  height: 38px;
  flex: 0 0 38px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #f1f7f6;
  border: 1px solid #e4efec;
  color: var(--teal);
  font-family: var(--font-mono);
  font-size: 11px;
  font-weight: 700;
}

.command-icon.shared {
  background: #f2f4fc;
  border-color: #e5e9f7;
  color: #5a73cf;
}

.command-main {
  flex: 1;
  min-width: 0;
}

.command-title-line {
  display: flex;
  align-items: baseline;
  gap: 10px;
}

.command-title-line h4 {
  margin: 0;
  font-size: 13px;
  font-weight: 650;
  color: #1d2d40;
}

.command-time {
  color: #a3b0be;
  font-size: 9px;
}

.command-preview {
  display: block;
  margin-top: 7px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #4d6d68;
  background: #f7faf9;
  border: 1px solid #edf3f1;
  border-radius: 6px;
  padding: 5px 8px;
  font-family: var(--font-mono);
  font-size: 10px;
  line-height: 1.5;
}

.command-description {
  margin: 7px 0 0;
  color: #8a9aa9;
  font-size: 10.5px;
  line-height: 1.55;
}

.command-targets {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  margin-top: 9px;
}

.target-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 7px;
  border-radius: 5px;
  background: #f2f6f9;
  color: #667b8e;
  font-size: 9px;
  font-weight: 500;
}

.target-chip.empty {
  background: #fbf8f2;
  color: #b08b51;
}

.target-dot {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #5ec1af;
}

.target-dot.wildcard {
  background: #6c84df;
}

.command-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  flex: 0 0 auto;
  padding-top: 1px;
}

.command-actions :deep(.el-button) {
  font-size: 10.5px;
}

.readonly-label {
  display: flex;
  align-items: center;
  gap: 4px;
  color: #a2afbc;
  font-size: 9.5px;
}

.empty-command {
  padding: 64px 20px;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
}

.empty-code {
  font-family: var(--font-mono);
  color: #c5d3dd;
  margin-bottom: 14px;
  font-size: 18px;
}

.empty-code span {
  color: #a9c8c1;
}

.empty-code i {
  color: var(--teal);
  font-style: normal;
  margin: 0 5px;
}

.empty-code b {
  animation: blink 1.2s steps(1) infinite;
}

@keyframes blink {
  50% {
    opacity: 0.2;
  }
}

.empty-command h3 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
}

.empty-command p {
  margin: 7px 0 16px;
  color: var(--muted);
  font-size: 11px;
}

.library-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 11px 20px;
  color: #99a7b5;
  font-size: 9.5px;
  border-top: 1px solid #f3f6f8;
}

.library-foot span:first-child {
  display: flex;
  align-items: center;
  gap: 5px;
}

@media (max-width: 1000px) {
  .library-visual {
    display: none;
  }
}

@media (max-width: 700px) {
  .library-hero {
    padding: 22px;
  }

  .library-copy h2 {
    font-size: 22px;
  }

  .toolbar-right {
    width: 100%;
  }

  .search-box {
    flex: 1;
  }

  .command-row {
    padding: 15px;
  }

  .command-actions {
    flex-direction: column;
    align-items: flex-end;
  }

  .library-foot span:last-child {
    display: none;
  }
}
</style>
