import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { QuickDatabaseDialog } from './QuickDatabaseDialog'
import type { AppDetail } from '../types/appDetail'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('react-i18next', () => ({
  Trans: () => null,
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('../queries/databases', () => ({
  databaseStatusQueryOptions: () => ({
    queryKey: ['status'],
    queryFn: () => [],
  }),
  useCreateDatabase: () => ({ isPending: true, error: null, mutate: vi.fn() }),
}))
vi.mock('../queries/apps', () => ({
  useSetAppDatabase: () => ({ isPending: false, error: null }),
}))
vi.mock('../queries/appConnections', () => ({
  useCreateAppConnection: () => ({ isPending: false, error: null }),
}))
vi.mock('../queries/databaseEngines', () => ({
  useDatabaseEnginesOptional: () => ({ data: [] }),
}))
vi.mock('../hooks/useDatabaseNameFree', () => ({
  useDatabaseNameFree: () => true,
}))
vi.mock('../lib/offerRestart', () => ({ restartForServices: vi.fn() }))
vi.mock('./QuickDatabaseFields', () => ({ QuickDatabaseFields: () => null }))

describe('QuickDatabaseDialog', () => {
  it('cannot be closed while the database is being created', async () => {
    const onClose = vi.fn()
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <QuickDatabaseDialog
          app={{ name: 'web' } as AppDetail}
          link="connection"
          onClose={onClose}
        />
      </QueryClientProvider>,
    )
    expect(screen.getByRole('button', { name: 'cancel' })).toBeDisabled()
    await user.keyboard('{Escape}')
    expect(onClose).not.toHaveBeenCalled()
  })
})
