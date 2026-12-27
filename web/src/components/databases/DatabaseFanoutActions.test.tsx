import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { DatabasesI18n } from '../../test/databasesI18n'
import type { DatabaseListEntry } from '../../types/databaseDetail'
import { restartDatabase } from '../../queries/databases'
import { DatabaseFanoutActions } from './DatabaseFanoutActions'

const abilities = vi.hoisted(() => ({ granted: [] as string[] }))

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({
    can: (a: string) => abilities.granted.includes(a),
  }),
}))

vi.mock('../../queries/databases', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../queries/databases')>()),
  restartDatabase: vi.fn(),
}))

function db(over: Partial<DatabaseListEntry>): DatabaseListEntry {
  return {
    name: 'db',
    engine: 'postgres',
    version: '16',
    status: { label: 'Healthy', variant: 'success' },
    ...over,
  }
}

function renderActions(databases: DatabaseListEntry[]) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <DatabasesI18n>
        <DatabaseFanoutActions databases={databases} onApplied={vi.fn()} />
      </DatabasesI18n>
    </QueryClientProvider>,
  )
}

describe('DatabaseFanoutActions', () => {
  beforeEach(() => {
    abilities.granted = ['write', 'write:sensitive']
    vi.mocked(restartDatabase).mockReset()
  })

  it('hides actions the user has no ability for', () => {
    abilities.granted = ['write']
    renderActions([db({ name: 'a' })])
    expect(screen.queryByRole('button', { name: 'Restart' })).toBeNull()
    expect(
      screen.getByRole('button', { name: 'Move to project' }),
    ).toBeVisible()
  })

  it('confirms targets, sends one request each and reports failures', async () => {
    vi.mocked(restartDatabase).mockImplementation((name) =>
      name === 'b'
        ? Promise.reject(new Error('boom'))
        : Promise.resolve({ ...db({ name }) }),
    )
    renderActions([
      db({ name: 'a' }),
      db({ name: 'b' }),
      db({ name: 'c', suspended: true }),
    ])
    fireEvent.click(screen.getByRole('button', { name: 'Restart' }))
    expect(restartDatabase).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Restart 2' }))
    await waitFor(() => {
      expect(screen.getByText('boom')).toBeInTheDocument()
    })
    expect(vi.mocked(restartDatabase).mock.calls.map((c) => c[0])).toEqual([
      'a',
      'b',
    ])
    expect(screen.getByText('1 done, 1 failed, 1 skipped.')).toBeInTheDocument()
  })
})
