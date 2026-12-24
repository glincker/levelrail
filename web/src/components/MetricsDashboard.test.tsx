import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { MetricsDashboard } from './MetricsDashboard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))
vi.mock('./LazyMetricChartCard', () => ({ LazyMetricChartCard: () => null }))
vi.mock('./RequestMetricsSection', () => ({
  RequestMetricsSection: () => null,
}))
vi.mock('./ViewInGrafanaLink', () => ({ ViewInGrafanaLink: () => null }))

afterEach(() => vi.unstubAllGlobals())

describe('MetricsDashboard', () => {
  it('offers an alert only for CPU and memory', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => {})),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <MetricsDashboard
            appName="web"
            deployAttempts={[]}
            search={{}}
            onSearchChange={() => {}}
          />
        </AllI18n>
      </QueryClientProvider>,
    )
    expect(
      screen
        .getAllByRole('button', { name: /^Alert me about/ })
        .map((b) => b.getAttribute('aria-label')),
    ).toEqual(['Alert me about CPU', 'Alert me about Memory'])
  })
})
