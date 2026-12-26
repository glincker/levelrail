import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { CloneRestoreHistoryTable } from './CloneRestoreHistoryTable'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({ Link: () => null }))
vi.mock('./RestoreStatusCell', () => ({ RestoreStatusCell: () => null }))
vi.mock('./BackupSourceRef', () => ({ BackupSourceRef: () => null }))
vi.mock('./CloneRestoreDialog', () => ({
  CloneRestoreDialog: () => <button type="button">clone-again</button>,
}))
vi.mock('../queries/backupHistory', () => ({
  useBackupHistory: () => ({ data: [{ id: 'bkh_1', status: 'succeeded' }] }),
}))
vi.mock('../queries/cloneRestore', () => ({
  useCloneRestores: () => ({
    data: [
      {
        id: 'cr_1',
        backup_history_id: 'bkh_1',
        status: 'failed',
        new_database_name: 'copy',
      },
    ],
    isLoading: false,
    error: null,
  }),
}))

describe('CloneRestoreHistoryTable retry', () => {
  it('offers to clone the same backup again after a failure', () => {
    render(<CloneRestoreHistoryTable databaseName="pg" />)
    expect(screen.getAllByText('clone-again').length).toBeGreaterThan(0)
  })
})
