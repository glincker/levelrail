import { describe, expect, it } from 'vitest'
import { newestFirst, recentStats } from './monitorHistory'

describe('monitor history', () => {
  it('orders newest first and averages only successful checks', () => {
    const rows = newestFirst({
      monitor_id: 'm1',
      rollup: [],
      raw: [
        { at: 1766620800, ok: true, latency_ms: 10 },
        { at: 1766620860, ok: false, latency_ms: 5000 },
        { at: 1766620830, ok: true, latency_ms: 21 },
      ],
    })
    expect(rows.map((r) => r.at)).toEqual([1766620860, 1766620830, 1766620800])
    expect(recentStats(rows)).toEqual({ failed: 1, avgLatency: 16 })
    expect(recentStats([])).toEqual({ failed: 0, avgLatency: undefined })
  })
})
