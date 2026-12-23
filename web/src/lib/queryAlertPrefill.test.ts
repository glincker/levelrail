import { describe, expect, it } from 'vitest'
import { logAlertPrefill, metricAlertPrefill } from './queryAlertPrefill'

describe('queryAlertPrefill', () => {
  it('prefills a threshold rule at the rounded p95 of the window', () => {
    const vals = Array.from({ length: 20 }, (_, i) => i + 0.04)
    const out = metricAlertPrefill('web', 'cpu_percent', vals)
    expect(out?.appName).toBe('web')
    expect(out?.values).toMatchObject({
      kind: 'threshold',
      metric: 'cpu_percent',
      comparator: '>',
      threshold: 18,
    })
  })

  it('returns null without data or for an unknown metric', () => {
    expect(metricAlertPrefill('web', 'cpu_percent', [])).toBeNull()
    expect(metricAlertPrefill('web', 'bogus', [1])).toBeNull()
  })

  it('prefills a log rule only when one app owns every row', () => {
    const name = (a: string) => `errors in ${a}`
    const one = logAlertPrefill(
      [{ app: 'a' }, { app: 'a' }],
      'boom',
      'error',
      name,
    )
    expect(one).toEqual({
      appName: 'a',
      defaults: { name: 'errors in a', query: 'boom', level: 'error' },
    })
    expect(
      logAlertPrefill([{ app: 'a' }, { app: 'b' }], 'x', '', name),
    ).toBeNull()
  })
})
