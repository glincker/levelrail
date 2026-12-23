import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { LazyMetricChartCard } from './LazyMetricChartCard'
import type { ChartRow } from '../lib/metricChart'
import type { ResolvedTimeRange } from '../lib/timeRange'

const range: ResolvedTimeRange = {
  from: new Date('2026-08-30T00:00:00Z'),
  to: new Date('2026-08-30T01:00:00Z'),
}

const rows: ChartRow[] = [
  { t: Date.parse('2026-08-30T00:00:00Z'), primary: 10 },
  { t: Date.parse('2026-08-30T01:00:00Z'), primary: 30 },
]

describe('LazyMetricChartCard', () => {
  it('paints the titled frame first, then the chart once its code loads', async () => {
    render(
      <LazyMetricChartCard
        title="CPU"
        unit="percent"
        primaryLabel="CPU"
        primaryColor="var(--chart-1)"
        rows={rows}
        range={range}
        isLoading={false}
      />,
    )
    expect(screen.getByRole('heading', { name: 'CPU' })).toBeInTheDocument()
    expect(
      await screen.findByRole('img', { name: /CPU chart/ }),
    ).toBeInTheDocument()
  })
})
