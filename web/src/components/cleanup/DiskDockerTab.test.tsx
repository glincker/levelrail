import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { DiskDockerTab } from './DiskDockerTab'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('./DiskAutopilotCard', () => ({ DiskAutopilotCard: () => null }))
vi.mock('./DiskBudgetCard', () => ({ DiskBudgetCard: () => null }))
vi.mock('./DockerNetworksCard', () => ({ DockerNetworksCard: () => null }))
vi.mock('../janitor/JanitorPolicyCard', () => ({
  JanitorPolicyCard: () => null,
}))
vi.mock('../janitor/RemoteNodesCard', () => ({ default: () => null }))

afterEach(() => {
  vi.unstubAllGlobals()
})

const status = {
  policy: { enabled: true, dry_run: false, disk_free_budget_percent: 15 },
  free_percent: 40,
  free_bytes: 40,
  total_bytes: 100,
  pressure: false,
  quarantine: [],
  total_reclaimed_bytes: 0,
}

const report = {
  id: 'r1',
  started_at: '2026-01-02T03:04:05Z',
  trigger: 'manual',
  dry_run: true,
  free_percent: 40,
  pressure: false,
  stages: [
    {
      stage: 'containers',
      status: 'ran',
      items: [{ name: 'old-web', size_bytes: 10, action: 'would_remove' }],
      reclaimed_bytes: 0,
    },
  ],
  reclaimed_bytes: 0,
}

describe('DiskDockerTab run now', () => {
  it('lists what goes and only deletes after the confirm', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.includes('/run?')
              ? report
              : url.includes('/runs')
                ? []
                : status,
          ),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<DiskDockerTab />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Run now' }),
    )
    expect(await screen.findByText('old-web')).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalledWith(
      '/api/v1/system/janitor/run?dry_run=false',
      { method: 'POST' },
    )
    await userEvent.click(screen.getByRole('button', { name: 'Delete now' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/system/janitor/run?dry_run=false',
        { method: 'POST' },
      )
    })
  })
})

describe('DiskDockerTab auto reclaim', () => {
  it('says why auto reclaim will do nothing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('/runs')
                ? []
                : { ...status, auto_reclaim_inactive: 'policy off' },
            ),
          ),
        ),
      ),
    )
    renderWithQueryI18n(<DiskDockerTab />)
    expect(
      await screen.findByText('Auto reclaim will do nothing'),
    ).toBeInTheDocument()
    expect(screen.getByText(/Turn on the cleanup policy/)).toBeInTheDocument()
  })
})

describe('DiskDockerTab quarantine', () => {
  it('lists every item after the toggle', async () => {
    const quarantine = Array.from({ length: 51 }, (_, i) => ({
      name: `vol-${i}`,
      size_bytes: 1,
      deletable_at: '2026-12-01T00:00:00Z',
      ready: false,
      delete_enabled: true,
    }))
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('/runs') ? [] : { ...status, quarantine },
            ),
          ),
        ),
      ),
    )
    renderWithQueryI18n(<DiskDockerTab />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Show all (51)' }),
    )
    expect(screen.getByText('vol-50')).toBeInTheDocument()
  })
})
