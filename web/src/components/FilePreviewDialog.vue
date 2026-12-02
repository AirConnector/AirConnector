<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import MarkdownIt from 'markdown-it'
import DOMPurify from 'dompurify'
import { NButton, NCard, NIcon, NModal, NSpin } from 'naive-ui'
import { RotateCcw, RotateCw, X, ZoomIn, ZoomOut } from 'lucide-vue-next'
import { sftpApi } from '@/api/sftp'
import { apiError } from '@/api/client'
import { formatBytes } from '@/utils/format'
import type { SFTPEntry } from '@/types'

const props = defineProps<{ modelValue: boolean; hostId: number; entry: SFTPEntry | null }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()
const imageExtensions = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp'])
const markdownExtensions = new Set(['md', 'markdown'])
const loading = ref(false)
const errorMessage = ref('')
const objectUrl = ref('')
const markdownHtml = ref('')
const zoom = ref(1)
const rotation = ref(0)
const naturalWidth = ref(0)
const naturalHeight = ref(0)
const extension = computed(() => {
  const name = props.entry?.name.toLowerCase() || ''
  return name.includes('.') ? name.split('.').pop() || '' : ''
})
const isImage = computed(() => imageExtensions.has(extension.value))
const isMarkdown = computed(() => markdownExtensions.has(extension.value))
const imageStyle = computed(() => ({ transform: `scale(${zoom.value}) rotate(${rotation.value}deg)` }))
const markdown = new MarkdownIt({ html: false, linkify: true, breaks: true })
const defaultLinkOpen = markdown.renderer.rules.link_open
markdown.renderer.rules.link_open = (tokens, index, options, env, self) => {
  tokens[index].attrSet('target', '_blank')
  tokens[index].attrSet('rel', 'noopener noreferrer')
  if (defaultLinkOpen) return defaultLinkOpen(tokens, index, options, env, self)
  return self.renderToken(tokens, index, options)
}
function releaseObjectUrl() {
  if (objectUrl.value) {
    URL.revokeObjectURL(objectUrl.value)
    objectUrl.value = ''
  }
}
async function load() {
  if (!props.entry) return
  loading.value = true
  errorMessage.value = ''
  markdownHtml.value = ''
  releaseObjectUrl()
  zoom.value = 1
  rotation.value = 0
  naturalWidth.value = 0
  naturalHeight.value = 0
  try {
    const { blob } = await sftpApi.raw(props.hostId, props.entry.path)
    if (isImage.value) objectUrl.value = URL.createObjectURL(blob)
    else if (isMarkdown.value) {
      const text = await blob.text()
      markdownHtml.value = DOMPurify.sanitize(markdown.render(text), {
        USE_PROFILES: { html: true },
        FORBID_TAGS: ['style', 'script', 'iframe', 'object', 'embed', 'form'],
        FORBID_ATTR: ['style'],
      })
    } else errorMessage.value = '该文件类型不支持预览'
  } catch (error) {
    errorMessage.value = apiError(error)
  } finally {
    loading.value = false
  }
}
watch(() => props.modelValue, (open) => {
  if (open) void load()
  else {
    errorMessage.value = ''
    markdownHtml.value = ''
    releaseObjectUrl()
  }
})
function close() { emit('update:modelValue', false) }
function zoomBy(delta: number) { zoom.value = Math.min(4, Math.max(0.25, Math.round((zoom.value + delta) * 100) / 100)) }
function resetImage() { zoom.value = 1; rotation.value = 0 }
function imageLoaded(event: Event) {
  const image = event.target as HTMLImageElement
  naturalWidth.value = image.naturalWidth
  naturalHeight.value = image.naturalHeight
  void nextTick()
}
onBeforeUnmount(releaseObjectUrl)
</script>

