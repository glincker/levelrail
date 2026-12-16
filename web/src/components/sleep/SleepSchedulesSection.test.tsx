import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../../test/allI18n'
import SleepSchedulesSection from './SleepSchedulesSection'

const create = vi.fn()
const update = vi.fn()
const pause = vi.fn()
const runNow = vi.fn()
const rows = vi.hoisted(() => ({
  list: [] as Array<Record<string, unknown>>,
}))
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('../../queries/apps', () => ({
  appKeys: { all: ['apps'] },
  useAppListOptional: () => ({
    data: [{ name: 'web', sleep: { idle_minutes: 30, sleeping: false } }],
  }),
}))
vi.mock('../../queries/projects', () => ({
  useProjectListOptional: () => ({ data: [] }),
}))
vi.mock('../../queries/databases', () => ({
  useDatabases: () => ({ data: [] }),
}))
vi.mock('../../queries/sleepSchedules', () => ({
  useSleepSchedules: () => ({
    data: rows.list,
    error: null,
    isPending: false,
  }),
  useUpdateSleepSchedule: () => ({
    mutate: update,
    isPending: false,
    error: null,
  }),
  usePauseSleepSchedule: () => ({
    mutate: pause,
    isPending: false,
    error: null,
  }),
  useResumeSleepSchedule: () => ({
    mutate: vi.fn(),
    isPending: false,
    error: null,
  }),
  useRunSleepSchedule: () => ({
    mutate: runNow,
    isPending: false,
    error: null,
    data: { schedule: { last_result: 'slept 1 app' } },
  }),
  useSleepScheduleActions: () => ({
    create: { mutate: create, isPending: false, error: null },
    remove: { mutate: vi.fn(), isPending: false, error: null },
  }),
}))

async function openSection() {
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <SleepSchedulesSection />
      </QueryClientProvider>
    </AllI18n>,
  )
  const details = screen.getByText('Sleep schedules').closest('details')
  if (!details) throw new Error('no details')
  details.open = true
  fireEvent(details, new Event('toggle'))
  await screen.findByText(/current permissions/)
}

describe('SleepSchedulesSection', () => {
  it('states the rules and creates a schedule from the weekends preset', async () => {
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <SleepSchedulesSection />
        </QueryClientProvider>
      </AllI18n>,
    )
    const summary = screen.getByText('Sleep schedules')
    const details = summary.closest('details')
    if (!details) throw new Error('no details')
    details.open = true
    fireEvent(details, new Event('toggle'))
    await screen.findByText(/current permissions/)
    expect(screen.getByText(/stopped by hand/)).toBeTruthy()
    fireEvent.click(await screen.findByRole('radio', { name: /Weekends off/ }))
    fireEvent.click(screen.getByRole('button', { name: 'All idle apps' }))
    fireEvent.click(screen.getByRole('button', { name: 'Create schedule' }))
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create.mock.calls[0]?.[0]).toMatchObject({
      name: 'Weekends off',
      sleep_cron: '0 20 * * 5',
      wake_cron: '0 7 * * 1',
      apps: ['web'],
    })
  })

  describe('row actions', () => {
    const row = {
      id: 's1',
      name: 'Nights',
      timezone: 'UTC',
      sleep_cron: '0 22 * * *',
      wake_cron: '0 7 * * *',
      apps: ['web'],
      enabled: true,
    }

    it('edits with a PATCH of only the changed fields', async () => {
      rows.list = [row]
      await openSection()
      fireEvent.click(
        screen.getByRole('button', { name: 'Edit schedule Nights' }),
      )
      fireEvent.click(await screen.findByRole('button', { name: 'Advanced' }))
      fireEvent.change(screen.getByDisplayValue('Nights'), {
        target: { value: 'Late nights' },
      })
      fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
      await waitFor(() => expect(update).toHaveBeenCalled())
      expect(update.mock.calls[0]?.[0]).toEqual({
        id: 's1',
        changes: { name: 'Late nights' },
      })
    })

    it('renames a preset-named schedule when its preset changes', async () => {
      rows.list = [{ ...row, sleep_cron: '0 20 * * *' }]
      await openSection()
      fireEvent.click(
        screen.getByRole('button', { name: 'Edit schedule Nights' }),
      )
      fireEvent.click(
        await screen
          .findAllByRole('radio', { name: /Weekends off/ })
          .then((r) => r[r.length - 1] as HTMLElement),
      )
      fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
      await waitFor(() => expect(update).toHaveBeenCalled())
      expect(update.mock.calls[0]?.[0]).toMatchObject({
        changes: { name: 'Weekends off', sleep_cron: '0 20 * * 5' },
      })
    })

    it('pauses a schedule and shows the run now result once', async () => {
      rows.list = [{ ...row, last_result: 'slept 1 app' }]
      await openSection()
      fireEvent.click(
        screen.getByRole('button', { name: 'Pause schedule Nights' }),
      )
      expect(pause).toHaveBeenCalledWith('s1')
      fireEvent.click(screen.getByRole('button', { name: 'Sleep Nights now' }))
      expect(runNow).toHaveBeenCalledWith({ id: 's1', action: 'sleep' })
      expect(screen.getByText(/slept 1 app/)).toBeTruthy()
    })
  })
})
