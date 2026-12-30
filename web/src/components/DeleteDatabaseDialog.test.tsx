import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { DatabasesI18n } from '../test/databasesI18n'
import { DeleteDatabaseDialog } from './DeleteDatabaseDialog'

const m = vi.hoisted(() => ({
  detached: [] as string[],
  restartApp: vi.fn(),
  add: vi.fn<(toast: Record<string, unknown>) => string>(() => 'id'),
}))

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('@/components/ui/toast', () => ({
  toast: { add: m.add, close: vi.fn() },
  toastAction: (children: string, onClick: () => void) => ({
    children,
    onClick,
  }),
}))
vi.mock('../queries/apps', () => ({
  appKeys: { all: ['apps'], detail: (name: string) => ['apps', name] },
  restartApp: m.restartApp,
}))
vi.mock('../queries/databases', () => ({
  databaseKeys: { all: ['databases'] },
  useDeleteDatabase: () => ({
    mutate: (
      _vars: unknown,
      options: { onSuccess: (result: unknown) => void },
    ) => options.onSuccess({ detached: m.detached }),
    reset: vi.fn(),
    isPending: false,
    isError: false,
    error: null,
  }),
}))
vi.mock('./backups/useDeleteBackupGate', () => ({
  useDeleteBackupGate: () => ({ blocked: false, setWaived: vi.fn() }),
}))
vi.mock('./backups/DeleteBackupPanel', () => ({
  DeleteBackupPanel: () => null,
}))
vi.mock('./backups/DeleteDataOption', () => ({
  DeleteDataOption: ({
    onCheckedChange,
  }: {
    onCheckedChange: (next: boolean) => void
  }) => (
    <button type="button" onClick={() => onCheckedChange(true)}>
      delete data
    </button>
  ),
}))
vi.mock('./databases/LinkedAppsConfirm', () => ({
  DeleteLinkedApps: () => null,
}))

interface Action {
  children: string
  onClick: () => void
}

async function deleteDatabase() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <DatabasesI18n>
        <DeleteDatabaseDialog name="orders" open onOpenChange={vi.fn()} />
      </DatabasesI18n>
    </QueryClientProvider>,
  )
  await userEvent.type(screen.getByLabelText(/to confirm/), 'orders')
  await userEvent.click(screen.getByRole('button', { name: 'Delete database' }))
  return m.add.mock.calls[0]?.[0].actionProps as Action | undefined
}

describe('DeleteDatabaseDialog restart offer', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('restarts each detached app once and names the one that fails', async () => {
    m.detached = ['web', 'worker', 'web']
    m.restartApp.mockImplementation((app: string) =>
      app === 'worker'
        ? Promise.reject(new Error('boom'))
        : Promise.resolve({}),
    )
    const action = await deleteDatabase()
    expect(action?.children).toBe('Restart these')
    action?.onClick()
    await waitFor(() =>
      expect(m.add).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Could not restart worker.' }),
      ),
    )
    expect(m.restartApp.mock.calls).toEqual([['web'], ['worker']])
  })

  it('offers nothing when no app was detached', async () => {
    m.detached = []
    expect(await deleteDatabase()).toBeUndefined()
  })
})

describe('DeleteDatabaseDialog description', () => {
  it('stops claiming the volume is kept once the data is deleted too', async () => {
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <DatabasesI18n>
          <DeleteDatabaseDialog name="orders" open onOpenChange={vi.fn()} />
        </DatabasesI18n>
      </QueryClientProvider>,
    )
    expect(screen.getByText(/data volume and backups/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'delete data' }))
    expect(screen.getByText(/destroys its data volume/)).toBeInTheDocument()
    expect(
      screen.queryByText(/data volume and backups/),
    ).not.toBeInTheDocument()
  })
})
