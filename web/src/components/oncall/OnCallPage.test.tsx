import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { whoAt } from '@/lib/oncallTimeline'
import type { OnCallSchedule } from '../../queries/oncall'
import { OnCallPage } from './OnCallPage'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })

const schedule: OnCallSchedule = {
  id: 'oc_1',
  name: 'Platform',
  timezone: 'UTC',
  handoff: 'daily',
  handoff_weekday: 1,
  handoff_time: '00:00',
  start_date: '2026-01-01',
  members: [{ user_id: 'u1' }, { user_id: 'u2' }],
  overrides: [],
  steps: [],
  enabled: true,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
}

describe('oncall rotation', () => {
  it('rotates daily and prefers an override', () => {
    const day1 = Date.parse('2026-01-01T12:00:00Z')
    const day2 = Date.parse('2026-01-02T12:00:00Z')
    expect(whoAt(schedule, day1)?.userId).toBe('u1')
    expect(whoAt(schedule, day2)?.userId).toBe('u2')
    const withOverride = {
      ...schedule,
      overrides: [
        {
          id: 'ov_1',
          user_id: 'u2',
          starts_at: '2026-01-01T10:00:00Z',
          ends_at: '2026-01-01T14:00:00Z',
        },
      ],
    }
    expect(whoAt(withOverride, day1)).toEqual({
      userId: 'u2',
      override: true,
    })
  })
})

describe('OnCallPage', () => {
  it('shows who is on call now and the week strip', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/oncall/now')
            ? json([
                {
                  schedule_id: 'oc_1',
                  schedule: 'Platform',
                  user_id: 'u1',
                  override: false,
                  next: { user_id: 'u2' },
                },
              ])
            : url.endsWith('/oncall/schedules')
              ? json([schedule])
              : json([]),
        ),
      ),
    )
    renderWithQueryI18n(<OnCallPage />)
    expect(await screen.findByTestId('week-strip')).toBeTruthy()
    expect(await screen.findByText('Next: u2')).toBeTruthy()
    expect(screen.getAllByText('Platform').length).toBeGreaterThan(0)
  })
})
