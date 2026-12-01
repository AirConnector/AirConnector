import { describe, expect, it } from 'vitest'

import {
  executeWorkspaceCommand,
  registerCommandExecutor,
  closeTabTerminalSessions,
  registerTerminalCloser,
} from '../sessionBridge'

describe('sessionBridge pending commands', () => {
  it('queues commands issued before the executor registers and replays them', () => {
    const received: string[] = []
    // Commands target a tab whose terminal is not mounted yet.
    executeWorkspaceCommand('tab-1', 'echo one')
    executeWorkspaceCommand('tab-1', 'echo two')
    const unregister = registerCommandExecutor('tab-1', (content) => received.push(content))
    expect(received).toEqual(['echo one', 'echo two'])
    // After registration, commands execute immediately and are not queued twice.
    executeWorkspaceCommand('tab-1', 'echo three')
    expect(received).toEqual(['echo one', 'echo two', 'echo three'])
    unregister()
  })

  it('does not replay stale pending commands to a different tab', () => {
    const received: string[] = []
    executeWorkspaceCommand('tab-2', 'echo orphan')
    const unregister = registerCommandExecutor('tab-3', (content) => received.push(content))
    expect(received).toEqual([])
    unregister()
  })
})

describe('sessionBridge terminal closers', () => {
  it('invokes only the matching closer and namespaced children', () => {
    const calls: string[] = []
    const closeRoot = registerTerminalCloser('terminal-a', () => calls.push('root'))
    registerTerminalCloser('terminal-a:child', () => calls.push('child'))
    registerTerminalCloser('terminal-b', () => calls.push('other'))
    closeTabTerminalSessions('terminal-a')
    expect(calls).toEqual(['root', 'child'])
    closeRoot()
  })
})
