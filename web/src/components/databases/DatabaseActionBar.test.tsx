import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '@/test/testQueryClient'
import { describe, expect, it, vi } from 'vitest'
import { DatabasesI18n } from '../../test/databasesI18n'
import type { DatabaseResource } from '../../types/databaseDetail'
import { DatabaseActionBar } from './DatabaseActionBar'

const backupMutate = vi.fn()
const deleteMutate = vi.fn()
const stopMutate = vi.fn()
const restartMutate = vi.fn()

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => vi.fn(),
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})
vi.mock('../../queries/backupHistory', () => ({
  useTriggerBackup: () => ({ mutate: backupMutate, isPending: false }),
}))
vi.mock('../../queries/databases', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../queries/databases')>()),
  useStartDatabase: () => ({ mutate: vi.fn(), mutateAsync: vi.fn() }),
  useStopDatabase: () => ({ mutate: stopMutate, mutateAsync: vi.fn() }),
  useRestartDatabase: () => ({ mutate: restartMutate, isPending: false }),
  useDeleteDatabase: () => ({
    mutate: deleteMutate,
    reset: vi.fn(),
    isPending: false,
    isError: false,
    error: null,
  }),
}))

vi.mock('../../queries/databaseLinks', () => ({
  useDatabaseLinks: () => ({
    data: [{ app: 'shop-web', env_var: 'DATABASE_URL', field: 'url' }],
    isPending: false,
    isError: false,
  }),
}))

const base = {
  name: 'orders-db',
  engine: 'postgres',
  version: '16',
  backup_target_id: 'tgt-1',
} as DatabaseResource

function renderBar(db: DatabaseResource) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <DatabasesI18n>
        <DatabaseActionBar database={db} />
      </DatabasesI18n>
    </QueryClientProvider>,
  )
}

describe('DatabaseActionBar', () => {
  it('leads with Back up now and keeps Delete out of the header', async () => {
    renderBar(base)
    await userEvent.click(screen.getByRole('button', { name: 'Back up now' }))
    expect(backupMutate).toHaveBeenCalledWith('tgt-1', expect.anything())
    expect(screen.queryByRole('button', { name: /delete/i })).toBeNull()
  })

  it('offers backup setup when no target is configured', () => {
    renderBar({ ...base, backup_target_id: undefined })
    expect(
      screen.getByRole('button', { name: 'Set up backups' }),
    ).toBeInTheDocument()
  })

  it('leads with Start when the database is stopped', () => {
    renderBar({ ...base, suspended: true })
    expect(screen.getByRole('button', { name: 'Start' })).toBeInTheDocument()
  })

  it('asks before stopping and names the linked apps', async () => {
    renderBar(base)
    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    await userEvent.click(await screen.findByText('Stop'))
    expect(stopMutate).not.toHaveBeenCalled()
    expect(await screen.findByText(/shop-web/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Stop database' }))
    expect(stopMutate).toHaveBeenCalledWith('orders-db', expect.anything())
  })

  it('asks before restarting and names the linked apps', async () => {
    renderBar(base)
    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    await userEvent.click(await screen.findByText('Restart'))
    expect(restartMutate).not.toHaveBeenCalled()
    expect(await screen.findByText(/shop-web/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Restart' }))
    expect(restartMutate).toHaveBeenCalledWith('orders-db', expect.anything())
  })

  it('names the linked apps in the delete dialog', async () => {
    renderBar(base)
    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    await userEvent.click(await screen.findByText('Delete...'))
    expect(await screen.findByText(/shop-web/)).toBeInTheDocument()
  })

  it('requires typing the name before deleting, without window.confirm', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm')
    renderBar(base)
    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    await userEvent.click(await screen.findByText('Delete...'))
    const confirm = await screen.findByRole('button', {
      name: 'Delete database',
    })
    expect(confirm).toBeDisabled()
    await userEvent.type(screen.getByLabelText(/to confirm/), 'orders-db')
    expect(confirm).toBeEnabled()
    await userEvent.click(confirm)
    expect(deleteMutate).toHaveBeenCalledWith(
      { name: 'orders-db', force: false, deleteData: false },
      expect.anything(),
    )
    expect(confirmSpy).not.toHaveBeenCalled()
  })
})
