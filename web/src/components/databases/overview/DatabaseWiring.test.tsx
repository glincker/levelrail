import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '@/lib/apiError'
import type { DatabaseResource } from '../../../types/databaseDetail'
import { DatabaseWiring } from './DatabaseWiring'

const refetch = vi.fn()
let error: Error
vi.mock('../../../queries/databaseLinks', () => ({
  useDatabaseLinks: () => ({ isError: true, error, refetch }),
}))
vi.mock('../../../queries/backupHistory', () => ({
  useBackupHistory: () => ({ data: [] }),
}))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (k: string) => k, i18n: { language: 'en' } }),
}))
vi.mock('@/components/LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))
vi.mock('../../MoveToProjectDialog', () => ({
  MoveToProjectDialog: () => null,
}))

const database = {
  name: 'db',
  engine: 'postgres',
  version: '16',
} as DatabaseResource

describe('DatabaseWiring links load', () => {
  afterEach(cleanup)

  it('shows a retry instead of zero apps', async () => {
    error = new ApiError(500, 'boom')
    render(<DatabaseWiring database={database} conditions={[]} />)
    expect(screen.queryByText('appsCount')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 501])('hides the apps card on %i', (status) => {
    error = new ApiError(status, 'no')
    render(<DatabaseWiring database={database} conditions={[]} />)
    expect(screen.queryByText('appsCount')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'retry' })).toBeNull()
  })
})

describe('DatabaseWiring paused schedule', () => {
  afterEach(cleanup)

  it('says the backups are paused', () => {
    error = new ApiError(403, 'no')
    render(
      <DatabaseWiring
        database={{
          ...database,
          backup_schedule: '0 3 * * *',
          backup_paused: true,
        }}
        conditions={[]}
      />,
    )
    expect(screen.getByText('list.backupsPaused')).toBeInTheDocument()
  })
})
