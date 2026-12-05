import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../../test/allI18n'
import SleepSchedulesSection from './SleepSchedulesSection'

const create = vi.fn()
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('../../queries/apps', () => ({
  useAppListOptional: () => ({ data: [{ name: 'web' }] }),
}))
vi.mock('../../queries/databases', () => ({
  useDatabases: () => ({ data: [] }),
}))
vi.mock('../../queries/sleepSchedules', () => ({
  useSleepSchedules: () => ({ data: [], error: null, isPending: false }),
  useSleepScheduleActions: () => ({
    create: { mutate: create, isPending: false, error: null },
    remove: { mutate: vi.fn(), isPending: false, error: null },
  }),
}))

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
    fireEvent.change(screen.getByLabelText('Preset'), {
      target: { value: 'weekends' },
    })
    fireEvent.click(screen.getByLabelText('web'))
    fireEvent.click(screen.getByRole('button', { name: 'Create schedule' }))
    await waitFor(() => expect(create).toHaveBeenCalled())
    expect(create.mock.calls[0]?.[0]).toMatchObject({
      name: 'weekends',
      sleep_cron: '0 20 * * 5',
      wake_cron: '0 7 * * 1',
      apps: ['web'],
    })
  })
})
