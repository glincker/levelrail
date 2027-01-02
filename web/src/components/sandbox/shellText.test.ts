import { describe, expect, it } from 'vitest'
import type { InstaboxBox } from '../../queries/instabox'
import { lifetime, nextDeletion } from './boxLifetime'
import { cleanOutput, formatOutcome, toLine } from './shellText'

const t = (key: string) => key
const result = {
  stdout: 'hello out\n',
  stderr: 'oops err',
  exit_code: 2,
  timed_out: false,
  truncated: true,
}

describe('shell text', () => {
  it('keeps colours and drops sequences that could repaint the screen', () => {
    expect(cleanOutput('\x1b[31mred\x1b[0m')).toBe('\x1b[31mred\x1b[0m')
    expect(cleanOutput('a\x1b[2A\x1b[2Jb\bc\rd')).toBe('abc\nd')
  })

  it('makes a command one plain line, so a paste cannot run', () => {
    expect(toLine('ls\r\n\x1b[31mrm\tx')).toBe('ls rm x')
  })

  it('prints both streams, the exit code and that output was cut', () => {
    const text = formatOutcome({ id: 1, command: 'ls', result }, t)
    expect(text).toContain('hello out')
    expect(text).toContain('oops err')
    expect(text).toContain('exec.exitCode')
    expect(text).toContain('exec.truncated')
    expect(text).not.toContain('exec.noOutput')
  })

  it('prints the reason when the command could not be sent', () => {
    expect(formatOutcome({ id: 1, command: 'ls', error: 'gone' }, t)).toContain(
      'gone',
    )
  })
})

describe('box lifetime', () => {
  const box = (delete_at: string, managed = true): InstaboxBox => ({
    id: delete_at,
    name: 'b',
    state: 'running',
    created_at: '2026-12-31T10:00:00Z',
    delete_at,
    managed,
  })

  it('counts down, stops at zero and ignores a missing expiry', () => {
    const half = Date.parse('2026-12-31T10:30:00Z')
    expect(lifetime(box('2026-12-31T11:00:00Z'), half)).toEqual({
      minutes: 30,
      percent: 50,
    })
    expect(lifetime(box('2026-12-31T10:10:00Z'), half)?.minutes).toBe(0)
    expect(lifetime(box('0001-01-01T00:00:00Z'), half)).toBeNull()
  })

  it('names the next box that frees a place under the limit', () => {
    expect(
      nextDeletion([
        box('2026-12-31T12:00:00Z'),
        box('2026-12-31T10:05:00Z', false),
        box('2026-12-31T11:00:00Z'),
      ]),
    ).toBe('2026-12-31T11:00:00Z')
  })
})
