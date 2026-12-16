import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../../test/allI18n'
import SleepScheduleEditor from './SleepScheduleEditor'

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
  useUpdateSleepSchedule: () => ({
    mutate: vi.fn(),
    isPending: false,
    error: null,
  }),
  useSleepScheduleActions: () => ({
    create: { mutate: vi.fn(), isPending: false, error: null },
  }),
}))

function renderEditor() {
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <SleepScheduleEditor />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('SleepScheduleEditor', () => {
  it('fills the cron pair from a preset and explains it under Advanced', () => {
    renderEditor()
    fireEvent.click(screen.getByRole('radio', { name: /Weekends off/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Advanced' }))
    expect(
      screen.getByLabelText<HTMLInputElement>(/Sleep \(cron\)/).value,
    ).toBe('0 20 * * 5')
    expect(screen.getByText(/Every Fri at/)).toBeTruthy()
    expect(screen.getByRole('img', { name: /Weekly preview/ })).toBeTruthy()
  })

  it('keeps Create disabled until a target is picked', () => {
    renderEditor()
    const create = screen.getByRole('button', { name: 'Create schedule' })
    expect((create as HTMLButtonElement).disabled).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'All idle apps' }))
    expect((create as HTMLButtonElement).disabled).toBe(false)
  })
})
