<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import MarkdownIt from 'markdown-it'
import DOMPurify from 'dompurify'
import {
  Close,
  Download,
  RefreshRight,
  ZoomIn,
  ZoomOut,
} from '@element-plus/icons-vue'
import { sftpApi } from '@/api/sftp'
import { apiError } from '@/api/client'
import { formatBytes } from '@/utils/format'
import type { SFTPEntry } from '@/types'

const props = defineProps<{
  modelValue: boolean
  hostId: number
  entry: SFTPEntry | null
}>()
const emit = defineEmits<{
  'update:modelValue': [value: boolean]
}>()

const imageExtensions = new Set(['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg'])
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
const imageStyle = computed(() => ({
  transform: `scale(${zoom.value}) rotate(${rotation.value}deg)`,
}))

const markdown = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
})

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
    if (isImage.value) {
      objectUrl.value = URL.createObjectURL(blob)
    } else if (isMarkdown.value) {
      const text = await blob.text()
      markdownHtml.value = DOMPurify.sanitize(markdown.render(text), {
        USE_PROFILES: { html: true },
        FORBID_TAGS: ['style', 'script', 'iframe', 'object', 'embed', 'form'],
        FORBID_ATTR: ['style'],
      })
    } else {
      errorMessage.value = '该文件类型不支持预览'
    }
  } catch (error) {
    errorMessage.value = apiError(error)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) void load()
    else {
      errorMessage.value = ''
      markdownHtml.value = ''
      releaseObjectUrl()
    }
  },
)

function close() {
  emit('update:modelValue', false)
}

function zoomBy(delta: number) {
  zoom.value = Math.min(4, Math.max(0.25, Math.round((zoom.value + delta) * 100) / 100))
}

function resetImage() {
  zoom.value = 1
  rotation.value = 0
}

function imageLoaded(event: Event) {
  const image = event.target as HTMLImageElement
  naturalWidth.value = image.naturalWidth
  naturalHeight.value = image.naturalHeight
  void nextTick()
}

onBeforeUnmount(releaseObjectUrl)
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    width="min(960px, 92vw)"
    top="5vh"
    append-to-body
    destroy-on-close
    class="file-preview-dialog"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <template #header>
      <div class="preview-head">
        <span class="preview-mark">{{ isImage ? 'IMG' : 'MD' }}</span>
        <div>
          <strong>{{ entry?.name }}</strong>
          <span class="mono">{{ entry?.path }}</span>
        </div>
        <span class="preview-size mono">{{ entry ? formatBytes(entry.size) : '' }}</span>
      </div>
    </template>

    <div v-loading="loading" class="preview-body">
      <div v-if="errorMessage" class="preview-error">{{ errorMessage }}</div>
      <div v-else-if="isImage && objectUrl" class="image-stage">
        <div class="image-scroll">
          <img
            :src="objectUrl"
            :style="imageStyle"
            alt="远程图片预览"
            @load="imageLoaded"
          />
        </div>
        <div class="image-toolbar">
          <span class="resolution mono">{{ naturalWidth }} × {{ naturalHeight }} px</span>
          <button type="button" title="缩小" @click="zoomBy(-0.25)"><el-icon><ZoomOut /></el-icon></button>
          <span class="zoom-value mono">{{ Math.round(zoom * 100) }}%</span>
          <button type="button" title="放大" @click="zoomBy(0.25)"><el-icon><ZoomIn /></el-icon></button>
          <button type="button" title="旋转" @click="rotation = (rotation + 90) % 360"><el-icon><RefreshRight /></el-icon></button>
          <button type="button" title="重置" @click="resetImage"><el-icon><Refresh /></el-icon></button>
        </div>
      </div>
      <div v-else-if="isMarkdown" class="markdown-stage">
        <article class="markdown-body" v-html="markdownHtml" />
      </div>
      <div v-else class="preview-error">该文件类型不支持预览</div>
    </div>
  </el-dialog>
</template>

