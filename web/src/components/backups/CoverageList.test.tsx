import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { CoverageRow, CoverageState } from '../../types/backupCoverage'
import { CoverageList } from './CoverageList'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('./CoverageRowActions', () => ({
  CoverageRowActions: () => null,
  ProtectButton: () => null,
  DatabaseBackupNow: () => null,
  VolumeBackupNow: () => null,
  ProveRestoreButton: () => null,
}))
vi.mock('./drillRefusal', () => ({
  useDrillRefusedTargetIds: () => new Set<string>(),
}))

const row = (name: string, state: CoverageState): CoverageRow => ({
  kind: 'database',
  name,
  state,
  primary_action: 'restore',
  total_bytes: 1,
  backup_count: 1,
  encrypted: false,
})

function renderList(rows: CoverageRow[]) {
  renderWithQueryI18n(
    <CoverageList rows={rows} targets={[]} onNeedTarget={() => {}} />,
  )
}

describe('CoverageList filters', () => {
  it('filters by protection state and by name', async () => {
    renderList([row('orders', 'verified'), row('users', 'unprotected')])
    await userEvent.click(
      screen.getByRole('button', { name: 'Not protected (1)' }),
    )
    expect(screen.queryByText('orders')).not.toBeInTheDocument()
    expect(screen.getByText('users')).toBeInTheDocument()

    await userEvent.type(screen.getByRole('searchbox'), 'ord')
    expect(screen.queryByText('users')).not.toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent(
      'Nothing matches this filter.',
    )

    await userEvent.click(screen.getByRole('button', { name: 'All (2)' }))
    expect(screen.getByText('orders')).toBeInTheDocument()
  })

  it('says so when nothing is unprotected', async () => {
    renderList([row('orders', 'verified'), row('users', 'verified')])
    await userEvent.click(
      screen.getByRole('button', { name: 'Not protected (0)' }),
    )
    expect(screen.getByRole('status')).toHaveTextContent(
      'Everything is protected.',
    )
  })
})
