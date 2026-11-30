<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  CopyDocument,
  Delete,
  Edit,
  Key,
  Lock,
  MagicStick,
  Plus,
  Search,
} from '@element-plus/icons-vue'
import { credentialsApi } from '@/api/credentials'
import { apiError } from '@/api/client'
import { copyText } from '@/utils/clipboard'
import { relativeTime } from '@/utils/format'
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

async function load() {
  loading.value = true
  try {
    credentials.value = await credentialsApi.list()
  } catch (error) {
    ElMessage.error(apiError(error))
  } finally {
    loading.value = false
  }
}

function openCreate() {
  editing.value = null
  dialogOpen.value = true
}

function openEdit(credential: Credential) {
  editing.value = credential
  dialogOpen.value = true
}

async function remove(credential: Credential) {
  try {
    await ElMessageBox.confirm(`确认删除凭据「${credential.name}」？被主机引用的凭据无法删除。`, '删除凭据', {
      type: 'warning',
      confirmButtonText: '确认删除',
      cancelButtonText: '取消',
      confirmButtonClass: 'el-button--danger',
    })
    await credentialsApi.remove(credential.id)
    ElMessage.success('凭据已删除')
    await load()
  } catch (error) {
    if (error !== 'cancel' && error !== 'close') ElMessage.error(apiError(error))
  }
}

async function showPublicKey(credential: Credential) {
  try {
    publicKey.value = await credentialsApi.publicKey(credential.id)
    publicKeyName.value = credential.name
    publicKeyOpen.value = true
  } catch (error) {
    ElMessage.error(apiError(error))
  }
}

async function copyPublicKey() {
  if (await copyText(publicKey.value)) ElMessage.success('公钥已复制')
  else ElMessage.error('复制失败')
}

onMounted(load)
</script>

<template>
  <div class="page-shell credentials-page">
    <section class="vault-hero">
      <div class="vault-icon"><el-icon><Lock /></el-icon></div>
      <div class="vault-copy">
        <span>ENCRYPTED CREDENTIAL VAULT</span>
        <h2>凭据库</h2>
        <p>集中管理密码与 SSH 私钥，可绑定到多台主机。所有字段以 AES-256-GCM 加密，仅在建立 SSH 连接时解密。</p>
      </div>
      <div class="vault-stats">
        <div><strong>{{ credentials.length }}</strong><span>全部凭据</span></div>
        <div><strong>{{ keyCount }}</strong><span>密钥凭据</span></div>
      </div>
    </section>

    <section class="section-card">
      <div class="vault-toolbar">
        <div class="toolbar-head">
          <el-input v-model="search" class="vault-search" placeholder="搜索凭据名称" clearable :prefix-icon="Search" />
        </div>
        <div class="toolbar-actions">
          <el-button :icon="MagicStick" @click="generateOpen = true">生成 Ed25519</el-button>
          <el-button type="primary" :icon="Plus" @click="openCreate">新建凭据</el-button>
        </div>
      </div>

      <el-table v-loading="loading" :data="filtered" row-key="id">
        <el-table-column label="凭据" min-width="260">
          <template #default="{ row }">
            <div class="credential-cell">
              <span class="credential-icon" :class="row.auth_type">
                <el-icon><component :is="row.auth_type === 'key' ? Key : Lock" /></el-icon>
              </span>
              <div>
                <strong>{{ row.name }}</strong>
                <small>{{ row.auth_type === 'key' ? 'SSH 私钥' : 'SSH 密码' }}</small>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="170">
          <template #default="{ row }">
            <span class="vault-chip" :class="row.auth_type">
              {{ row.auth_type === 'key' ? 'KEY' : 'PASSWORD' }}
            </span>
            <span v-if="row.has_passphrase" class="passphrase-tag">有口令</span>
          </template>
        </el-table-column>
        <el-table-column label="更新时间" width="130">
          <template #default="{ row }">
            <span class="updated">{{ relativeTime(row.updated_at) }}</span>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="265" fixed="right">
          <template #default="{ row }">
            <div class="credential-actions">
              <el-button v-if="row.auth_type === 'key'" size="small" :icon="CopyDocument" @click="showPublicKey(row)">公钥</el-button>
              <el-button size="small" :icon="Edit" @click="openEdit(row)">编辑</el-button>
              <el-button size="small" type="danger" plain :icon="Delete" @click="remove(row)" />
            </div>
          </template>
        </el-table-column>
        <template #empty>
          <div class="empty-vault">
            <el-icon><Lock /></el-icon>
            <h4>凭据库还是空的</h4>
            <p>创建可复用的密码或密钥凭据，然后在主机配置中绑定。</p>
          </div>
        </template>
      </el-table>
    </section>

    <CredentialDialog v-model="dialogOpen" :credential="editing" @saved="load" />
    <GenerateKeyDialog v-model="generateOpen" @created="load" />

    <el-dialog v-model="publicKeyOpen" title="公钥" width="620px" append-to-body>
      <div class="public-dialog-head">
        <span>{{ publicKeyName }}</span>
        <el-button size="small" :icon="CopyDocument" @click="copyPublicKey">复制</el-button>
      </div>
      <code class="public-core">{{ publicKey }}</code>
    </el-dialog>
  </div>
