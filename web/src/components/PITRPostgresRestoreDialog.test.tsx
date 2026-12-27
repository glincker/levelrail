import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PITRPostgresRestoreDialog } from './PITRPostgresRestoreDialog'
import { isoToLocalInputValue } from '../lib/pitrTime'
import { renderWithQuery } from '@/test/renderWithQuery'
import type { PITRStatus } from '../types/pitr'

const status: PITRStatus = {
  enabled: true,
  has_base_backup: true,
  restore_modes: ['in_place', 'new_database'],
  window_start: '2026-08-14T00:00:00Z',
  window_end: '2026-08-14T06:00:00Z',
}

const backups = [
  {
    id: 'bb_1',
    database_name: 'main',
    target_id: 't',
    size_bytes: 1,
    status: 'succeeded' as const,
    started_at: '2026-08-14T00:00:00Z',
  },
]

afterEach(() => {
  vi.unstubAllGlobals()
})

async function openDialog() {
  const user = userEvent.setup()
  renderWithQuery(
    <PITRPostgresRestoreDialog
      databaseName="main"
      pitrWindow={status}
      succeededBackups={backups}
    />,
  )
  await user.click(screen.getByRole('button', { name: 'Restore to timestamp' }))
  return user
}

describe('PITRPostgresRestoreDialog', () => {
  it('restores into a new database by default and sends restore_as', async () => {
    const fetchMock = vi.fn<typeof fetch>((_url, init) =>
      Promise.resolve(
        init?.method === 'POST'
          ? Response.json({}, { status: 202 })
          : Response.json([]),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = await openDialog()
    expect(screen.getByText(/is not touched/)).toBeInTheDocument()
    await user.type(
      screen.getByLabelText('Restore to'),
      isoToLocalInputValue('2026-08-14T01:00:00Z'),
    )
    await user.click(
      screen.getByRole('button', { name: 'Restore into new database' }),
    )
    await waitFor(() => {
      expect(
        fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')?.[1]?.body,
      ).toContain('"restore_as":"main-restore"')
    })
  })

  it('flags an invalid new database name before submitting', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(() => Promise.resolve(Response.json([]))),
    )
    const user = await openDialog()
    const name = screen.getByDisplayValue('main-restore')
    await user.clear(name)
    await user.type(name, 'Bad_Name')
    expect(screen.getByRole('alert')).toHaveTextContent('lowercase letters')
    expect(
      screen.getByRole('button', { name: 'Restore into new database' }),
    ).toBeDisabled()
  })

  it('blocks a time outside the window and asks to confirm in place', async () => {
    const user = await openDialog()
    await user.click(screen.getByRole('radio', { name: 'In place' }))
    expect(screen.getByLabelText(/to confirm/)).toBeInTheDocument()
    await user.type(
      screen.getByLabelText('Restore to'),
      isoToLocalInputValue('2026-08-15T01:00:00Z'),
    )
    expect(screen.getByRole('alert')).toHaveTextContent('outside')
    expect(
      screen.getByRole('button', { name: 'Restore database' }),
    ).toBeDisabled()
  })
})