<template>
  <NModal :show="modelValue" @update:show="emit('update:modelValue', $event)">
    <NCard class="file-preview-card" :bordered="false" size="small" role="dialog" aria-modal="true">
      <template #header>
        <div class="preview-head">
          <span class="preview-mark">{{ isImage ? 'IMG' : 'MD' }}</span>
          <div><strong>{{ entry?.name }}</strong><span class="mono">{{ entry?.path }}</span></div>
          <span class="preview-size mono">{{ entry ? formatBytes(entry.size) : '' }}</span>
        </div>
      </template>
      <template #header-extra>
        <NButton size="small" quaternary circle aria-label="关闭" @click="close"><template #icon><NIcon><X /></NIcon></template></NButton>
      </template>
      <NSpin :show="loading">
        <div class="preview-body">
          <div v-if="errorMessage" class="preview-error">{{ errorMessage }}</div>
          <div v-else-if="isImage && objectUrl" class="image-stage">
            <div class="image-scroll"><img :src="objectUrl" :style="imageStyle" alt="远程图片预览" @load="imageLoaded" /></div>
            <div class="image-toolbar">
              <span class="resolution mono">{{ naturalWidth }} × {{ naturalHeight }} px</span>
              <NButton size="small" quaternary title="缩小" @click="zoomBy(-0.25)"><template #icon><NIcon><ZoomOut /></NIcon></template></NButton>
              <span class="zoom-value mono">{{ Math.round(zoom * 100) }}%</span>
              <NButton size="small" quaternary title="放大" @click="zoomBy(0.25)"><template #icon><NIcon><ZoomIn /></NIcon></template></NButton>
              <NButton size="small" quaternary title="旋转" @click="rotation = (rotation + 90) % 360"><template #icon><NIcon><RotateCw /></NIcon></template></NButton>
              <NButton size="small" quaternary title="重置" @click="resetImage"><template #icon><NIcon><RotateCcw /></NIcon></template></NButton>
            </div>
          </div>
          <div v-else-if="isMarkdown" class="markdown-stage"><article class="markdown-body" v-html="markdownHtml" /></div>
          <div v-else class="preview-error">该文件类型不支持预览</div>
        </div>
      </NSpin>
    </NCard>
  </NModal>
</template>

<style scoped>
.file-preview-card { width: min(960px, 92vw); max-height: 90vh; background: var(--ac-panel); color: var(--ac-text); }
.preview-head { display: flex; gap: 10px; align-items: center; }
.preview-mark { width: 33px; height: 33px; flex: 0 0 33px; display: inline-flex; align-items: center; justify-content: center; border-radius: 8px; background: var(--ac-panel-raised); color: var(--ac-primary); font-family: var(--font-mono); font-size: 8px; font-weight: 700; }
.preview-head > div { max-width: 680px; display: flex; flex-direction: column; gap: 3px; }
.preview-head strong { color: var(--ac-text); font-size: 11px; font-weight: 650; }
.preview-head .mono { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ac-text-muted); font-family: var(--font-mono); font-size: 7.5px; }
.preview-size { margin-left: auto; color: var(--ac-text-muted); font-size: 8px; }
.preview-body { min-height: 260px; }
.preview-error { padding: 45px 20px; color: var(--ac-error); text-align: center; font-size: 11px; }
.image-stage { display: flex; flex-direction: column; gap: 8px; }
.image-scroll { height: min(62vh, 620px); display: flex; align-items: center; justify-content: center; overflow: auto; border-radius: 9px; background: var(--ac-terminal-bg); }
.image-scroll img { max-width: 92%; max-height: 92%; display: block; transition: transform .18s ease; transform-origin: center; }
.image-toolbar { display: flex; align-items: center; justify-content: flex-end; gap: 5px; padding-top: 2px; }
.resolution { margin-right: auto; color: var(--ac-text-muted); font-size: 8px; }
.zoom-value { min-width: 40px; color: var(--ac-text-secondary); font-size: 8px; text-align: center; }
.markdown-stage { max-height: min(68vh, 700px); overflow-y: auto; padding: 20px 24px; border-radius: 9px; border: 1px solid var(--ac-border-soft); background: var(--ac-panel-inset); }
.markdown-body { color: var(--ac-text-secondary); font-size: 11px; line-height: 1.75; }
.markdown-body :deep(h1), .markdown-body :deep(h2), .markdown-body :deep(h3) { color: var(--ac-text); line-height: 1.35; }
.markdown-body :deep(h1) { padding-bottom: 9px; border-bottom: 1px solid var(--ac-border-soft); font-size: 22px; }
.markdown-body :deep(h2) { margin-top: 24px; font-size: 17px; }
.markdown-body :deep(h3) { font-size: 13px; }
.markdown-body :deep(a) { color: var(--ac-primary); }
.markdown-body :deep(code) { padding: 2px 5px; border-radius: 4px; background: var(--ac-panel-raised); color: var(--ac-accent); font-family: var(--font-mono); font-size: 9.5px; }
.markdown-body :deep(pre) { padding: 12px; overflow-x: auto; border-radius: 7px; background: var(--ac-terminal-bg); color: var(--ac-text); }
.markdown-body :deep(pre code) { padding: 0; background: transparent; color: inherit; }
.markdown-body :deep(blockquote) { margin: 12px 0; padding: 4px 12px; border-left: 3px solid var(--ac-primary); background: var(--ac-panel-raised); color: var(--ac-text-secondary); }
.markdown-body :deep(table) { width: 100%; border-collapse: collapse; font-size: 9.5px; }
.markdown-body :deep(th), .markdown-body :deep(td) { padding: 6px 8px; border: 1px solid var(--ac-border); text-align: left; }
.markdown-body :deep(img) { max-width: 100%; }
</style>
