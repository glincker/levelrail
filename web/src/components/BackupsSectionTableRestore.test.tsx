import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { DatabaseResource } from '../types/databaseDetail'
import { BackupsSection } from './BackupsSection'

vi.mock('./dbviewer/RestoreTableDialog', () => ({
  RestoreTableDialog: ({ databaseName }: { databaseName: string }) => (
    <p>restore dialog for {databaseName}</p>
  ),
}))
vi.mock('./BackupScheduleForm', () => ({ BackupScheduleForm: () => null }))
vi.mock('./backups/BackupScheduleSuggestion', () => ({
  BackupScheduleSuggestion: () => null,
}))
vi.mock('./backups/RestoreTestRow', () => ({ RestoreTestRow: () => null }))
vi.mock('./backups/DrillScheduleRow', () => ({ DrillScheduleRow: () => null }))
vi.mock('./RestoreHistoryTable', () => ({ RestoreHistoryTable: () => null }))
vi.mock('./CloneRestoreHistoryTable', () => ({
  CloneRestoreHistoryTable: () => null,
}))
vi.mock('./RestoreBackupDialog', () => ({ RestoreBackupDialog: () => null }))
vi.mock('./CloneRestoreDialog', () => ({ CloneRestoreDialog: () => null }))
vi.mock('./DeleteBackupDialog', () => ({ DeleteBackupDialog: () => null }))
vi.mock('./PinBackupButton', () => ({ PinBackupButton: () => null }))
vi.mock('./BackupVerificationBadge', () => ({
  BackupVerificationBadge: () => null,
}))

const json = (body: unknown) =>
  new Response(JSON.stringify(body), { status: 200 })

const database = (name: string) =>
  ({ name, engine: 'postgres' }) as DatabaseResource

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('BackupsSection table restore', () => {
  it('closes the dialog when the database changes', async () => {
    const user = userEvent.setup()
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.includes('/backups')
            ? json([
                {
                  id: 'b1',
                  resource_kind: 'database',
                  target_id: 't1',
                  status: 'succeeded',
                  started_at: '2026-09-01T10:00:00Z',
                },
              ])
            : json([{ id: 't1', name: 'bucket' }]),
        ),
      ),
    )
    const client = createTestQueryClient()
    const view = render(<BackupsSection database={database('shop')} />, {
      wrapper: ({ children }: { children: ReactNode }) => (
        <AllI18n>
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        </AllI18n>
      ),
    })
    const buttons = await screen.findAllByRole('button', {
      name: 'Restore from a backup',
    })
    await user.click(buttons[0] as HTMLElement)
    expect(
      await screen.findByText('restore dialog for shop'),
    ).toBeInTheDocument()

    view.rerender(<BackupsSection database={database('blog')} />)

    expect(screen.queryByText(/restore dialog for/)).toBeNull()
  })
})
