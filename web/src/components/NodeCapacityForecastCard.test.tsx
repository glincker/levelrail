import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '@/test/testQueryClient'
import { NodeCapacityForecastCard } from './NodeCapacityForecastCard'
import nodesEn from '../locales/en/nodes.json'
import commonEn from '../locales/en/common.json'

const metric = (days: number) => ({
  current_used_bytes: 1024 ** 3,
  total_bytes: 4 * 1024 ** 3,
  slope_bytes_per_day: 1024 ** 2,
  days_until_full: days,
})
const failure = vi.hoisted(() => ({
  error: null as Error | null,
  refetch: vi.fn(),
}))
vi.mock('../queries/nodes', () => ({
  useNodeCapacityForecast: () =>
    failure.error
      ? { error: failure.error, refetch: failure.refetch }
      : { data: { disk: metric(5), memory: metric(0.5) } },
}))
vi.mock('../queries/nodeCapacity', () => ({
  useNodeCapacity: () => ({ data: { cleanup_supported: true } }),
}))
vi.mock('./nodes/FreeSpaceDialog', () => ({
  FreeSpaceDialog: () => <button type="button">free-space</button>,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['nodes', 'common'],
  resources: { en: { nodes: nodesEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

describe('NodeCapacityForecastCard', () => {
  it('gives each trend its own action', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <NodeCapacityForecastCard nodeId="n1" />
      </I18nextProvider>,
    )
    expect(screen.getByText('Full in about 5 days')).toBeTruthy()
    expect(screen.getByText('Full in less than a day')).toBeTruthy()
    expect(screen.getByText('free-space')).toBeTruthy()
    expect(screen.getByText('Review app memory')).toBeTruthy()
  })

  it('says the forecast failed to load and retries', () => {
    failure.error = new Error('boom')
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <NodeCapacityForecastCard nodeId="n1" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(failure.refetch).toHaveBeenCalled()
    failure.error = null
  })
})
