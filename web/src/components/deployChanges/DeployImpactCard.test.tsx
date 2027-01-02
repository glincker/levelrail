import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DeployImpactCard } from './DeployImpactCard'

const side = (cpu: number) => ({
  from: '2026-01-01T00:00:00Z',
  to: '2026-01-01T00:15:00Z',
  requests: null,
  error_rate_5xx: null,
  p95_ms: null,
  cpu_percent: cpu,
  memory_bytes: null,
})

function stub(verdict: 'worse' | 'ok') {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input)
      const body = url.endsWith('/impact')
        ? {
            deploy_id: 'new',
            verdict,
            reasons: verdict === 'worse' ? ['cpu'] : [],
            complete: true,
            window_seconds: 900,
            before: side(10),
            after: side(60),
            rollback_deploy_id: 'old',
          }
        : [{ id: 'old', image: 'img:1', status: 'succeeded' }]
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('DeployImpactCard', () => {
  it('names the reason and offers rollback when worse', async () => {
    stub('worse')
    renderWithQueryI18n(<DeployImpactCard appName="web" deployId="new" />)
    expect(
      await screen.findByText('Worse after this deploy: CPU'),
    ).toBeVisible()
    expect(screen.getByRole('button', { name: 'Roll back' })).toBeVisible()
    expect(screen.getByText('60.0%')).toBeVisible()
    // Only the measure that got worse is coloured.
    expect(screen.getByText('60.0%')).toHaveClass('text-tone-warning')
    expect(screen.getByText('10.0%')).not.toHaveClass('text-tone-warning')
  })

  it('offers no rollback when nothing got worse', async () => {
    stub('ok')
    renderWithQueryI18n(<DeployImpactCard appName="web" deployId="new" />)
    expect(
      await screen.findByText('No clear change for the worse.'),
    ).toBeVisible()
    expect(screen.queryByRole('button')).toBeNull()
  })
})
