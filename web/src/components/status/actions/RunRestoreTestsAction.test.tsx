import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { RunRestoreTestsAction } from './RunRestoreTestsAction'

const mocks = vi.hoisted(() => ({ mutate: vi.fn(), can: true }))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: { names?: string }) =>
      o?.names ? `${key} ${o.names}` : key,
  }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => mocks.can }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/backupCoverage', () => ({
  useBackupCoverage: () => ({ data: { resources: [] }, error: null }),
}))
vi.mock('@/queries/backupProtection', () => ({
  useBackupDrills: () => ({
    data: [{ backup_id: 'b2', status: 'running' }],
    error: null,
  }),
}))
vi.mock('@/queries/restoreDrillBatch', () => ({
  useStartBackupDrills: () => ({ mutate: mocks.mutate, isPending: false }),
}))
vi.mock('@/components/backups/drillRefusal', () => ({
  useDrillRefusedTargetIds: () => new Set<string>(),
}))
vi.mock('@/components/backups/proofTiles', () => ({
  proofTiles: () => [
    { label: 'a', state: 'never', backupId: 'b1' },
    { label: 'b', state: 'stale', backupId: 'b2' },
    { label: 'c', state: 'off_server', backupId: 'b3' },
    { label: 'd', state: 'fresh', backupId: 'b4' },
  ],
}))

describe('RunRestoreTestsAction', () => {
  it('starts only idle unproven backups and names skipped ones', async () => {
    mocks.can = true
    render(<RunRestoreTestsAction />)
    await userEvent.click(screen.getByRole('button'))
    expect(mocks.mutate.mock.calls[0]?.[0]).toEqual(['b1'])
    expect(screen.getByText('restoreTests.skipped c')).toBeInTheDocument()
  })

  it('is hidden without the ability', () => {
    mocks.can = false
    render(<RunRestoreTestsAction />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})