</template>

<style scoped>
.credentials-page {
  gap: 18px;
}

.vault-hero {
  display: flex;
  align-items: center;
  gap: 18px;
  padding: 24px 28px;
  border-radius: 15px;
  color: #dcebf4;
  background:
    radial-gradient(circle at 80% 0%, rgba(13, 157, 136, 0.16), transparent 36%),
    linear-gradient(115deg, #0b1726, #0f2030);
  box-shadow: 0 16px 40px rgba(12, 28, 43, 0.12);
}

.vault-icon {
  width: 56px;
  height: 56px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 15px;
  border: 1px solid rgba(25, 185, 161, 0.25);
  background: rgba(25, 185, 161, 0.09);
  color: #33cdb3;
  font-size: 23px;
}

.vault-copy {
  flex: 1;
}

.vault-copy > span {
  color: #558076;
  font-family: var(--font-mono);
  font-size: 7px;
  letter-spacing: 0.13em;
}

.vault-copy h2 {
  margin: 7px 0 5px;
  color: #f3fbff;
  font-size: 23px;
  letter-spacing: -0.03em;
}

.vault-copy p {
  margin: 0;
  max-width: 680px;
  color: #7993a5;
  font-size: 10px;
  line-height: 1.7;
}

.vault-stats {
  display: flex;
  gap: 0;
}

.vault-stats div {
  padding: 3px 22px;
  border-left: 1px solid rgba(143, 177, 200, 0.13);
  text-align: center;
}

.vault-stats strong {
  display: block;
  color: #e9f7fb;
  font-family: var(--font-mono);
  font-size: 23px;
  font-weight: 500;
}

.vault-stats span {
  color: #5b7b8f;
  font-size: 8px;
}

.vault-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 18px;
  border-bottom: 1px solid var(--line);
}

.vault-search {
  width: 260px;
}

.toolbar-actions {
  display: flex;
  gap: 7px;
}

.credential-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.credential-icon {
  width: 35px;
  height: 35px;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 9px;
  background: #eef7f5;
  color: #218e7b;
  font-size: 15px;
}

.credential-icon.key {
  background: #fbf5e9;
  color: #b78a3b;
}

.credential-cell strong {
  display: block;
  color: #30465a;
  font-size: 11.5px;
  font-weight: 620;
}

.credential-cell small {
  display: block;
  margin-top: 2px;
  color: #9ba9b6;
  font-size: 8.5px;
}

.vault-chip {
  display: inline-block;
  padding: 3px 6px;
  border-radius: 4px;
  background: #eaf7f3;
  color: #208a77;
  font-family: var(--font-mono);
  font-size: 7px;
}

.vault-chip.key {
  background: #fbf2e1;
  color: #a87928;
}

.passphrase-tag {
  margin-left: 5px;
  color: #9ba9b5;
  font-size: 8px;
}

.updated {
  color: #8798a7;
  font-size: 9px;
}

.credential-actions {
  display: flex;
  gap: 3px;
}

.credential-actions :deep(.el-button) {
  font-size: 9.5px;
}

.empty-vault {
  padding: 55px 20px;
  text-align: center;
  color: #9fadb9;
}

.empty-vault > .el-icon {
  font-size: 30px;
  color: #b7c9d4;
}

.empty-vault h4 {
  margin: 9px 0 4px;
  color: #64788a;
  font-size: 12px;
}

.empty-vault p {
  margin: 0;
  font-size: 9.5px;
}

.public-dialog-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 9px;
  color: #6c8092;
  font-size: 10px;
}

.public-core {
  display: block;
  padding: 12px;
  border-radius: 8px;
  background: #0a1725;
  color: #a8d7ce;
  font-family: var(--font-mono);
  font-size: 9px;
  line-height: 1.7;
  word-break: break-all;
}

@media (max-width: 760px) {
  .vault-stats {
    display: none;
  }

  .vault-hero {
    padding: 20px;
  }

  .vault-icon {
    width: 45px;
    height: 45px;
    flex: 0 0 45px;
    font-size: 18px;
  }

  .vault-toolbar {
    flex-wrap: wrap;
  }

  .vault-search {
    width: 100%;
  }

  .toolbar-actions {
    width: 100%;
    justify-content: flex-end;
  }
}
</style>
