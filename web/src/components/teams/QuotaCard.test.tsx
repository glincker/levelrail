import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { QuotaCard } from './QuotaCard'

const limits = {
  max_apps: 0,
  max_databases: 0,
  max_memory_mb: 0,
  max_cpu: 0,
  max_previews: 0,
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('QuotaCard live usage', () => {
  it('drops the reserved figure when nothing is reserved', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              scope: 'team',
              scope_id: 't1',
              name: 'Core',
              limits,
              effective_limits: limits,
              usage: {
                apps: 1,
                databases: 0,
                memory_mb: 0,
                cpu: 0,
                previews: 0,
              },
              live_usage: {
                memory_mb: 128,
                cpu: 0.5,
                sampled_apps: 1,
                total_apps: 2,
              },
              warn_percent: 80,
              can_manage: false,
            }),
          ),
        ),
      ),
    )
    renderWithQueryI18n(<QuotaCard scope="team" scopeId="t1" />)
    expect(
      await screen.findByText('In use now: 128 (1 of 2 apps reporting)'),
    ).toBeVisible()
    expect(screen.queryByText(/\bof\b.*\breserved\b/i)).toBeNull()
  })
})
