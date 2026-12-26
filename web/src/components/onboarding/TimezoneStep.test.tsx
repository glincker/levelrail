import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { utcClock } from '../../lib/zoneTime'
import { Wrap } from './onboardingTestKit'
import TimezoneStep from './TimezoneStep'

const setPolicy = vi.fn()
const POLICY = {
  mode: 'any',
  window_cron: '0 3 * * *',
  window_duration_minutes: 120,
  timezone: 'UTC',
  server_timezone: 'UTC',
  min_release_age_days: 0,
  notify_channel_ids: [],
  paused: false,
  default_applied: true,
}
let policy: typeof POLICY | null = POLICY

vi.mock('../../lib/userPreferences', async (load) => ({
  ...(await load<typeof import('../../lib/userPreferences')>()),
  browserTimezone: () => 'America/Chicago',
}))
vi.mock('../../queries/upgradeSchedule', async (load) => ({
  ...(await load<typeof import('../../queries/upgradeSchedule')>()),
  policyQueryOptions: () => ({
    queryKey: ['policy'],
    queryFn: () => Promise.resolve(policy),
  }),
  useSetPolicy: () => ({ mutate: setPolicy, isPending: false, error: null }),
}))

beforeEach(() => {
  policy = POLICY
  setPolicy.mockReset()
})

it('saves the browser zone at 02:00 and keeps the mode', async () => {
  render(<TimezoneStep />, { wrapper: Wrap })
  fireEvent.click(await screen.findByRole('button', { name: 'Save time zone' }))
  expect(setPolicy).toHaveBeenCalledWith(
    expect.objectContaining({
      mode: 'any',
      timezone: 'America/Chicago',
      window_cron: '0 2 * * *',
    }),
  )
})

it('offers nothing to someone who may not save', async () => {
  policy = null
  render(<TimezoneStep />, { wrapper: Wrap })
  await Promise.resolve()
  expect(screen.queryByRole('button', { name: 'Save time zone' })).toBeNull()
})

it('converts a wall time to UTC', () => {
  const winter = new Date('2026-01-15T12:00:00Z')
  expect(utcClock('America/Chicago', 2, 0, winter)).toBe('08:00')
  expect(utcClock('Asia/Kolkata', 2, 0, winter)).toBe('20:30')
})
