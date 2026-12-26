import { describe, expect, it } from 'vitest'
import { alertHistoryRows, filterAlertHistory } from './alertHistory'
import type { AlertHistoryEntry } from '../types/alertNoise'

const entry: AlertHistoryEntry = {
  id: 'h1',
  at: '2026-09-01T00:00:00Z',
  rule_id: 'r1',
  rule_name: 'High CPU',
  rule_kind: 'custom',
  app: 'shop',
  event: 'fired',
  outcome: 'failed',
  error: 'webhook timeout',
}

describe('alert history search and export', () => {
  it.each([
    ['', 1],
    [' cpu ', 1],
    ['SHOP', 1],
    ['timeout', 1],
    ['other', 0],
  ])('matches %j', (query, count) => {
    expect(filterAlertHistory([entry], query)).toHaveLength(count)
  })

  it('writes one row per entry under the header', () => {
    const rows = alertHistoryRows(['at'], [entry])
    expect(rows).toHaveLength(2)
    expect(rows[1]).toContain('webhook timeout')
    expect(rows[1]).toContain('shop')
  })
})
