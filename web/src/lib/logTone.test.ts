import { describe, expect, it } from 'vitest'
import { logTone } from './logTone'

describe('logTone', () => {
  it.each([
    ['stderr', '2026/01/01 [notice] 1#1: start', 'normal'],
    ['stderr', '2026/01/01 [error] 1#1: boom', 'error'],
    ['stderr', 'plain text', 'error'],
    ['stderr', '[warn] slow', 'warning'],
    ['stdout', 'warning: unused variable', 'warning'],
    ['stdout', 'level=error msg=boom', 'error'],
    ['stdout', 'plain text', 'normal'],
    ['system', 'error', 'system'],
  ])('%s %s is %s', (stream, line, tone) => {
    expect(logTone(stream, line)).toBe(tone)
  })
})
