import { describe, expect, it } from 'vitest'
import { toCsv } from '@/components/databases/monitoring/exportMetrics'
import { APP_EXPORT_METRICS, appMetricsTable } from './exportAppMetrics'

describe('appMetricsTable', () => {
  it('joins series on time and puts units in the headers', () => {
    const series = APP_EXPORT_METRICS.map(({ metric }, i) => ({
      metric,
      points:
        i < 2
          ? [{ timestamp: '2026-03-02T06:00:00Z', value: i + 1, count: 1 }]
          : [],
    }))
    const [head, row] = toCsv(appMetricsTable(series)).split('\n')
    expect(head).toContain('cpu_percent (%),memory_usage_bytes (bytes)')
    expect(row?.startsWith('2026-03-02T06:00:00.000Z,1,2,')).toBe(true)
  })
})
