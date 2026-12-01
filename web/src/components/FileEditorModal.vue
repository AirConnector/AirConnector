<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Close, Document, Download, FolderOpened, Loading, Select } from '@element-plus/icons-vue'
import { basicSetup } from 'codemirror'
import { EditorState } from '@codemirror/state'
import { EditorView, keymap } from '@codemirror/view'
import { StreamLanguage } from '@codemirror/language'
import { oneDark } from '@codemirror/theme-one-dark'
import { javascript } from '@codemirror/lang-javascript'
import { json } from '@codemirror/lang-json'
import { python } from '@codemirror/lang-python'
import { go } from '@codemirror/lang-go'
import { html } from '@codemirror/lang-html'
import { xml } from '@codemirror/lang-xml'
import { yaml } from '@codemirror/lang-yaml'
import { shell } from '@codemirror/legacy-modes/mode/shell'
import { nginx } from '@codemirror/legacy-modes/mode/nginx'
import { properties } from '@codemirror/legacy-modes/mode/properties'
import { dockerFile } from '@codemirror/legacy-modes/mode/dockerfile'
import { toml } from '@codemirror/legacy-modes/mode/toml'
import { css } from '@codemirror/legacy-modes/mode/css'
import { sql } from '@codemirror/legacy-modes/mode/sql'
import { sftpApi } from '@/api/sftp'
import { apiError, fetchAccessTicket, sftpDownloadURL } from '@/api/client'
import { formatBytes } from '@/utils/format'
import type { SFTPEntry } from '@/types'

const props = defineProps<{
  modelValue: boolean
  hostId: number
  entry: SFTPEntry | null
  line?: number
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  saved: [path: string]
}>()

const editorHost = ref<HTMLDivElement>()
const loading = ref(false)
const saving = ref(false)
const errorMessage = ref('')
const content = ref('')
const originalContent = ref('')
const loadedSize = ref(0)
const mode = ref('')
const dirty = computed(() => content.value !== originalContent.value)
const fileName = computed(() => props.entry?.name || '')
const filePath = computed(() => props.entry?.path || '')
const extension = computed(() => {
  const name = fileName.value.toLowerCase()
  if (name === 'dockerfile') return 'dockerfile'
  const ext = name.includes('.') ? name.split('.').pop() || '' : ''
  return ext
})

const languageName = computed(() => {
  const ext = extension.value
  if (['sh', 'bash', 'zsh', 'fish'].includes(ext)) return 'Shell'
  if (['conf', 'nginx'].includes(ext) || fileName.value.includes('nginx')) return 'Nginx / Config'
  if (['yaml', 'yml'].includes(ext)) return 'YAML'
  if (ext === 'json') return 'JSON'
  if (ext === 'py') return 'Python'
  if (ext === 'go') return 'Go'
  if (['js', 'mjs', 'cjs', 'ts', 'tsx', 'jsx', 'vue'].includes(ext)) return 'JavaScript / TypeScript'
  if (['html', 'htm'].includes(ext)) return 'HTML'
  if (ext === 'xml') return 'XML'
  if (['ini', 'properties', 'env', 'cfg'].includes(ext)) return 'INI / Properties'
  if (ext === 'toml') return 'TOML'
  if (ext === 'css') return 'CSS'
  if (ext === 'sql') return 'SQL'
  if (ext === 'dockerfile') return 'Dockerfile'
  return 'Plain Text'
})

let editorView: EditorView | null = null

function languageExtension() {
  const ext = extension.value
  const name = fileName.value.toLowerCase()
  if (['sh', 'bash', 'zsh', 'fish'].includes(ext)) return StreamLanguage.define(shell)
  if (['conf', 'nginx'].includes(ext) || name.includes('nginx')) return StreamLanguage.define(nginx)
  if (['ini', 'properties', 'env', 'cfg'].includes(ext)) return StreamLanguage.define(properties)
  if (name === 'dockerfile') return StreamLanguage.define(dockerFile)
  if (ext === 'toml') return StreamLanguage.define(toml)
  if (ext === 'css') return StreamLanguage.define(css)
  if (ext === 'sql') return StreamLanguage.define(sql as unknown as typeof shell)
  if (['yaml', 'yml'].includes(ext)) return yaml()
  if (ext === 'json') return json()
  if (ext === 'py') return python()
  if (ext === 'go') return go()
  if (['html', 'htm'].includes(ext)) return html()
  if (ext === 'xml') return xml()
  if (['js', 'mjs', 'cjs', 'ts', 'tsx', 'jsx', 'vue'].includes(ext)) {
    return javascript({ typescript: ['ts', 'tsx'].includes(ext), jsx: ['jsx', 'tsx'].includes(ext) })
  }
  return []
}

