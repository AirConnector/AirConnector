import { readFileSync } from 'node:fs'
import { expect, test, type APIRequestContext, type Page } from '@playwright/test'

const ADMIN_USER = process.env.E2E_ADMIN_USER || 'admin'
const ADMIN_PASS = process.env.E2E_ADMIN_PASS || 'AdminPass123!'
const REMOTE_HOME = '/home/acctest'
const SSH_HOST = process.env.E2E_SSH_HOST || '127.0.0.1'
const SSH_PORT = Number(process.env.E2E_SSH_PORT || 2222)

let token = ''
let hostId = 0

async function apiLogin(request: APIRequestContext): Promise<string> {
  const response = await request.post('/api/auth/login', {
    data: { username: ADMIN_USER, password: ADMIN_PASS },
  })
  expect(response.status()).toBe(200)
  return (await response.json()).token as string
}

async function ensureHost(request: APIRequestContext): Promise<number> {
  const response = await request.get('/api/hosts', { headers: { Authorization: `Bearer ${token}` } })
  expect(response.status()).toBe(200)
  const hosts = (await response.json()) as Array<{ id: number; name: string }>
  const existing = hosts.find((host) => host.name === 'e2e-ui')
  if (existing) return existing.id
  const created = await request.post('/api/hosts', {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      name: 'e2e-ui',
      host: SSH_HOST,
      port: SSH_PORT,
      username: 'acctest',
      auth_type: 'password',
      password: 'AcTest!2345',
      persist_session: true,
    },
  })
  expect(created.status()).toBe(201)
  return (await created.json()).id as number
}

async function upload(
  request: APIRequestContext,
  targetDir: string,
  relativePath: string,
  content: string,
) {
  const response = await request.post(
    `/api/sftp/${hostId}/upload?target_dir=${encodeURIComponent(targetDir)}`,
    {
      headers: { Authorization: `Bearer ${token}` },
      multipart: {
        relative_path: relativePath,
        file: {
          name: relativePath.split('/').pop() || 'upload.txt',
          mimeType: 'text/plain',
          buffer: Buffer.from(content),
        },
      },
    },
  )
  expect(response.status()).toBe(201)
}

async function loginUI(page: Page) {
  await page.goto('/login')
  await page.getByPlaceholder('请输入用户名').fill(ADMIN_USER)
  await page.getByPlaceholder('请输入密码').fill(ADMIN_PASS)
  await page.getByRole('button', { name: /进入控制台/ }).click()
  await page.waitForURL('**/hosts')
}

async function openWorkspace(page: Page) {
  await page.goto(`/workspace?host=${hostId}`)
  await page.locator('.xterm-rows').waitFor({ state: 'visible' })
  await expect(page.locator('.connection-state')).toHaveClass(/connected/, { timeout: 20_000 })
}

async function terminalText(page: Page): Promise<string> {
  return page.locator('.xterm-rows').innerText()
}

test.beforeEach(async ({ request }) => {
  token = await apiLogin(request)
  hostId = await ensureHost(request)
})

