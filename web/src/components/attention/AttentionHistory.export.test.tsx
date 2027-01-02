import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { AttentionHistory } from './AttentionHistory'

const download = vi.hoisted(() =>
  vi.fn<(name: string, rows: string[][]) => void>(),
)
vi.mock('../../lib/csvExport', () => ({ downloadCsv: download }))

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

it('exports title, opened, cleared and who silenced it', async () => {
  reply({
    items: [
      {
        id: 'a1',
        key: 'k',
        severity: 'warning',
        title: 'Disk low',
        link: '/x',
        opened_at: '2026-12-01T00:00:00Z',
        cleared_at: '2026-12-01T01:00:00Z',
        duration_seconds: 3600,
        silenced: true,
        silenced_by: 'ada',
      },
    ],
  })
  renderWithQueryI18n(<AttentionHistory />)
  await userEvent.click(screen.getByRole('button', { name: 'Warning history' }))
  await userEvent.click(
    await screen.findByRole('button', { name: 'Download CSV' }),
  )

  expect(download.mock.calls[0]?.[1]?.[1]).toEqual([
    'Disk low',
    '2026-12-01T00:00:00Z',
    '2026-12-01T01:00:00Z',
    'ada',
  ])
})