function destroyEditor() {
  editorView?.destroy()
  editorView = null
}

function createEditor() {
  if (!editorHost.value) return
  destroyEditor()
  const saveKeymap = keymap.of([
    {
      key: 'Mod-s',
      preventDefault: true,
      run: () => {
        void save()
        return true
      },
    },
  ])
  const state = EditorState.create({
    doc: content.value,
    extensions: [
      saveKeymap,
      basicSetup,
      oneDark,
      languageExtension(),
      EditorView.updateListener.of((update) => {
        if (update.docChanged) content.value = update.state.doc.toString()
      }),
      EditorView.theme(
        {
          '&': {
            height: '100%',
            backgroundColor: '#0a1725',
            color: '#c9dae5',
          },
          '.cm-scroller': {
            fontFamily: '"JetBrains Mono", "SFMono-Regular", "Cascadia Code", "Noto Sans Mono CJK SC", Menlo, Consolas, monospace',
            fontSize: '12.5px',
            lineHeight: '1.65',
            overflow: 'auto',
          },
          '.cm-content': {
            padding: '16px 0',
            caretColor: '#2ed3b6',
          },
          '.cm-gutters': {
            backgroundColor: '#08131f',
            color: '#456175',
            border: 'none',
            paddingLeft: '4px',
          },
          '.cm-activeLineGutter': {
            backgroundColor: '#0e2131',
            color: '#7d9bb0',
          },
          '.cm-activeLine': {
            backgroundColor: '#0d2030',
          },
          '.cm-selectionBackground, &.cm-focused .cm-selectionBackground, ::selection': {
            backgroundColor: '#1d5656 !important',
          },
          '.cm-cursor': {
            borderLeftColor: '#2ed3b6',
          },
          '.cm-tooltip': {
            backgroundColor: '#102738',
            border: '1px solid #1c3b4e',
          },
        },
        { dark: true },
      ),
    ],
  })
  editorView = new EditorView({ state, parent: editorHost.value })
  editorView.focus()
  if (props.line && props.line > 0) {
    const lineNumber = Math.min(props.line, state.doc.lines)
    const position = state.doc.line(lineNumber).from
    editorView.dispatch({
      selection: { anchor: position },
      effects: EditorView.scrollIntoView(position, { y: 'center' }),
    })
  }
}

async function load() {
  if (!props.entry) return
  loading.value = true
  errorMessage.value = ''
  content.value = ''
  originalContent.value = ''
  try {
    const response = await sftpApi.read(props.hostId, props.entry.path)
    content.value = response.content
    originalContent.value = response.content
    loadedSize.value = response.size
    mode.value = response.mode
    await nextTick()
    window.setTimeout(() => {
      createEditor()
      setTimeout(() => editorView?.requestMeasure(), 120)
    }, 60)
  } catch (error) {
    errorMessage.value = apiError(error)
  } finally {
    loading.value = false
  }
}

async function save() {
  if (saving.value || loading.value || errorMessage.value || !props.entry) return
  if (!dirty.value) {
    ElMessage.info('文件没有变化')
    return
  }
  saving.value = true
  try {
    await sftpApi.write(props.hostId, props.entry.path, content.value)
    originalContent.value = content.value
    loadedSize.value = new TextEncoder().encode(content.value).length
    ElMessage.success('文件已保存')
    emit('saved', props.entry.path)
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    saving.value = false
  }
}

async function close() {
  if (saving.value) return
  if (dirty.value) {
    try {
      await ElMessageBox.confirm('当前修改尚未保存，关闭后将丢失这些更改。', '放弃未保存的修改？', {
        type: 'warning',
        confirmButtonText: '放弃并关闭',
        cancelButtonText: '继续编辑',
      })
    } catch {
      return
    }
  }
  emit('update:modelValue', false)
}

