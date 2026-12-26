import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { parseDeliveryWindow } from '../../queries/deliveryMetrics'
import { DeliveryMetricsCard } from './DeliveryMetricsCard'

afterEach(() => {
  vi.unstubAllGlobals()
})
import {
  activateEnvironmentScope,
  resetEnvironmentScopeForTests,
  setEnvironmentScope,
} from '../../lib/environmentScope'
import {
  resetProjectScopeForTests,
  setProjectScope,
} from '../../lib/projectScope'

describe('DeliveryMetricsCard', () => {
  it('folds missing metrics into one line instead of zeros', async () => {
    const none = {
      value: null,
      samples: 0,
      unknown_reason: 'no_finished_deploys',
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              truncated: false,
              covered_since: '2026-12-01T00:00:00Z',
              apps_in_scope: 0,
              deploy_frequency_per_day: none,
              lead_time_seconds: none,
              change_failure_rate: none,
              time_to_restore_seconds: none,
            }),
          ),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <DeliveryMetricsCard window="30d" onWindowChange={() => {}} />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByText(
        /Not measured yet\. Deploy frequency, Lead time, Change failure rate, Time to restore: Deploy an app/,
      ),
    ).toBeInTheDocument()
    expect(screen.queryByRole('term')).toBeNull()
  })

  it('asks for the selected project and environment', async () => {
    activateEnvironmentScope(true)
    setEnvironmentScope('env-1')
    setProjectScope('proj-1')
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response('{}', { status: 500 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <DeliveryMetricsCard window="7d" onWindowChange={() => {}} />
      </QueryClientProvider>,
    )
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      '/api/v1/delivery-metrics?window=7d&project=proj-1&environment=env-1',
    )
    resetEnvironmentScopeForTests()
    resetProjectScopeForTests()
  })

  it('asks the app route when limited to one app', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response('{}', { status: 500 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <DeliveryMetricsCard app="web" window="7d" onWindowChange={() => {}} />
      </QueryClientProvider>,
    )
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      '/api/v1/apps/web/delivery-metrics?window=7d',
    )
  })

  it('falls back to the default window', () => {
    expect(parseDeliveryWindow('1y')).toBe('30d')
    expect(parseDeliveryWindow('7d')).toBe('7d')
  })
})
