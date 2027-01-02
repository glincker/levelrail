import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { VolumeCloneRestoreHistoryTable } from './VolumeCloneRestoreHistoryTable'

const latest = vi.hoisted(() => ({ status: 'failed' }))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('./RestoreStatusCell', () => ({ RestoreStatusCell: () => null }))
vi.mock('./VolumeCloneRestoreDialog', () => ({
  VolumeCloneRestoreDialog: () => <button type="button">clone-again</button>,
}))
vi.mock('../queries/volumeBackupHistory', () => ({
  useVolumeBackupHistory: () => ({
    data: [{ id: 'bkh_1', status: 'succeeded' }],
  }),
}))
vi.mock('../queries/volumeCloneRestore', () => ({
  useVolumeCloneRestores: () => ({
    data: [
      {
        id: 'vr_1',
        backup_history_id: 'bkh_1',
        status: latest.status,
        new_volume_name: 'copy',
      },
    ],
    isLoading: false,
    error: null,
  }),
}))

describe('VolumeCloneRestoreHistoryTable retry', () => {
  it('offers a retry for a failed latest attempt', () => {
    latest.status = 'failed'
    render(<VolumeCloneRestoreHistoryTable appName="web" volumeName="data" />)
    expect(screen.getAllByText('clone-again').length).toBeGreaterThan(0)
  })

  it('offers none after a success', () => {
    latest.status = 'succeeded'
    render(<VolumeCloneRestoreHistoryTable appName="web" volumeName="data" />)
    expect(screen.queryByText('clone-again')).toBeNull()
  })
})
