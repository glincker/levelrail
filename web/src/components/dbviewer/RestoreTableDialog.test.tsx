import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RestoreTableDialog } from './RestoreTableDialog'

const access = vi.hoisted(() => ({ root: true }))
vi.mock('../../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root: access.root, failed: false }),
}))

const plan = {
  database_name: 'shop',
  backup_id: 'b1',
  backup_taken_at: '2026-09-01T10:00:00Z',
  schema: 'public',
  table: 'orders',
  new_table: 'orders_restored_20260901',
  table_exists: false,
  scratch_bytes: 1024,
  not_copied: ['grants'],
  plan_hash: 'h1',
}
const run = {
  ...plan,
  id: 'tbr_1',
  status: 'succeeded',
  rows: 7,
  started_at: '2026-09-01T11:00:00Z',
}
const backup = {
  id: 'b1',
  resource_kind: 'database',
  target_id: 't1',
  status: 'succeeded',
  started_at: '2026-09-01T10:00:00Z',
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

async function mount({
  start = () => json({ ...run, status: 'running' }, 202),
  listed = [run] as unknown[],
  backups = [backup] as unknown[],
} = {}) {
  let started = false
  const posts: Record<string, unknown>[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/restore-table')) {
        const body = JSON.parse(init?.body as string) as Record<string, unknown>
        posts.push(body)
        if (body.dry_run) return Promise.resolve(json(plan))
        const res = start()
        started = res.ok
        return Promise.resolve(res)
      }
      if (url.endsWith('/table-restores')) {
        return Promise.resolve(json(started ? listed : []))
      }
      if (url.endsWith('/backups')) return Promise.resolve(json(backups))
      return Promise.resolve(json({ error: 'no list' }, 403))
    }),
  )
  const root = createRootRoute()
  const login = createRoute({
    getParentRoute: () => root,
    path: '/login',
    component: () => <p>sign in page</p>,
  })
  const index = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => (
      <RestoreTableDialog
        databaseName="shop"
        onOpenTable={() => undefined}
        onClose={() => undefined}
      />
    ),
  })
  const router = createRouter({
    routeTree: root.addChildren([index, login]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  await router.load()
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </AllI18n>,
  )
  return { posts, router }
}

async function confirmAndStart(user: ReturnType<typeof userEvent.setup>) {
  await user.type(await screen.findByLabelText('Table'), 'orders')
  await user.click(screen.getByRole('button', { name: 'Show plan' }))
  const start = await screen.findByRole('button', {
    name: 'Restore into new table',
  })
  expect(start).toBeDisabled()
  await user.type(screen.getByLabelText(/to confirm/), 'shop')
  await user.click(start)
}

afterEach(() => {
  access.root = true
  vi.unstubAllGlobals()
})

describe('RestoreTableDialog', () => {
  it('restores a dropped table typed by hand from the newest backup', async () => {
    const user = userEvent.setup()
    const { posts } = await mount()
    await confirmAndStart(user)

    expect(await screen.findByText(/Rows copied: 7/)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Open the new table' }),
    ).toBeInTheDocument()
    expect(posts[0]).toMatchObject({ dry_run: true, backup_id: 'b1' })
    expect(posts.at(-1)).toMatchObject({ plan_hash: 'h1', confirm: 'shop' })
  })

  it('loads a changed plan again and waits for a new confirmation', async () => {
    const user = userEvent.setup()
    const { posts } = await mount({
      start: () =>
        json({ error: 'the plan changed', code: 'plan_changed' }, 409),
    })
    await confirmAndStart(user)

    expect(await screen.findByText('the plan changed')).toBeInTheDocument()
    expect(
      await screen.findByRole('button', { name: 'Restore into new table' }),
    ).toBeDisabled()
    expect(posts.map((p) => p.dry_run === true)).toEqual([true, false, true])
  })

  it('reports neither success nor failure when the run disappears', async () => {
    const user = userEvent.setup()
    await mount({ listed: [] })
    await confirmAndStart(user)

    expect(
      await screen.findByText(/no longer lists this run/),
    ).toBeInTheDocument()
    expect(screen.queryByText(/Rows copied/)).toBeNull()
    expect(
      screen.queryByRole('button', { name: 'Open the new table' }),
    ).toBeNull()
  })

  it('explains the missing root access', async () => {
    access.root = false
    await mount()

    expect(await screen.findByText(/needs a root account/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Show plan' })).toBeNull()
  })

  it('lets the sign in redirect through while a restore runs', async () => {
    const user = userEvent.setup()
    const { router } = await mount({
      listed: [{ ...run, status: 'running' }],
    })
    await confirmAndStart(user)
    await screen.findByRole('progressbar')

    router.history.push('/login')

    expect(await screen.findByText('sign in page')).toBeInTheDocument()
  })

  it('keeps showing a running restore when root access is lost', async () => {
    const user = userEvent.setup()
    await mount({
      listed: [{ ...run, status: 'running' }],
      start: () => {
        access.root = false
        return json({ ...run, status: 'running' }, 202)
      },
    })
    await confirmAndStart(user)

    expect(await screen.findByRole('progressbar')).toBeInTheDocument()
    expect(screen.queryByText(/needs a root account/)).toBeNull()
  })

  it('does not claim there is no backup when only the latest 50 were read', async () => {
    await mount({
      backups: Array.from({ length: 50 }, (_, i) => ({
        ...backup,
        id: `f${i}`,
        status: 'failed',
      })),
    })

    expect(
      await screen.findByText(/None of the latest 50 backups succeeded/),
    ).toBeInTheDocument()
  })

  it('cannot plan without a succeeded backup', async () => {
    await mount({ backups: [] })

    expect(
      await screen.findByText(/No succeeded backup yet/),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Show plan' })).toBeDisabled()
  })
})
