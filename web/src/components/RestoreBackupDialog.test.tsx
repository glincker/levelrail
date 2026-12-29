import { fireEvent, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { BackupHistoryRecord } from '../types/backupHistory'
import { RestoreBackupDialog } from './RestoreBackupDialog'

function stubPreview(busy: boolean) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            overwrites: 'all data',
            size_bytes: 1,
            taken_at: '2026-12-01T00:00:00Z',
            target_id: 't1',
            busy,
          }),
          { status: 200 },
        ),
      ),
    ),
  )
}

async function confirmName() {
  renderWithQueryI18n(
    <RestoreBackupDialog
      databaseName="db"
      backup={{ id: 'b1' } as BackupHistoryRecord}
    />,
  )
  fireEvent.click(await screen.findByRole('button', { name: 'Restore' }))
  const dialog = within(await screen.findByRole('dialog'))
  await dialog.findByText('all data')
  fireEvent.change(dialog.getByLabelText(/to confirm/), {
    target: { value: 'db' },
  })
  return dialog.getByRole('button', { name: 'Restore database' })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RestoreBackupDialog', () => {
  it('allows the restore once the name matches', async () => {
    stubPreview(false)
    expect(await confirmName()).toBeEnabled()
  })

  it('asks for a safety backup when the database has backup storage', async () => {
    const bodies: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          bodies.push(JSON.parse(init.body as string))
        }
        return Promise.resolve(
          new Response(
            JSON.stringify({ overwrites: 'all data', backup_target_id: 't1' }),
            { status: 200 },
          ),
        )
      }),
    )
    const confirm = await confirmName()
    await screen.findByRole('checkbox', {
      name: 'Back up the current data first',
    })
    fireEvent.click(confirm)
    await vi.waitFor(() => {
      expect(bodies).toEqual([{ backup_id: 'b1', safety_backup: true }])
    })
  })

  it('pauses the linked apps only when asked', async () => {
    const bodies: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') {
          bodies.push(JSON.parse(init.body as string))
        }
        const body = url.includes('link')
          ? { links: [{ app: 'web' }, { app: 'worker' }] }
          : { overwrites: 'all data' }
        return Promise.resolve(
          new Response(JSON.stringify(body), { status: 200 }),
        )
      }),
    )
    const confirm = await confirmName()
    const box = await screen.findByRole('checkbox', {
      name: 'Pause the 2 apps that use this database while restoring',
    })
    expect(box).not.toBeChecked()
    fireEvent.click(box)
    fireEvent.click(confirm)
    await vi.waitFor(() => {
      expect(bodies).toEqual([{ backup_id: 'b1', pause_apps: true }])
    })
  })

  it('blocks the restore while another one is running', async () => {
    stubPreview(true)
    expect(await confirmName()).toBeDisabled()
  })
})
