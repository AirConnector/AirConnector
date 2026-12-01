type CloseHandler = () => void

const closers = new Map<string, CloseHandler>()

export function registerTerminalCloser(key: string, handler: CloseHandler) {
  closers.set(key, handler)
  return () => {
    if (closers.get(key) === handler) closers.delete(key)
  }
}

export function closeTerminalSession(key: string) {
  closers.get(key)?.()
}

export function closeTabTerminalSessions(tabKey: string) {
  for (const [key, handler] of closers.entries()) {
    if (key === tabKey || key.startsWith(`${tabKey}:`)) handler()
  }
}


type CommandExecutor = (content: string) => void

const executors = new Map<string, CommandExecutor>()
const pendingCommands = new Map<string, string[]>()

export function registerCommandExecutor(tabKey: string, handler: CommandExecutor) {
  executors.set(tabKey, handler)
  const pending = pendingCommands.get(tabKey)
  if (pending?.length) {
    pendingCommands.delete(tabKey)
    for (const content of pending) handler(content)
  }
  return () => {
    if (executors.get(tabKey) === handler) executors.delete(tabKey)
  }
}

export function executeWorkspaceCommand(tabKey: string, content: string) {
  const executor = executors.get(tabKey)
  if (executor) {
    executor(content)
    return
  }
  const pending = pendingCommands.get(tabKey) || []
  pending.push(content)
  pendingCommands.set(tabKey, pending)
}


type DetachHandler = () => void

const detachers = new Map<string, DetachHandler>()

export function registerDetachHandler(key: string, handler: DetachHandler) {
  detachers.set(key, handler)
  return () => {
    if (detachers.get(key) === handler) detachers.delete(key)
  }
}

export function detachTerminalSession(key: string) {
  detachers.get(key)?.()
}

export function detachTabTerminalSessions(tabKey: string) {
  detachTerminalSession(`${tabKey}:a`)
  detachTerminalSession(`${tabKey}:b`)
}
