import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { NodeMetricsDashboard } from './NodeMetricsDashboard'
import '@/test/allI18n'

vi.mock('../queries/nodeMetrics', () => ({
  useNodeMetricSeries: () => ({
    data: { points: [], resource_count: 0 },
    isLoading: false,
    error: null,
  }),
}))

vi.mock('./LazyMetricChartCard', () => ({
  LazyMetricChartCard: ({
    title,
    subtitle,
  }: {
    title: string
    subtitle?: string
  }) => (
    <div>
      {title}: {subtitle}
    </div>
  ),
}))

vi.mock('./ViewInGrafanaLink', () => ({ ViewInGrafanaLink: () => null }))

describe('NodeMetricsDashboard', () => {
  it('says why a chart is empty', () => {
    render(<NodeMetricsDashboard nodeId="n1" onRangeChange={() => {}} />)

    expect(screen.getByText(/^CPU: No app containers run/)).toBeTruthy()
    expect(screen.getByText(/^Disk space: Host readings/)).toBeTruthy()
    expect(screen.getByText('Server metrics')).toBeTruthy()
  })
})