async function download() {
  if (!props.entry) return
  try {
    const ticket = await fetchAccessTicket()
    const link = document.createElement('a')
    link.href = sftpDownloadURL(props.hostId, props.entry.path, ticket)
    link.style.display = 'none'
    document.body.appendChild(link)
    link.click()
    link.remove()
  } catch (error) {
    ElMessage.error(apiError(error))
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      void load()
    } else {
      destroyEditor()
    }
  },
)

onBeforeUnmount(destroyEditor)
</script>

<template>
  <el-drawer
    :model-value="modelValue"
    direction="rtl"
    size="82%"
    :with-header="false"
    :close-on-click-modal="false"
    :close-on-press-escape="false"
    destroy-on-close
    class="file-editor-drawer"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="editor-shell">
      <header class="editor-toolbar">
        <div class="file-ident">
          <span class="file-icon" :class="{ config: ['conf', 'yaml', 'yml', 'ini'].includes(extension) }">
            <el-icon><Document /></el-icon>
          </span>
          <div class="file-copy">
            <div class="file-title-line">
              <strong>{{ fileName }}</strong>
              <span v-if="dirty" class="dirty-dot"><i />未保存</span>
              <span v-else class="saved-tag"><el-icon><Select /></el-icon>已同步</span>
            </div>
            <span class="file-path mono">{{ filePath }}</span>
          </div>
        </div>

        <div class="file-meta">
          <span class="meta-pill">{{ languageName }}</span>
          <span class="meta-pill">{{ mode ? `mode ${mode}` : '—' }}</span>
          <span class="meta-pill">{{ formatBytes(loadedSize) }}</span>
        </div>

        <div class="editor-actions">
          <span class="save-hint"><kbd>Ctrl</kbd><kbd>S</kbd> 保存</span>
          <el-button size="small" :icon="Download" :disabled="loading" @click="download">下载</el-button>
          <el-button type="primary" size="small" :loading="saving" :disabled="loading || Boolean(errorMessage)" @click="save">
            保存更改
          </el-button>
          <button type="button" class="editor-close" title="关闭编辑器" @click="close">
            <el-icon><Close /></el-icon>
          </button>
        </div>
      </header>

      <div class="editor-body">
        <div v-if="loading" class="editor-state">
          <el-icon class="spinner"><Loading /></el-icon>
          <strong>正在读取远程文件…</strong>
          <p>文件内容将通过 SFTP 流式读取</p>
        </div>

        <div v-else-if="errorMessage" class="editor-state error">
          <div class="state-icon"><el-icon><FolderOpened /></el-icon></div>
          <strong>无法在线编辑该文件</strong>
          <p>{{ errorMessage }}</p>
          <el-button size="small" :icon="Download" @click="download">下载文件</el-button>
        </div>

        <div v-show="!loading && !errorMessage" ref="editorHost" class="codemirror-host" />
      </div>

      <footer class="editor-footer">
        <div class="footer-left">
          <span><i class="status-dot" /> SFTP 在线编辑</span>
          <span class="footer-divider" />
          <span>UTF-8</span>
          <span class="footer-divider" />
          <span>LF</span>
          <span class="footer-divider" />
          <span>{{ content.split('\n').length }} 行</span>
        </div>
        <div class="footer-right">
          <span>在线编辑限制 5 MB</span>
          <span class="footer-divider" />
          <span class="mono">CTRL+S</span>
        </div>
      </footer>
    </div>
  </el-drawer>
</template>

<style scoped>
.editor-shell {
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #0a1725;
}

.editor-toolbar {
  flex: 0 0 68px;
  min-height: 68px;
  padding: 0 18px;
  display: flex;
  align-items: center;
  gap: 17px;
  border-bottom: 1px solid #183244;
  background:
    radial-gradient(circle at 80% 0%, rgba(25, 185, 161, 0.06), transparent 35%),
    #0b1927;
}

.file-ident {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex: 1;
}

.file-icon {
  width: 35px;
  height: 35px;
  flex: 0 0 35px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  border: 1px solid #1c3b4c;
  background: #0e2734;
  color: #58c2b0;
  font-size: 15px;
}

.file-icon.config {
  color: #c4a15c;
  border-color: #3a3426;
  background: #241f16;
}

.file-copy {
  min-width: 0;
}

.file-title-line {
  display: flex;
  align-items: center;
  gap: 9px;
}

.file-title-line strong {
  color: #e0eff6;
  font-size: 13px;
  font-weight: 600;
}

