function fallbackCopy(text: string): boolean {
  const textarea = document.createElement('textarea')
  textarea.value = text
  textarea.setAttribute('readonly', '')
  textarea.style.position = 'fixed'
  textarea.style.left = '-9999px'
  textarea.style.top = '0'
  document.body.appendChild(textarea)
  textarea.select()
  textarea.setSelectionRange(0, text.length)
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  textarea.remove()
  return ok
}

export async function copyText(text: string): Promise<boolean> {
  if (!text) return false
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // Non-HTTPS LAN pages and denied permissions land here.
    }
  }
  return fallbackCopy(text)
}

export async function readClipboard(): Promise<string> {
  if (!navigator.clipboard?.readText) {
    throw new Error('当前浏览器环境不支持读取剪贴板')
  }
  return navigator.clipboard.readText()
}