test.afterEach(async ({ request }) => {
  if (!hostId) return
  const response = await request.get(`/api/hosts/${hostId}/tmux-sessions`, {
    headers: { Authorization: `Bearer ${token}` },
  })
  if (response.status() !== 200) return
  const sessions = (await response.json()) as Array<{ name: string }>
  for (const session of sessions) {
    await request.delete(`/api/hosts/${hostId}/tmux-sessions/${session.name}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
  }
})

test('terminal interaction, search, export, reload recovery and offline input guard', async ({ page }) => {
  await loginUI(page)
  await openWorkspace(page)
  await page.locator('.xterm-screen').click()

  await page.keyboard.type('echo MARKER_123')
  await page.keyboard.press('Enter')
  await expect.poll(() => terminalText(page), { timeout: 10_000 }).toContain('MARKER_123')

  // Ctrl+K opens the palette without leaking the control character to the PTY.
  await page.keyboard.press('Control+K')
  await expect(page.locator('.palette-panel')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.locator('.palette-panel')).toBeHidden()

  // Ctrl+Shift+F search and Escape close.
  await page.locator('.xterm-screen').click()
  await page.keyboard.press('Control+Shift+F')
  await expect(page.locator('.terminal-search')).toBeVisible()
  await page.locator('.search-input').fill('MARKER_123')
  await expect(page.locator('.search-count')).not.toHaveText('0/0')
  await page.keyboard.press('Escape')
  await expect(page.locator('.terminal-search')).toBeHidden()

  // Export mirrors terminal history.
  const downloadPromise = page.waitForEvent('download')
  await page.locator('.terminal-export').click()
  const download = await downloadPromise
  expect(download.suggestedFilename()).toMatch(/\.log$/)
  const downloadPath = await download.path()
  const exported = readFileSync(downloadPath, 'utf8')
  expect(exported).toContain('MARKER_123')

  // F5 restores the tab and replays the retained session buffer.
  await page.reload()
  await page.locator('.xterm-rows').waitFor({ state: 'visible' })
  await expect(page.locator('.connection-state')).toHaveClass(/connected/, { timeout: 20_000 })
  await expect.poll(() => terminalText(page), { timeout: 10_000 }).toContain('MARKER_123')

  // A short outage (<3s) queues keystrokes and flushes them after recovery.
  await page.context().setOffline(true)
  await page.waitForTimeout(1200)
  await page.keyboard.type('echo OFFLINE_QUEUED')
  await page.keyboard.press('Enter')
  await page.context().setOffline(false)
  await expect(page.locator('.connection-state')).toHaveClass(/connected/, { timeout: 20_000 })
  await expect.poll(() => terminalText(page), { timeout: 12_000 }).toContain('OFFLINE_QUEUED')

  // A long outage (>3s) pauses input; blind-typed commands must be dropped.
  await page.context().setOffline(true)
  await expect(page.locator('.terminal-status')).toContainText('暂停输入', { timeout: 8_000 })
  await page.keyboard.type('echo SHOULD_NOT_RUN')
  await page.keyboard.press('Enter')
  await page.context().setOffline(false)
  await expect(page.locator('.connection-state')).toHaveClass(/connected/, { timeout: 20_000 })
  await page.waitForTimeout(1500)
  expect(await terminalText(page)).not.toContain('SHOULD_NOT_RUN')
})

test('SFTP markdown sanitization, online edit, and open-terminal path linkage', async ({ page, request }) => {
  const payload = '# XSS\n\n<img src=x onerror="window.__xss=1">\n<script>window.__xss=2</script>\n'
  await upload(request, REMOTE_HOME, 'e2e-xss.md', payload)
  await upload(request, REMOTE_HOME, 'e2e-edit.conf', 'server {\n  listen 80;\n}\n')
  const mkdir = await request.post(`/api/sftp/${hostId}/mkdir`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { path: `${REMOTE_HOME}/e2e-folder` },
  })
  expect(mkdir.status()).toBe(200)

  await loginUI(page)
  await openWorkspace(page)
  await page.locator('.mode-switch button').nth(1).click()
  await expect(page.locator('.sftp-table')).toBeVisible()
  await expect(page.locator('.sftp-footer')).toContainText('SFTP 已连接')

  // Markdown preview must sanitize event handlers and script tags.
  const markdownRow = page.locator('.el-table__row', { hasText: 'e2e-xss.md' })
  await expect(markdownRow).toBeVisible()
  await markdownRow.locator('.more-button').click()
  await page.locator('.el-dropdown-menu__item', { hasText: '预览' }).click()
  await expect(page.locator('.markdown-body')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as { __xss?: number }).__xss)).toBeUndefined()
  await page.locator('.el-dialog__headerbtn').click()

  // CodeMirror edit + Ctrl+S persists content.
  const editRow = page.locator('.el-table__row', { hasText: 'e2e-edit.conf' })
  await editRow.locator('.file-actions button').nth(1).click()
  await expect(page.locator('.cm-editor')).toBeVisible()
  await page.locator('.cm-content').click()
  await page.keyboard.press('Control+End')
  await page.keyboard.type('\n# edited-by-e2e')
  await page.keyboard.press('Control+S')
  await expect(page.locator('.el-message')).toContainText('文件已保存', { timeout: 10_000 })
  const read = await request.get(`/api/sftp/${hostId}/read?path=${encodeURIComponent(`${REMOTE_HOME}/e2e-edit.conf`)}`, {
    headers: { Authorization: `Bearer ${token}` },
  })
  expect(await read.text()).toContain('edited-by-e2e')
  await page.locator('.editor-close, .el-dialog__headerbtn').first().click()

  // Context-menu "open terminal here" switches modes and runs cd '<path>'.
  const folderRow = page.locator('.el-table__row', { hasText: 'e2e-folder' })
  await folderRow.click({ button: 'right' })
  await expect(page.locator('.sftp-context-menu')).toBeVisible()
  await page.locator('.sftp-context-menu button', { hasText: '在此目录打开终端' }).click()
  await expect(page.locator('.terminal-layout')).toBeVisible()
  await expect.poll(() => terminalText(page), { timeout: 10_000 }).toContain(`cd '${REMOTE_HOME}/e2e-folder'`)
})

test('drag-and-drop folder with more than 100 entries uploads every file', async ({ page, request }) => {
  await loginUI(page)
  await openWorkspace(page)
  await page.locator('.mode-switch button').nth(1).click()
  await expect(page.locator('.sftp-table')).toBeVisible()

  // Simulate the browser FileSystemEntry API with a reader that returns the
  // first 100 entries, then the remaining 5, then EOF. This exercises the
  // readEntries batching loop rather than the hidden directory input.
  const dropped = await page.evaluate(() => {
    const total = 105
    const files: File[] = []
    for (let i = 0; i < total; i += 1) {
      files.push(new File([`bulk-${i}`], `bulk_${String(i).padStart(3, '0')}.txt`, { type: 'text/plain' }))
    }
    const dt = new DataTransfer()
    for (const file of files) dt.items.add(file)
    const root = {
      name: 'bulkdir',
      isFile: false,
      isDirectory: true,
      createReader() {
        let offset = 0
        return {
          readEntries(success: (entries: unknown[]) => void) {
            const batch = files.slice(offset, offset + 100).map((file) => ({
              name: file.name,
              isFile: true,
              isDirectory: false,
              file(callback: (value: File) => void) { callback(file) },
            }))
            offset += batch.length
            success(batch)
          },
        }
      },
    }
    let entryCalls = 0
    Object.defineProperty(DataTransferItem.prototype, 'webkitGetAsEntry', {
      configurable: true,
      value() {
        entryCalls += 1
        return entryCalls === 1 ? root : null
      },
    })
    const target = document.querySelector('.sftp-table-wrap') as HTMLElement
    target.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: dt }))
    return total
  })
  expect(dropped).toBe(105)

  await expect(page.locator('.transfer-drawer')).toBeVisible()
  await expect
    .poll(async () => page.locator('.transfer-item.done').count(), { timeout: 30_000 })
    .toBe(105)

  const search = await request.post(`/api/sftp/${hostId}/search`, {
    headers: { Authorization: `Bearer ${token}` },
    data: { base_dir: REMOTE_HOME, query: 'bulk_', mode: 'filename', max_results: 200 },
  })
  expect(search.status()).toBe(200)
  const results = (await search.json()) as Array<{ path: string }>
  expect(results.filter((entry) => entry.path.includes('/bulkdir/')).length).toBe(105)
  expect(await page.locator('.progress-value').allInnerTexts()).toEqual(expect.arrayContaining(['100%']))
})

test('appearance preferences persist across reload', async ({ page }) => {
  await loginUI(page)
  await openWorkspace(page)
  await page.locator('.session-actions .tool-button').first().click()
  await expect(page.getByRole('dialog', { name: '终端外观' })).toBeVisible()
  await page.locator('.theme-card', { hasText: 'Dracula' }).click()
  await page.getByRole('button', { name: '完成' }).click()
  await page.reload()
  await page.locator('.xterm-rows').waitFor({ state: 'visible' })
  const prefs = await page.evaluate(() => localStorage.getItem('airconnector.terminal.prefs'))
  expect(prefs).toContain('"theme":"dracula"')
})

test('shared command OS filtering and placeholder dialog execution', async ({ page, request }) => {
  const suffix = String(Date.now()).slice(-7)
  const commandTitle = `E2E placeholder ${suffix}`
  const sentinelTitle = `Plan9 only sentinel ${suffix}`
  const shared = await request.post('/api/commands', {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      is_shared: true,
      title: commandTitle,
      content: "echo 'value={{msg:hello}}'",
      description: 'e2e placeholder command',
      targets: [{ os_name: '*', os_version: '*' }],
    },
  })
  expect(shared.status()).toBe(201)
  const ubuntuOnly = await request.post('/api/commands', {
    headers: { Authorization: `Bearer ${token}` },
    data: {
      is_shared: true,
      title: sentinelTitle,
      content: 'echo PLAN9_ONLY_SENTINEL',
      targets: [{ os_name: 'plan9', os_version: '1' }],
    },
  })
  expect(ubuntuOnly.status()).toBe(201)

  await loginUI(page)
  await openWorkspace(page)
  const sidebar = page.locator('.command-sidebar')
  await expect(sidebar).toBeVisible()
  await sidebar.locator('.scope-select').click()
  await page.locator('.el-select-dropdown__item', { hasText: '共享库' }).click()
  await expect(sidebar.locator('.command-search')).toBeVisible()
  await expect(sidebar.locator('.command-item', { hasText: commandTitle })).toBeVisible()
  await expect(sidebar.locator('.command-item', { hasText: sentinelTitle })).toHaveCount(0)

  await sidebar.locator('.command-item', { hasText: commandTitle }).click()
  await sidebar.getByRole('button', { name: /在终端中执行/ }).click()
  const dialog = page.getByRole('dialog', { name: '填写指令参数' })
  await expect(dialog).toBeVisible()
  await expect(dialog.locator('.preview-block pre')).toContainText('value=hello')
  await dialog.getByRole('textbox', { name: 'msg 默认 hello' }).fill('hello e2e')
  await expect(dialog.locator('.preview-block pre')).toContainText('value=hello e2e')
  await dialog.getByRole('button', { name: '执行指令' }).click()
  await expect.poll(() => terminalText(page), { timeout: 10_000 }).toContain('value=hello e2e')
})