<style scoped>
.preview-head {
  display: flex;
  gap: 10px;
  align-items: center;
}

.preview-mark {
  width: 33px;
  height: 33px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 8px;
  background: #eef7f4;
  color: #2a8d7b;
  font-family: var(--font-mono);
  font-size: 8px;
  font-weight: 700;
}

.preview-head > div {
  max-width: 680px;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.preview-head strong {
  color: #344b5e;
  font-size: 11px;
  font-weight: 650;
}

.preview-head .mono {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #97a6b2;
  font-family: var(--font-mono);
  font-size: 7.5px;
}

.preview-size {
  margin-left: auto;
  color: #9eacb7;
  font-size: 8px;
}

.preview-body {
  min-height: 260px;
}

.preview-error {
  padding: 45px 20px;
  color: #b0575e;
  text-align: center;
  font-size: 11px;
}

.image-stage {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.image-scroll {
  height: min(62vh, 620px);
  display: flex;
  align-items: center;
  justify-content: center;
  overflow: auto;
  border-radius: 9px;
  background:
    linear-gradient(45deg, #13283a 25%, transparent 25%, transparent 75%, #13283a 75%),
    linear-gradient(45deg, #13283a 25%, #0c1b2a 25%, #0c1b2a 75%, #13283a 75%);
  background-position: 0 0, 8px 8px;
  background-size: 16px 16px;
}

.image-scroll img {
  max-width: 92%;
  max-height: 92%;
  display: block;
  transition: transform .18s ease;
  transform-origin: center;
}

.image-toolbar {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 5px;
  padding-top: 2px;
}

.image-toolbar button {
  width: 27px;
  height: 27px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid #e2eaf0;
  border-radius: 6px;
  background: #f9fbfc;
  color: #698090;
  cursor: pointer;
}

.image-toolbar button:hover {
  border-color: #cbe3dc;
  color: #238c78;
}

.resolution {
  margin-right: auto;
  color: #96a5b2;
  font-size: 8px;
}

.zoom-value {
  min-width: 40px;
  color: #718798;
  font-size: 8px;
  text-align: center;
}

.markdown-stage {
  max-height: min(68vh, 700px);
  overflow-y: auto;
  padding: 20px 24px;
  border-radius: 9px;
  border: 1px solid #e9eff3;
  background: #fff;
}

.markdown-body {
  color: #43596b;
  font-size: 11px;
  line-height: 1.75;
}

.markdown-body :deep(h1),
.markdown-body :deep(h2),
.markdown-body :deep(h3) {
  color: #253d52;
  line-height: 1.35;
}

.markdown-body :deep(h1) {
  padding-bottom: 9px;
  border-bottom: 1px solid #edf1f4;
  font-size: 22px;
}

.markdown-body :deep(h2) {
  margin-top: 24px;
  font-size: 17px;
}

.markdown-body :deep(h3) {
  font-size: 13px;
}

.markdown-body :deep(a) {
  color: #178b76;
}

.markdown-body :deep(code) {
  padding: 2px 5px;
  border-radius: 4px;
  background: #f2f6f8;
  color: #a84d58;
  font-family: var(--font-mono);
  font-size: 9.5px;
}

.markdown-body :deep(pre) {
  padding: 12px;
  overflow-x: auto;
  border-radius: 7px;
  background: #0c1b2a;
  color: #b8d7d5;
}

.markdown-body :deep(pre code) {
  padding: 0;
  background: transparent;
  color: inherit;
}

.markdown-body :deep(blockquote) {
  margin: 12px 0;
  padding: 4px 12px;
  border-left: 3px solid #86cbbd;
  background: #f7fbfa;
  color: #7a908c;
}

.markdown-body :deep(table) {
  width: 100%;
  border-collapse: collapse;
  font-size: 9.5px;
}

.markdown-body :deep(th),
.markdown-body :deep(td) {
  padding: 6px 8px;
  border: 1px solid #e7edf1;
  text-align: left;
}

.markdown-body :deep(img) {
  max-width: 100%;
}
</style>
