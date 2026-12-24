import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import type * as Lib from '../../lib/databaseSwitch'
import type { SwitchPlan } from '../../lib/databaseSwitch'
import { DatabaseSwitchDialog } from './DatabaseSwitchDialog'

const lib = vi.hoisted(() => ({
  plan: vi.fn(),
  run: vi.fn(),
  unrestarted: vi.fn(),
  blocker:
    vi.fn<
      (opts: {
        disabled: boolean
        shouldBlockFn: (args: { next: { pathname: string } }) => boolean
      }) => void
    >(),
}))

vi.mock('../../lib/databaseSwitch', async (original) => ({
  ...(await original<typeof Lib>()),
  planDatabaseSwitch: lib.plan,
  runDatabaseSwitch: lib.run,
  findUnrestarted: lib.unrestarted,
}))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
  useBlocker: lib.blocker,
}))

const end = (name: string) => ({
  name,
  instanceId: `${name}-1`,
  engine: 'postgres',
  version: '16',
  nodeId: '',
})

const plan: SwitchPlan = {
  from: end('old'),
  to: end('new'),
  apps: [
    {
      app: 'web',
      links: [{ envVar: 'DATABASE_URL', field: 'url', kind: 'connection' }],
    },
    { app: 'jobs', links: [], blocked: { code: 'stopped' } },
  ],
  warnings: [],
  id: 'p1',
}

async function confirmMove(to: string) {
  await userEvent.type(
    await screen.findByLabelText(`Type ${to} to confirm`),
    to,
  )
  await userEvent.click(screen.getByRole('button', { name: 'Move apps' }))
}

function open() {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <DatabaseSwitchDialog from="old" to="new" onClose={vi.fn()} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  lib.plan.mockReset().mockResolvedValue(plan)
  lib.run.mockReset().mockResolvedValue({
    apps: [],
    moved: [{ app: 'web', envVar: 'DATABASE_URL' }],
  })
  lib.unrestarted.mockReset().mockResolvedValue([])
  lib.blocker.mockReset()
})

describe('DatabaseSwitchDialog', () => {
  it('needs the target name, then offers to go back the moved links', async () => {
    open()
    expect(await screen.findByText('DATABASE_URL (url)')).toBeInTheDocument()
    expect(
      screen.getByText('Not moved: it is stopped, start it first'),
    ).toBeInTheDocument()
    const confirm = screen.getByRole('button', { name: 'Move apps' })
    expect(confirm).toBeDisabled()
    await userEvent.type(screen.getByLabelText('Type new to confirm'), 'new')
    await userEvent.click(confirm)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Go back' }),
    )
    expect(lib.plan).toHaveBeenLastCalledWith('new', 'old', [
      { app: 'web', envVar: 'DATABASE_URL' },
    ])
  })

  it('blocks leaving during a run and starts no further app once unmounted', async () => {
    lib.run.mockReturnValue(new Promise(() => undefined))
    const { unmount } = open()
    await screen.findByText('DATABASE_URL (url)')
    expect(lib.blocker.mock.lastCall?.[0].disabled).toBe(true)
    await confirmMove('new')
    await waitFor(() => {
      expect(lib.blocker.mock.lastCall?.[0].disabled).toBe(false)
    })
    const blocks = (pathname: string) =>
      lib.blocker.mock.lastCall?.[0].shouldBlockFn({ next: { pathname } })
    expect(blocks('/apps')).toBe(true)
    // An ended session must still reach sign in.
    expect(blocks('/login')).toBe(false)
    const shouldStop = lib.run.mock.lastCall?.[3] as () => boolean
    expect(shouldStop()).toBe(false)
    unmount()
    expect(shouldStop()).toBe(true)
  })

  it('offers the links that are left when a go back stops partway', async () => {
    const api = { app: 'api', envVar: 'DATABASE_URL' }
    const web = { app: 'web', envVar: 'DATABASE_URL' }
    lib.run
      .mockResolvedValueOnce({ apps: [], moved: [api, web] })
      .mockResolvedValueOnce({
        apps: [
          { app: 'api', state: 'moved' },
          { app: 'web', state: 'failed', undo: 'restored' },
        ],
        moved: [api],
      })
    open()
    await confirmMove('new')
    await userEvent.click(
      await screen.findByRole('button', { name: 'Go back' }),
    )
    await confirmMove('old')
    const retry = { name: 'Try the remaining links again' }
    const left = await screen.findByRole('button', retry)
    expect(screen.queryByRole('button', { name: 'Go back' })).toBeNull()

    // A refused plan must not lose the list either.
    lib.plan.mockRejectedValueOnce(new Error('web has a pending change'))
    await userEvent.click(left)
    expect(lib.plan).toHaveBeenLastCalledWith('new', 'old', [web])
    await screen.findByText('web has a pending change')
    const plans = lib.plan.mock.calls.length
    await userEvent.click(screen.getByRole('button', retry))
    await waitFor(() => {
      expect(lib.plan).toHaveBeenCalledTimes(plans + 1)
    })
    expect(lib.plan).toHaveBeenLastCalledWith('new', 'old', [web])
  })

  it('shows apps left without a restart', async () => {
    lib.unrestarted.mockResolvedValue(['web-left'])
    open()
    expect(await screen.findByText('web-left')).toBeInTheDocument()
  })

  it('shows why the plan was refused', async () => {
    const { DatabaseSwitchError } = await import('../../lib/databaseSwitch')
    lib.plan.mockRejectedValue(
      new DatabaseSwitchError('targetStopped', { to: 'new' }),
    )
    open()
    expect(
      await screen.findByText('new is stopped. Start it first.'),
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Move apps' }),
    ).not.toBeInTheDocument()
  })
})
