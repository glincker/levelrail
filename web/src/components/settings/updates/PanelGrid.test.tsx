import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ann, mockApi } from '@/components/announcements/announcementsTestApi'
import { renderInRouter } from '@/test/renderInRouter'
import type { UpdateStatus } from '@/queries/updates'
import { PanelGrid } from './PanelGrid'
import '@/test/allI18n'

const status: UpdateStatus = {
  current_version: 'v1.0.0',
  latest_version: 'v1.0.0',
  update_available: false,
  release_url: null,
  published_at: null,
}

const change = (n: number, acknowledged = true) => ({
  id: `uh_${n}`,
  kind: 'upgraded',
  from_version: `v0.${n - 1}.0`,
  to_version: `v0.${n}.0`,
  occurred_at: `2026-10-0${n}T00:00:00Z`,
  acknowledged,
})

const point = (n: number) => ({
  id: `rp_${n}`,
  version: `v0.${n}.0`,
  created_at: `2026-10-0${n}T00:00:00Z`,
  size_bytes: 1024 * 1024,
  database_restore_needed: false,
  can_restore: true,
})

const ANNOUNCEMENT_SETTINGS =
  'GET /api/v1/settings/runtime?keys=updates.announcements,updates.announcements_feed_url,updates.announcements_interval,updates.announcements_newsletter'

function seed(over: Record<string, unknown> = {}) {
  return mockApi({
    'GET /api/v1/updates/auto': {
      mode: 'patch',
      window_cron: '0 2 * * *',
      window_duration_minutes: 180,
      timezone: 'Europe/Berlin',
      min_release_age_days: 0,
      server_timezone: 'UTC',
    },
    'GET /api/v1/updates/settings': {
      channel: 'stable',
      auto_update_enabled: true,
    },
    'GET /api/v1/updates/preflight': {
      checks: [
        { code: 'disk_space', name: 'Free disk', status: 'ok', message: 'ok' },
        {
          code: 'docker_engine',
          name: 'Docker Engine',
          status: 'warn',
          message: 'Docker is old',
        },
      ],
    },
    'GET /api/v1/updates/history': {
      current_version: 'v0.6.0',
      unacknowledged: 1,
      entries: [6, 5, 4, 3, 2, 1].map((n) => change(n, n !== 6)),
      agent_changes: [],
    },
    'GET /api/v1/updates/self-upgrade/attempts': { attempts: [] },
    'GET /api/v1/updates/restore-points': {
      restore_points: [1, 2, 3, 4].map(point),
    },
    'GET /api/v1/announcements': {
      items: [ann()],
      status: { mode: 'all', trust_configured: true, last_error: '' },
    },
    [ANNOUNCEMENT_SETTINGS]: { settings: [] },
    ...over,
  }).calls
}

afterEach(() => vi.unstubAllGlobals())

describe('PanelGrid', () => {
  it('shows every panel body without a click, on its deep link anchor', async () => {
    seed()
    await renderInRouter(<PanelGrid status={status} />)
    expect(await screen.findByText('Docker is old')).toBeVisible()
    expect(screen.getByText('1 Pass')).toBeVisible()
    expect(await screen.findByText('Patch available')).toBeVisible()
    for (const id of [
      'auto-updates',
      'safety-checks',
      'upgrade-attempts',
      'release-history',
      'announcements',
    ]) {
      expect(document.getElementById(id), id).not.toBeNull()
    }
  })

  it('keeps the history to four rows and acknowledges in place', async () => {
    const calls = seed()
    await renderInRouter(<PanelGrid status={status} />)
    const list = await screen.findByRole('list', { name: 'Upgrade history' })
    expect(within(list).getAllByRole('listitem')).toHaveLength(4)
    await userEvent.click(
      within(list).getByRole('button', { name: 'Acknowledge v0.6.0' }),
    )
    await waitFor(() =>
      expect(calls).toContainEqual(
        expect.objectContaining({
          url: '/api/v1/updates/history/uh_6/ack',
          method: 'POST',
        }),
      ),
    )
  })

  it('offers the three newest restore points, behind the typed confirm', async () => {
    seed()
    await renderInRouter(<PanelGrid status={status} />)
    const list = await screen.findByRole('list', { name: 'Restore points' })
    const rows = within(list).getAllByRole('listitem')
    expect(rows).toHaveLength(3)
    expect(within(rows[0]!).getByText('v0.4.0')).toBeVisible()
    await userEvent.click(within(rows[0]!).getByRole('button'))
    expect(await screen.findByText('Restore v0.4.0?')).toBeVisible()
  })

  it('opens the full announcement settings in a modal', async () => {
    seed()
    await renderInRouter(<PanelGrid status={status} />)
    await userEvent.click(
      screen.getByRole('button', { name: 'Feed settings: Announcements' }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(
      await within(dialog).findByText('What a check reveals'),
    ).toBeVisible()
  })
})
