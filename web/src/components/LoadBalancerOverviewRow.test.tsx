import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { LoadBalancerOverviewRow } from './LoadBalancerOverviewRow'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="#x">{children}</a>,
}))

describe('LoadBalancerOverviewRow', () => {
  it('says health checks are off instead of waiting for one', () => {
    render(
      <LoadBalancerOverviewRow
        item={{
          app: 'web',
          service: 'web',
          algorithm: 'least_conn',
          state: 'balancing',
          upstreams_total: 2,
          upstreams_healthy: 2,
          config_updated_at: '2026-01-01T00:00:00Z',
          active_health_check: false,
        }}
      />,
      { wrapper: AllI18n },
    )
    expect(screen.getByText('Health checks off')).toBeInTheDocument()
  })

  it('says why a balancer is degraded', () => {
    render(
      <LoadBalancerOverviewRow
        item={{
          app: 'web',
          service: 'web',
          algorithm: 'least_conn',
          state: 'degraded',
          upstreams_total: 1,
          upstreams_healthy: 1,
          reason: 'UpstreamsDegraded',
          config_updated_at: '2026-01-01T00:00:00Z',
          active_health_check: false,
        }}
      />,
      { wrapper: AllI18n },
    )
    expect(
      screen.getByText('Some copies are not in the pool'),
    ).toBeInTheDocument()
  })
})
