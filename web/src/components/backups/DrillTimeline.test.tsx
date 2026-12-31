import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { downloadCsv } from '../../lib/csvExport'
import { DrillTimeline } from './DrillTimeline'
// Sets react-i18next's instance, so it must stay after the component imports.
import '@/test/allI18n'

vi.mock('../../lib/csvExport', () => ({ downloadCsv: vi.fn() }))
vi.mock('../../queries/fixit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../queries/fixit')>()),
  useFixForCheck: () => undefined,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const drill = {
  id: 'd1',
  backup_id: 'bk1',
  resource_kind: 'database',
  database_name: 'main',
  trigger: 'scheduled',
  status: 'passed',
  stage: 'done',
  content_ok: true,
  bytes: 10,
  duration_ms: 5,
  started_at: '2026-12-20T00:00:00Z',
}

describe('DrillTimeline', () => {
  it('exports the full drill history as CSV', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
      Promise.resolve(new Response(JSON.stringify([drill]), { status: 200 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<DrillTimeline />)
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: 'Export CSV' }))
    await waitFor(() => expect(downloadCsv).toHaveBeenCalled())
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/backups/drills?limit=500', {
      signal: undefined,
    })
    const rows = vi.mocked(downloadCsv).mock.calls[0]?.[1]
    expect(rows?.[1]?.slice(0, 4)).toEqual([
      'main',
      'database',
      'scheduled',
      'passed',
    ])
  })

  it('offers a retry when the history fails to load', async () => {
    const fetchMock = vi.fn<(url: string) => Promise<Response>>(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<DrillTimeline />)
    const retry = await screen.findByRole(
      'button',
      { name: /routeError\.unreachable\.retry|try again|retry/i },
      { timeout: 4000 },
    )
    const before = fetchMock.mock.calls.length
    await userEvent.click(retry)
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })
})
