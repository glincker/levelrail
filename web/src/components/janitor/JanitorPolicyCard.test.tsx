import { cleanup, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { renderWithQuery } from '@/test/renderWithQuery'
import type { JanitorPolicy } from '../../queries/janitor'
import { JanitorPolicyCard } from './JanitorPolicyCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const policy: JanitorPolicy = {
  enabled: true,
  dry_run: false,
  interval_minutes: 60,
  disk_free_budget_percent: 10,
  build_cache_budget_mb: 0,
  build_cache_max_age_hours: 24,
  volume_quarantine_days: 7,
  delete_orphan_volumes: false,
  attempt_retention_days: 30,
  attempt_keep_per_app: 5,
  disabled_stages: [],
}

describe('JanitorPolicyCard', () => {
  it('asks before volume deletion is turned on', async () => {
    const fetchSpy = vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(policy))),
    )
    vi.stubGlobal('fetch', fetchSpy)
    renderWithQuery(
      <AllI18n>
        <JanitorPolicyCard policy={policy} />
      </AllI18n>,
    )
    await userEvent.click(
      screen.getByRole('switch', { name: /Delete volumes after quarantine/ }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Save policy' }))
    expect(await screen.findByText(/held for 7 days/)).toBeTruthy()
    expect(fetchSpy).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('button', { name: 'Save and allow removal' }),
    )
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalled()
    })
  })
})
