import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, expect, it, vi } from 'vitest'
import { Wrap } from './onboardingTestKit'
import UpdatesStep from './UpdatesStep'

const setPolicy = vi.fn()
const setSettings = vi.fn()
const POLICY = {
  mode: 'off',
  effective: 'off',
  window_cron: '0 3 * * *',
  window_duration_minutes: 60,
  timezone: 'UTC',
  server_timezone: 'UTC',
  min_release_age_days: 1,
  notify_channel_ids: [],
  paused: true,
  next_window: null,
}
let policy: typeof POLICY | null = POLICY

const idle = { isPending: false, isError: false, error: null, reset: vi.fn() }

vi.mock('../../queries/upgradeSchedule', async (load) => ({
  ...(await load<typeof import('../../queries/upgradeSchedule')>()),
  policyQueryOptions: () => ({
    queryKey: ['policy'],
    queryFn: () => Promise.resolve(policy),
  }),
  useSetPolicy: () => ({ ...idle, mutateAsync: setPolicy }),
  useBackupNow: () => ({ ...idle, mutate: vi.fn() }),
  useRecheckPreflight: () => ({ ...idle, mutate: vi.fn() }),
}))
vi.mock('../../queries/updates', async (load) => ({
  ...(await load<typeof import('../../queries/updates')>()),
  updatesQueryOptions: () => ({
    queryKey: ['updates'],
    queryFn: () => Promise.resolve({ current_version: '2.0.1' }),
  }),
  updateSettingsQueryOptions: () => ({
    queryKey: ['settings'],
    queryFn: () =>
      Promise.resolve({ channel: 'stable', auto_update_enabled: false }),
  }),
  useSetUpdateSettings: () => ({ ...idle, mutateAsync: setSettings }),
}))

beforeEach(() => {
  policy = POLICY
  setPolicy.mockReset().mockResolvedValue(POLICY)
  setSettings.mockReset().mockResolvedValue({})
})

it('turns on the schedule and the background checks with one button', async () => {
  render(<UpdatesStep />, { wrapper: Wrap })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Turn on automatic updates' }),
  )
  await waitFor(() =>
    expect(setSettings).toHaveBeenCalledWith({
      channel: 'stable',
      auto_update_enabled: true,
    }),
  )
  expect(setPolicy).toHaveBeenCalledWith(
    expect.objectContaining({ mode: 'patch', paused: false }),
  )
})

it('leaves the background checks alone when the schedule is refused', async () => {
  setPolicy.mockRejectedValue(new Error('nope'))
  render(<UpdatesStep />, { wrapper: Wrap })
  fireEvent.click(
    await screen.findByRole('button', { name: 'Turn on automatic updates' }),
  )
  await waitFor(() => expect(setPolicy).toHaveBeenCalled())
  expect(setSettings).not.toHaveBeenCalled()
})

it('shows only the version to someone who may not change updates', async () => {
  policy = null
  render(<UpdatesStep />, { wrapper: Wrap })
  expect(await screen.findByText('Running 2.0.1')).toBeTruthy()
  expect(
    screen.queryByRole('button', { name: 'Turn on automatic updates' }),
  ).toBeNull()
  expect(screen.queryByRole('button', { name: 'Check now' })).toBeNull()
})
