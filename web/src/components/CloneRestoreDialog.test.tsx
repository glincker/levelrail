import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { BackupHistoryRecord } from '../types/backupHistory'
import { CloneRestoreDialog } from './CloneRestoreDialog'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))

afterEach(() => {
  vi.unstubAllGlobals()
})

it('suggests a staging name that is not taken', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          url.startsWith('/api/v1/databases')
            ? JSON.stringify([{ name: 'main-staging', status: 'ready' }])
            : '[]',
        ),
      ),
    ),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <CloneRestoreDialog
        databaseName="main"
        backup={{ id: 'bkh_1' } as BackupHistoryRecord}
      />
    </QueryClientProvider>,
    { wrapper: AllI18n },
  )
  fireEvent.click(screen.getByRole('button', { name: 'Restore as new' }))
  await waitFor(() => {
    expect(
      screen.getByLabelText<HTMLInputElement>('New database name').value,
    ).toBe('main-staging-2')
  })
})
