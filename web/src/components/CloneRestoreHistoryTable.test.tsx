import { QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { cloneRestoreListQueryOptions } from '../queries/cloneRestore'
import { CloneRestoreHistoryTable } from './CloneRestoreHistoryTable'

const unmounted = vi.hoisted(() => vi.fn())

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('./databases/DatabaseSwitchDialog', async () => {
  const { useEffect } = await import('react')
  return {
    DatabaseSwitchDialog: () => {
      useEffect(() => unmounted, [])
      return <p>switch dialog</p>
    },
  }
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('keeps the move dialog mounted when a refetch fails or comes back empty', async () => {
  const restores = {
    status: 200,
    body: [
      {
        id: 'r1',
        source_database_name: 'old',
        new_database_name: 'new',
        backup_history_id: 'b1',
        status: 'succeeded',
        started_at: '2026-01-01T00:00:00Z',
      },
    ] as unknown,
  }
  vi.stubGlobal('fetch', (url: string) =>
    Promise.resolve(
      url.endsWith('/clone-restores')
        ? new Response(JSON.stringify(restores.body), {
            status: restores.status,
          })
        : new Response('[]'),
    ),
  )
  const client = createTestQueryClient()
  const { queryKey } = cloneRestoreListQueryOptions('old')
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <CloneRestoreHistoryTable databaseName="old" />
      </QueryClientProvider>
    </AllI18n>,
  )
  const buttons = await screen.findAllByRole('button', {
    name: 'Move apps here',
  })
  await userEvent.click(buttons[0]!)
  await screen.findByText('switch dialog')

  restores.status = 500
  restores.body = { error: 'store is busy' }
  await act(() => client.refetchQueries({ queryKey }))
  expect(await screen.findByText('store is busy')).toBeInTheDocument()
  expect(screen.getByText('switch dialog')).toBeInTheDocument()

  restores.status = 200
  restores.body = []
  await act(() => client.refetchQueries({ queryKey }))
  await waitFor(() => expect(screen.queryByText('store is busy')).toBeNull())
  expect(screen.getByText('switch dialog')).toBeInTheDocument()
  expect(unmounted).not.toHaveBeenCalled()
})