.file-path {
  display: block;
  margin-top: 3px;
  max-width: 440px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #526f82;
  font-size: 8.5px;
}

.dirty-dot {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: #d9a756;
  font-size: 8px;
}

.dirty-dot i {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #e0ad57;
}

.saved-tag {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  color: #4aa891;
  font-size: 8px;
}

.file-meta {
  display: flex;
  align-items: center;
  gap: 5px;
}

.meta-pill {
  padding: 4px 7px;
  border-radius: 5px;
  border: 1px solid #193446;
  background: #0d2231;
  color: #66859a;
  font-family: var(--font-mono);
  font-size: 7.5px;
  white-space: nowrap;
}

.editor-actions {
  display: flex;
  align-items: center;
  gap: 7px;
  flex: 0 0 auto;
}

.save-hint {
  display: flex;
  align-items: center;
  gap: 2px;
  margin-right: 3px;
  color: #496579;
  font-size: 7.5px;
}

kbd {
  padding: 1px 3px;
  border-radius: 3px;
  border: 1px solid #1b384b;
  background: #0e2232;
  color: #68879a;
  font-family: var(--font-mono);
  font-size: 6.5px;
}

.editor-close {
  width: 28px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid #1b3547;
  border-radius: 6px;
  background: transparent;
  color: #6c889a;
  cursor: pointer;
  font-size: 11px;
}

.editor-close:hover {
  border-color: #5b3038;
  background: #2a1b21;
  color: #d28188;
}

.editor-actions :deep(.el-button) {
  background: #102737;
  border-color: #1b3c4e;
  color: #85a3b5;
}

.editor-actions :deep(.el-button:hover) {
  background: #143243;
  border-color: #27576a;
  color: #b5d5e2;
}

.editor-actions :deep(.el-button--primary) {
  background: #0d9d88;
  border-color: #0d9d88;
  color: #fff;
  box-shadow: 0 5px 14px rgba(13, 157, 136, 0.16);
}

.editor-actions :deep(.el-button--primary:hover) {
  background: #0b8a77;
  border-color: #0b8a77;
}

.editor-body {
  flex: 1;
  min-height: 0;
  position: relative;
  background: #0a1725;
}

.codemirror-host {
  height: 100%;
}

.codemirror-host :deep(.cm-editor) {
  height: 100%;
}

.codemirror-host :deep(.cm-scroller) {
  overflow: auto;
}

.editor-state {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  color: #678295;
}

.editor-state .spinner {
  font-size: 25px;
  margin-bottom: 12px;
  color: var(--teal-bright);
  animation: spin 1s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

.editor-state strong {
  color: #b7d0dc;
  font-size: 12px;
  font-weight: 600;
}

.editor-state p {
  margin: 6px 0 13px;
  color: #5b788b;
  font-size: 9.5px;
}

.editor-state.error .state-icon {
  width: 48px;
  height: 48px;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 12px;
  border-radius: 12px;
  background: #241c1e;
  border: 1px solid #402b30;
  color: #c8787f;
  font-size: 20px;
}

.editor-footer {
  flex: 0 0 29px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 15px;
  border-top: 1px solid #152d3e;
  background: #08131f;
  color: #4e6b7e;
  font-family: var(--font-mono);
  font-size: 7.5px;
}

.footer-left,
.footer-right {
  display: flex;
  align-items: center;
  gap: 7px;
}

.footer-left > span:first-child {
  display: flex;
  align-items: center;
  gap: 5px;
}

.status-dot {
  width: 4px;
  height: 4px;
  border-radius: 50%;
  background: #2cbfa5;
  box-shadow: 0 0 0 2px rgba(44, 191, 165, 0.1);
}

.footer-divider {
  width: 1px;
  height: 8px;
  background: #183447;
}

@media (max-width: 900px) {
  .editor-toolbar {
    flex-wrap: wrap;
    height: auto;
    min-height: 68px;
    padding: 10px 14px;
    gap: 8px;
  }

  .file-meta,
  .save-hint {
    display: none;
  }

  .file-ident {
    flex-basis: 55%;
  }

  .editor-actions {
    margin-left: auto;
  }

  .file-path {
    max-width: 240px;
  }
}
</style>

<style>
.file-editor-drawer .el-drawer__body {
  padding: 0;
  overflow: hidden;
  background: #0a1725;
}
</style>
