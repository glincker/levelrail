import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { RestoreHistoryTableView } from './RestoreHistoryTable'

const download = vi.hoisted(() => vi.fn())
vi.mock('../lib/csvExport', () => ({ downloadCsv: download }))

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

it('exports a header and one row per restore', async () => {
  renderWithQueryI18n(
    <RestoreHistoryTableView
      history={[
        {
          id: 'rst_1',
          backup_history_id: 'bkh_1',
          status: 'succeeded',
          started_at: '2026-12-01T00:00:00Z',
        },
      ]}
      isLoading={false}
      error={null}
    />,
  )
  await userEvent.click(
    await screen.findByRole('button', { name: 'Download CSV' }),
  )

  expect(download.mock.calls[0]?.[1]).toEqual([
    ['Status', 'From backup', 'Started', 'Finished'],
    ['succeeded', 'bkh_1', '2026-12-01T00:00:00Z', ''],
  ])
})
