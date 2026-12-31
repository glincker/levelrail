import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { AppAutoscaleCard } from './AppAutoscaleCard'

const save = vi.hoisted(() => vi.fn())
vi.mock('./autoscale/AutoscaleHistory', () => ({
  AutoscaleHistory: () => null,
}))
vi.mock('../queries/autoscale', () => ({
  isGaugeMetric: () => false,
  isQueueMetric: () => false,
  autoscaleQueryOptions: () => ({
    queryKey: ['t'],
    queryFn: () => ({
      min_replicas: 1,
      max_replicas: 4,
      effective_max: 4,
      metric: 'cpu_percent',
      target: 70,
      current: 4,
      desired: 4,
      value: 95,
      value_known: true,
      blocked_by: 'max_replicas',
      flapping: false,
      condition: { healthy: false, reason: 'AtMaximum', message: 'At max' },
    }),
  }),
  useAutoscaleActions: () => ({
    save: { mutate: save, isPending: false, error: null, reset: vi.fn() },
    clear: { mutate: vi.fn(), isPending: false, error: null, reset: vi.fn() },
  }),
}))

describe('AppAutoscaleCard', () => {
  it('raises the maximum by one in one click', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AppAutoscaleCard appName="web" />
      </QueryClientProvider>,
      { wrapper: AllI18n },
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Raise maximum to 5' }),
    )
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({ max_replicas: 5, min_replicas: 1 }),
      expect.anything(),
    )
  })
})
