import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ExplorerStatusStrip } from './ExplorerStatusStrip'

const mutate = vi.fn()

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../../queries/databases', () => ({
  useDatabase: () => ({ data: { engine: 'postgres', suspended: true } }),
  useDatabaseStatus: () => ({ data: [], refetch: vi.fn() }),
  useStartDatabase: () => ({ mutate, isPending: false }),
}))
vi.mock('../../queries/databaseViewer', () => ({
  useExplorerCapabilities: () => ({ isError: false, refetch: vi.fn() }),
  useStatementAudit: () => ({ isError: false }),
}))
vi.mock('./StatementActivityDrawer', () => ({
  StatementActivityDrawer: () => null,
}))
vi.mock('./WriteUnlockDialog', () => ({ WriteUnlockDialog: () => null }))

describe('ExplorerStatusStrip', () => {
  afterEach(cleanup)

  it('starts a stopped database from the strip', async () => {
    render(<ExplorerStatusStrip databaseName="main" />)
    await userEvent.click(screen.getByRole('button', { name: 'start' }))
    expect(mutate).toHaveBeenCalledWith('main')
  })
})
