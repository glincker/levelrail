import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { TeamEventsCard } from './TeamEventsCard'

const download = vi.hoisted(() => vi.fn())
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

it('exports the shown events', async () => {
  reply([
    {
      id: 'e1',
      actor_name: 'ada',
      action: 'member.add',
      subject: 'bob',
      detail: 'viewer',
      created_at: '2026-12-01T00:00:00Z',
    },
  ])
  renderWithQueryI18n(<TeamEventsCard teamId="t1" />)
  await userEvent.click(
    await screen.findByRole('button', { name: 'Download CSV' }),
  )

  expect(download.mock.calls[0]?.[1]).toEqual([
    ['Time', 'Actor', 'Action', 'Subject', 'Detail'],
    ['2026-12-01T00:00:00Z', 'ada', 'member.add', 'bob', 'viewer'],
  ])
})
