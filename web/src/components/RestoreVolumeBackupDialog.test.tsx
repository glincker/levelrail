import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { BackupHistoryRecord } from '../types/backupHistory'
import { RestoreVolumeBackupDialog } from './RestoreVolumeBackupDialog'

const none = { files: 0, bytes: 0 }
const preview = {
  backup_id: 'b1',
  taken_at: '2026-12-01T00:00:00Z',
  excluded_paths: ['cache'],
  add: none,
  overwrite: none,
  delete: none,
  unchanged: none,
  left_out: none,
  changes: null,
  truncated: false,
  incomplete: false,
}

function answer(status: number, body: unknown) {
  return Promise.resolve(
    new Response(JSON.stringify(body), {
      status,
      headers: { 'Content-Type': 'application/json' },
    }),
  )
}

// Serves the comparison and refuses a restore that does not accept the excluded paths.
function stubServer(comparison: () => Promise<Response>) {
  const bodies: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method !== 'POST') {
        return url.endsWith('/restore-preview') ? comparison() : answer(200, [])
      }
      const body = JSON.parse(init.body as string) as {
        accept_excluded?: boolean
      }
      bodies.push(body)
      return body.accept_excluded
        ? answer(202, { id: 'r1', status: 'running' })
        : answer(409, {
            error: 'this backup left out cache',
            code: 'backup_excluded_paths',
            excluded_paths: ['cache'],
          })
    }),
  )
  return bodies
}

async function openDialog() {
  renderWithQueryI18n(
    <RestoreVolumeBackupDialog
      appName="web"
      volumeName="data"
      backup={{ id: 'b1' } as BackupHistoryRecord}
    />,
  )
  fireEvent.click(await screen.findByRole('button', { name: 'Restore' }))
  const dialog = within(await screen.findByRole('dialog'))
  fireEvent.change(dialog.getByLabelText(/to confirm/), {
    target: { value: 'web/data' },
  })
  return dialog
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RestoreVolumeBackupDialog', () => {
  it('names the excluded paths and accepts them only when ticked', async () => {
    const bodies = stubServer(() => answer(200, preview))
    const dialog = await openDialog()
    const box = await dialog.findByRole('checkbox', {
      name: /current files in cache/,
    })
    expect(box).not.toBeChecked()
    fireEvent.click(dialog.getByRole('button', { name: 'Restore volume' }))
    await dialog.findByText('this backup left out cache')
    expect(bodies).toEqual([{ backup_id: 'b1' }])

    fireEvent.click(box)
    fireEvent.click(dialog.getByRole('button', { name: 'Restore volume' }))
    await waitFor(() => {
      expect(bodies[1]).toEqual({ backup_id: 'b1', accept_excluded: true })
    })
  })

  it('asks from the refusal when the files could not be compared', async () => {
    stubServer(() => answer(504, { error: 'too slow' }))
    const dialog = await openDialog()
    await dialog.findByText(/too slow/)
    expect(dialog.queryByRole('checkbox')).toBeNull()
    fireEvent.click(dialog.getByRole('button', { name: 'Restore volume' }))
    expect(
      await dialog.findByRole('checkbox', { name: /current files in cache/ }),
    ).not.toBeChecked()
  })
})
