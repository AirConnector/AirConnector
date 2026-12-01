import { describe, expect, it } from 'vitest'
import { parseCommandTemplate } from '../commandTemplate'
import { bestFuzzyScore, fuzzyScore } from '../fuzzy'
import { formatBytes, formatPercent, shortPath, displayHost } from '../format'
import { wrapNohupCommand } from '../nohup'
import { osLabel, targetLabel, versionsFor, osPresets } from '../osPresets'
import { getTerminalTheme, terminalThemes } from '../terminalThemes'
import { copyText } from '../clipboard'

describe('command templates', () => {
  it('extracts ordered unique parameters and defaults', () => {
    const parsed = parseCommandTemplate('tail -n {{lines:50}} /var/log/{{svc}}.log {{lines}}')
    expect(parsed.parameters).toEqual([
      { name: 'lines', defaultValue: '50', required: false },
      { name: 'svc', defaultValue: undefined, required: true },
    ])
    expect(parsed.render({ lines: '100', svc: 'nginx' })).toBe('tail -n 100 /var/log/nginx.log 100')
  })

  it('falls back to defaults and handles shell metacharacters literally', () => {
    const parsed = parseCommandTemplate('echo {{msg:"a b"}} {{cmd:$(id)}}')
    expect(parsed.render({})).toBe('echo "a b" $(id)')
    expect(parsed.render({ cmd: "x'; rm -rf / #" })).toBe("echo \"a b\" x'; rm -rf / #")
  })

  it('does not treat malformed or multiline placeholders as parameters', () => {
    expect(parseCommandTemplate('echo {{bad-name}} {{open').parameters).toEqual([])
  })
})

describe('fuzzy matching', () => {
  it('ranks direct substrings above scattered matches', () => {
    expect(fuzzyScore('web', 'web-prod')).toBeGreaterThan(fuzzyScore('web', 'wonderful elephant boat'))
    expect(fuzzyScore('web', 'web-prod')).toBeGreaterThan(0)
    expect(fuzzyScore('zzz', 'web-prod')).toBe(-1)
  })

  it('returns the best score over fields', () => {
    expect(bestFuzzyScore('db', ['web', 'db-primary'])).toBeGreaterThan(0)
    expect(bestFuzzyScore('db', ['web', 'cache'])).toBe(-1)
  })
})

describe('format helpers', () => {
  it('formats byte quantities', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(1024)).toBe('1.00 KB')
    expect(formatBytes(10 * 1024 * 1024)).toBe('10.0 MB')
    expect(formatBytes(-1)).toBe('—')
  })

  it('formats percentages and endpoint addresses', () => {
    expect(formatPercent(1, 4)).toBe(25)
    expect(formatPercent(3, 0)).toBe(0)
    expect(displayHost('example.com', 22)).toBe('example.com:22')
    expect(displayHost('2001:db8::1', 22)).toBe('[2001:db8::1]:22')
    expect(shortPath('/a/b/c/d/e/f/g', 10)).toContain('…')
  })
})

describe('nohup wrapper', () => {
  it('quotes single quotes and uses a per-task log path', () => {
    const wrapped = wrapNohupCommand("echo 'hello world'; printf done")
    expect(wrapped).toContain('nohup sh -c ')
    expect(wrapped).toContain(`'echo '\\''hello world'\\''; printf done'`)
    expect(wrapped).toMatch(/\/tmp\/ac_task_\d{8}_\d{6}\.log/)
    expect(wrapped).toContain('tail -f /tmp/ac_task_')
  })
})

describe('OS presets', () => {
  it('has unique system identifiers and wildcard targets', () => {
    const names = osPresets.map((preset) => preset.name)
    expect(new Set(names).size).toBe(names.length)
    expect(versionsFor('ubuntu')).toContain('22.04')
    expect(versionsFor('unknown')).toEqual(['*'])
    expect(osLabel('rocky')).toBe('Rocky Linux')
    expect(targetLabel('*', '*')).toBe('全部系统')
    expect(targetLabel('debian', '12')).toBe('Debian 12')
  })
})

describe('terminal themes', () => {
  it('ships all required themes with complete palettes', () => {
    expect(terminalThemes.map((theme) => theme.id)).toEqual([
      'default-dark',
      'one-dark',
      'solarized-dark',
      'dracula',
    ])
    for (const option of terminalThemes) {
      expect(option.theme.background).toMatch(/^#[0-9a-f]{6}$/i)
      expect(option.theme.foreground).toMatch(/^#[0-9a-f]{6}$/i)
    }
    expect(getTerminalTheme('dracula').background).toBe('#282a36')
    expect(getTerminalTheme('missing' as never).background).toBe(terminalThemes[0].theme.background)
  })
})

describe('clipboard guard', () => {
  it('does not touch the DOM for empty input', async () => {
    await expect(copyText('')).resolves.toBe(false)
  })
})
