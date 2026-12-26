import { describe, expect, it } from 'vitest'
import { filterLogLines, parseLogQuery } from './logFilter'
import type { LogLine } from '../hooks/useLogStream'

const lines: LogLine[] = ['GET /healthz 200', 'GET /api 500', 'npm --omit'].map(
  (line, id) => ({ id, line, stream: 'stdout' }),
)

const shown = (text: string) =>
  filterLogLines(lines, { text, stderrOnly: false }).map((l) => l.id)

describe('log filter exclusions', () => {
  it.each([
    ['-healthz', [1, 2]],
    ['get -HEALTHZ', [1]],
    ['--omit', [2]],
    ['-', [2]],
  ])('%s', (text, want) => {
    expect(shown(text)).toEqual(want)
  })

  it('keeps only the positive words for highlighting', () => {
    expect(parseLogQuery('get api -healthz').needle).toBe('get api')
  })
})
