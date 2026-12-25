import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { OnCallSchedule } from '../../queries/oncall'
import ReachCheck from './ReachCheck'

afterEach(() => vi.unstubAllGlobals())

const schedule: OnCallSchedule = {
  id: 'oc_1',
  name: 'Payments',
  timezone: 'UTC',
  handoff: 'weekly',
  handoff_weekday: 1,
  handoff_time: '09:00',
  start_date: '2026-01-05',
  members: [{ user_id: 'ann' }, { user_id: 'user_gone' }],
  overrides: [],
  steps: [{ after_minutes: 0, target: 'oncall' }],
  enabled: true,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

const report = {
  schedule_id: 'oc_1',
  schedule: 'Payments',
  verdict: 'nobody',
  from: '2026-01-05T09:00:00Z',
  until: '2026-02-02T09:00:00Z',
  spans: [
    {
      from: '2026-01-12T09:00:00Z',
      until: '2026-01-19T09:00:00Z',
      user_id: 'user_gone',
      verdict: 'nobody',
      issues: [{ code: 'person_removed', step: 1, user_id: 'user_gone' }],
    },
  ],
}

describe('ReachCheck', () => {
  it('explains the gap and refuses a cover that would reach nobody', async () => {
    const fetchMock = vi.fn(async () =>
      Promise.resolve(
        new Response(JSON.stringify(report), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <ReachCheck
        schedule={schedule}
        users={[]}
        nameOf={(id) => id}
        canWrite
      />,
    )
    expect(
      await screen.findByText(/user_gone is not in the user list/),
    ).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cover' }))
    expect(
      await screen.findByText(/No channel would reach ann/),
    ).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
