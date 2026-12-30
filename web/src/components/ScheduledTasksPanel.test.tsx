import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ScheduledTasksPanel } from './ScheduledTasksPanel'

vi.mock('./JobDialog', () => ({ JobDialog: () => null }))
vi.mock('./JobRunDots', () => ({ JobRunDots: () => null }))
vi.mock('./JobRunsPanel', () => ({
  JobRunsPanel: (props: { jobId: string }) => <p>{`history ${props.jobId}`}</p>,
}))
vi.mock('./HistoryKeptCard', () => ({ HistoryKeptCard: () => null }))
vi.mock('./SparkJobsPanel', () => ({ default: () => null }))
vi.mock('./RunScheduledTaskButton', () => ({
  RunScheduledTaskButton: () => null,
}))
vi.mock('./DeleteScheduledTaskDialog', () => ({
  DeleteScheduledTaskDialog: () => null,
}))
vi.mock('./schedules/JobsBulkToggleDialog', () => ({
  JobsBulkToggleDialog: (props: { appName: string; initialMode: string }) => (
    <p>{`bulk ${props.initialMode} ${props.appName}`}</p>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

describe('ScheduledTasksPanel bulk actions', () => {
  it('opens the dialog for one app and drops it for another', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify([
              {
                id: 'j1',
                name: 'nightly',
                command: ['true'],
                schedule: '0 3 * * *',
                enabled: true,
                consecutive_failures: 0,
              },
            ]),
          ),
        ),
      ),
    )
    const client = createTestQueryClient()
    const page = (app: string) => (
      <AllI18n>
        <QueryClientProvider client={client}>
          <ScheduledTasksPanel appName={app} />
        </QueryClientProvider>
      </AllI18n>
    )
    const { rerender } = render(page('web'))
    const user = userEvent.setup()

    const pause = await screen.findByRole('button', { name: 'Pause all' })
    expect(screen.getByRole('button', { name: 'Turn on jobs' })).toBeDisabled()
    await user.click(pause)
    expect(await screen.findByText('bulk pause web')).toBeInTheDocument()

    rerender(page('api'))
    expect(screen.queryByText(/^bulk /)).not.toBeInTheDocument()
  })
})

describe('ScheduledTasksPanel list keys', () => {
  it('moves to a job with j', async () => {
    Element.prototype.scrollIntoView = vi.fn()
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify([
              {
                id: 'j1',
                name: 'nightly',
                command: ['true'],
                schedule: '0 3 * * *',
                enabled: true,
                consecutive_failures: 0,
              },
            ]),
          ),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScheduledTasksPanel appName="web" />
        </QueryClientProvider>
      </AllI18n>,
    )
    await screen.findByRole('button', { name: 'Pause all' })
    await userEvent.setup().keyboard('j')
    expect(document.activeElement?.closest('tbody')).not.toBeNull()
  })
})

describe('ScheduledTasksPanel failure streak', () => {
  it('opens that job history from the keyboard', async () => {
    const scrollIntoView = vi.fn()
    Element.prototype.scrollIntoView = scrollIntoView
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify([
              {
                id: 'j1',
                name: 'nightly',
                command: ['true'],
                schedule: '0 3 * * *',
                enabled: true,
                consecutive_failures: 3,
                last_run_at: '2026-08-15T03:00:00Z',
                last_run_status: 'failed',
              },
            ]),
          ),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ScheduledTasksPanel appName="web" />
        </QueryClientProvider>
      </AllI18n>,
    )
    const user = userEvent.setup()
    const streak = await screen.findByRole('button', {
      name: '3 failed in a row',
    })
    streak.focus()
    await user.keyboard('{Enter}')
    expect(scrollIntoView).toHaveBeenCalled()
    expect(await screen.findByText('history j1')).toBeInTheDocument()
  })
})
