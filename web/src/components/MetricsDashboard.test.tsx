import type { ReactNode } from 'react'
import { act, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { pollMs } from '@/lib/pollTier'
import type { MetricsSearch } from '@/lib/observabilitySearch'
import { MetricsDashboard } from './MetricsDashboard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))
vi.mock('./LazyMetricChartCard', () => ({ LazyMetricChartCard: () => null }))
vi.mock('./RequestMetricsSection', () => ({
  RequestMetricsSection: () => null,
}))
vi.mock('./ViewInGrafanaLink', () => ({ ViewInGrafanaLink: () => null }))

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

function windowEnds(search: MetricsSearch) {
  vi.useFakeTimers()
  const fetchMock = vi.fn<(url: string) => Promise<Response>>(
    () => new Promise<Response>(() => {}),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <MetricsDashboard
          appName="web"
          deployAttempts={[]}
          search={search}
          onSearchChange={() => {}}
        />
      </AllI18n>
    </QueryClientProvider>,
  )
  return () =>
    new Set(
      fetchMock.mock.calls
        .map(([url]) => url)
        .filter((url) => url.includes('metric=cpu_percent'))
        .map((url) => new URL(url, 'http://x').searchParams.get('to')),
    ).size
}

async function tick() {
  await act(() => vi.advanceTimersByTimeAsync(pollMs('steady')))
}

describe('MetricsDashboard', () => {
  it('moves a relative window on the poll tier', async () => {
    const ends = windowEnds({ range: '15m' })
    expect(ends()).toBe(1)
    await tick()
    expect(ends()).toBe(2)
  })

  it.each<[string, MetricsSearch]>([
    [
      'a custom range',
      {
        range: 'custom',
        from: '2026-01-01T00:00:00.000Z',
        to: '2026-01-01T01:00:00.000Z',
      },
    ],
    ['a selected time', { at: '2026-01-01T00:30:00.000Z' }],
  ])('keeps %s still', async (_name, search) => {
    const ends = windowEnds(search)
    await tick()
    expect(ends()).toBe(1)
  })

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
