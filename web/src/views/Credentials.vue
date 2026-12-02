<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { NButton, NDataTable, NIcon, NInput, NModal, NSpace, NTag, type DataTableColumns } from 'naive-ui'
import { Copy, KeyRound, LockKeyhole, Pencil, Plus, Search, Sparkles, Trash2 } from 'lucide-vue-next'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { copyText } from '@/utils/clipboard'
import { relativeTime } from '@/utils/format'
import { dialog, message } from '@/utils/naiveApi'
import CredentialDialog from '@/components/CredentialDialog.vue'
import GenerateKeyDialog from '@/components/GenerateKeyDialog.vue'
import type { Credential } from '@/types'

const loading = ref(false)
const credentials = ref<Credential[]>([])
const search = ref('')
const dialogOpen = ref(false)
const editing = ref<Credential | null>(null)
const generateOpen = ref(false)
const publicKeyOpen = ref(false)
const publicKey = ref('')
const publicKeyName = ref('')

const filtered = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  if (!keyword) return credentials.value
  return credentials.value.filter((item) => item.name.toLowerCase().includes(keyword))
})
const keyCount = computed(() => credentials.value.filter((item) => item.auth_type === 'key').length)
const columns = computed<DataTableColumns<Credential>>(() => [
  {
    title: '凭据', key: 'name', minWidth: 220,
    render: (row) => h('div', { class: 'credential-cell' }, [
      h('span', { class: ['credential-icon', row.auth_type] }, h(NIcon, { size: 17 }, () => h(row.auth_type === 'key' ? KeyRound : LockKeyhole))),
      h('div', [h('strong', row.name), h('small', row.auth_type === 'key' ? 'SSH 私钥' : 'SSH 密码')]),
    ]),
  },
  {
    title: '状态', key: 'auth_type', width: 170,
    render: (row) => h(NSpace, { size: 6, wrap: false }, () => [
      h(NTag, { size: 'small', bordered: false, type: row.auth_type === 'key' ? 'warning' : 'success' }, () => row.auth_type === 'key' ? 'KEY' : 'PASSWORD'),
      row.has_passphrase ? h('span', { class: 'muted-text' }, '有口令') : null,
    ]),
  },
  { title: '更新时间', key: 'updated_at', width: 130, render: (row) => h('span', { class: 'muted-text' }, relativeTime(row.updated_at)) },
  {
    title: '操作', key: 'actions', width: 260, fixed: 'right',
    render: (row) => h(NSpace, { size: 6, wrap: false }, () => [
      row.auth_type === 'key' ? h(NButton, { size: 'small', onClick: () => showPublicKey(row) }, { icon: () => h(NIcon, null, () => h(Copy)), default: () => '公钥' }) : null,
      h(NButton, { size: 'small', onClick: () => openEdit(row) }, { icon: () => h(NIcon, null, () => h(Pencil)), default: () => '编辑' }),
      h(NButton, { size: 'small', type: 'error', secondary: true, 'aria-label': '删除凭据', onClick: () => remove(row) }, { icon: () => h(NIcon, null, () => h(Trash2)) }),
    ]),
  },
])

async function load() {
  loading.value = true
  try { credentials.value = await credentialsApi.list() }
  catch (error) { message.error(apiError(error)) }
  finally { loading.value = false }
}
function openCreate() { editing.value = null; dialogOpen.value = true }
function openEdit(credential: Credential) { editing.value = credential; dialogOpen.value = true }
function remove(credential: Credential) {
  dialog.warning({
    title: '删除凭据',
    content: `确认删除凭据「${credential.name}」？被主机引用的凭据无法删除。`,
    positiveText: '确认删除', negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await credentialsApi.remove(credential.id)
        message.success('凭据已删除')
        await load()
      } catch (error) { message.error(apiError(error)); return false }
    },
  })
}
async function showPublicKey(credential: Credential) {
  try {
    publicKey.value = await credentialsApi.publicKey(credential.id)
    publicKeyName.value = credential.name
    publicKeyOpen.value = true
  } catch (error) { message.error(apiError(error)) }
}
async function copyPublicKey() {
  if (await copyText(publicKey.value)) message.success('公钥已复制')
  else message.error('复制失败')
}
onMounted(load)
</script>

<template>
  <div class="page-shell credentials-page">
    <header class="page-heading">
      <div><h2>凭据库</h2><p>AES-256-GCM 加密存储，可复用到多台主机 · {{ credentials.length }} 条凭据 / {{ keyCount }} 条密钥</p></div>
    </header>
    <section class="section-card management-card">
      <NSpace justify="space-between" align="center" class="management-toolbar" :size="12">
        <NInput v-model:value="search" class="search-input" placeholder="搜索凭据名称" clearable>
          <template #prefix><NIcon><Search /></NIcon></template>
        </NInput>
        <NSpace :size="8">
          <NButton size="small" @click="generateOpen = true"><template #icon><NIcon><Sparkles /></NIcon></template>生成 Ed25519</NButton>
          <NButton size="small" type="primary" @click="openCreate"><template #icon><NIcon><Plus /></NIcon></template>新建凭据</NButton>
        </NSpace>
      </NSpace>
      <NDataTable size="small" :loading="loading" :columns="columns" :data="filtered" :row-key="(row: Credential) => row.id" :scroll-x="760" />
    </section>
    <CredentialDialog v-model="dialogOpen" :credential="editing" @saved="load" />
    <GenerateKeyDialog v-model="generateOpen" @created="load" />
    <NModal v-model:show="publicKeyOpen" preset="card" size="small" title="公钥" class="public-key-modal">
      <NSpace justify="space-between" align="center" class="public-dialog-head">
        <span>{{ publicKeyName }}</span>
        <NButton size="small" @click="copyPublicKey"><template #icon><NIcon><Copy /></NIcon></template>复制</NButton>
      </NSpace>
      <code class="public-core mono">{{ publicKey }}</code>
    </NModal>
  </div>
</template>

<style scoped>
.management-card { background: var(--ac-panel); border-color: var(--ac-border); }
.management-toolbar { padding: 14px 18px; border-bottom: 1px solid var(--ac-border); }
.search-input { width: 260px; }
.credential-cell { display: flex; align-items: center; gap: 10px; }
.credential-icon { width: 34px; height: 34px; display: flex; align-items: center; justify-content: center; border-radius: 8px; background: var(--ac-panel-raised); color: var(--ac-success); }
.credential-icon.key { color: var(--ac-warning); }
.credential-cell strong { display: block; color: var(--ac-text); font-size: 12px; }
.credential-cell small, .muted-text { color: var(--ac-text-muted); font-size: 10px; }
.credential-cell small { display: block; margin-top: 2px; }
.public-key-modal { width: min(620px, calc(100vw - 32px)); }
.public-dialog-head { margin-bottom: 10px; color: var(--ac-text-secondary); }
.public-core { display: block; padding: 12px; border: 1px solid var(--ac-border); border-radius: 8px; background: var(--ac-terminal-bg); color: var(--ac-success); font-size: 10px; line-height: 1.7; word-break: break-all; }
@media (max-width: 760px) { .search-input { width: min(260px, 70vw); } }
</style>
