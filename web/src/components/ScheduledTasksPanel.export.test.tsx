import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { ScheduledTasksPanel } from './ScheduledTasksPanel'

const download = vi.hoisted(() =>
  vi.fn<(name: string, rows: string[][]) => void>(),
)
vi.mock('../lib/csvExport', () => ({ downloadCsv: download }))
vi.mock('./JobDialog', () => ({ JobDialog: () => null }))
vi.mock('./JobRunDots', () => ({ JobRunDots: () => null }))
vi.mock('./JobRunsPanel', () => ({ JobRunsPanel: () => null }))
vi.mock('./HistoryKeptCard', () => ({ HistoryKeptCard: () => null }))
vi.mock('./SparkJobsPanel', () => ({ default: () => null }))
vi.mock('./RunScheduledTaskButton', () => ({
  RunScheduledTaskButton: () => null,
}))
vi.mock('./DeleteScheduledTaskDialog', () => ({
  DeleteScheduledTaskDialog: () => null,
}))

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

function reply(body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))),
  )
}

it('exports the job list without commands', async () => {
  reply([
    {
      id: 'j1',
      name: 'nightly',
      command: ['run', '--token=secret'],
      schedule: '0 3 * * *',
      enabled: true,
      consecutive_failures: 0,
    },
  ])
  renderWithQueryI18n(<ScheduledTasksPanel appName="web" />)
  await userEvent.click(
    await screen.findByRole('button', { name: 'Download CSV' }),
  )

  expect(download.mock.calls[0]?.[1]?.[1]).toEqual([
    'nightly',
    '0 3 * * *',
    'true',
    '',
  ])
})
