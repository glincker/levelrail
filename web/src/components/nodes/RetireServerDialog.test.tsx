import type { ReactNode } from 'react'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { NodesI18n } from '../../test/nodesI18n'
import type { NodeRetireCheck } from '../../types/nodeMoves'
import RetireServerDialog from './RetireServerDialog'

const router = vi.hoisted(() => ({
  navigate: vi.fn<(to: { to: string }) => void>(),
  blocker:
    vi.fn<
      (opts: {
        disabled: boolean
        shouldBlockFn: (args: { next: { pathname: string } }) => boolean
      }) => void
    >(),
}))
vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => router.navigate,
  useBlocker: router.blocker,
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const cloud = {
  provision_id: 'np_1',
  provider: 'hetzner',
  region: 'fsn1',
  name: 'edge-1',
  server_id: 'srv-9',
  ip_address: '203.0.113.7',
}

const clean: NodeRetireCheck = {
  cloud_server: cloud,
  replicas: [],
  containers: [],
  volumes: [],
}

interface Fake {
  check?: NodeRetireCheck | null
  drain?: { status: string; blocked: unknown[]; progress?: unknown }
  destroy?: { code: number; body: unknown }
  /** Rows of the provision list. */
  rows?: unknown[]
  /** Holds the answer of the write that starts with `on`. */
  hold?: { on: string; until: Promise<void> }
}

function json(status: number, body: unknown): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function setup(fake: Fake = {}) {
  const writes: string[] = []
  let schedulable = true
  let exists = true
  const check = fake.check === undefined ? clean : fake.check
  const answer = (method: string, url: string): Promise<Response> => {
    if (url.includes('/drain-plan')) {
      return Promise.resolve(
        json(200, {
          node_id: 'nd_1',
          items: [],
          moves: 0,
          stays: 0,
          ...(check ? { retire: check } : {}),
        }),
      )
    }
    if (method === 'POST') {
      schedulable = false
      return Promise.resolve(
        json(202, {
          id: 'dr_1',
          node_id: 'nd_1',
          moves: [],
          blocked: [],
          status: 'succeeded',
          ...fake.drain,
        }),
      )
    }
    if (url.startsWith('/api/v1/node-provisions/')) {
      const res =
        url.includes('retire_node') && fake.destroy
          ? fake.destroy
          : { code: 200, body: { status: 'destroyed' } }
      if (res.code === 200) exists = false
      return Promise.resolve(json(res.code, res.body))
    }
    if (method === 'DELETE') {
      exists = false
      return Promise.resolve(json(204, null))
    }
    if (url === '/api/v1/nodes/nd_1') {
      return Promise.resolve(
        exists
          ? json(200, {
              id: 'nd_1',
              name: 'edge-1',
              schedulable,
              is_local: false,
            })
          : json(404, { error: 'node not found' }),
      )
    }
    return Promise.resolve(json(200, fake.rows ?? []))
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      const call = `${method} ${url}`
      if (method !== 'GET') writes.push(call)
      if (fake.hold && call.startsWith(fake.hold.on)) await fake.hold.until
      return answer(method, url)
    }),
  )
  const onClose = vi.fn()
  const { unmount } = render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <NodesI18n>
        <RetireServerDialog nodeId="nd_1" onClose={onClose} />
      </NodesI18n>
    </QueryClientProvider>,
  )
  return { writes, onClose, unmount }
}

function gate() {
  let open: () => void = () => undefined
  const until = new Promise<void>((resolve) => {
    open = resolve
  })
  return { until, open: () => open() }
}

async function confirm(name = 'Retire server') {
  const user = userEvent.setup()
  await user.type(await screen.findByRole('textbox'), 'edge-1')
  await user.click(screen.getByRole('button', { name }))
}

const DESTROY =
  'DELETE /api/v1/node-provisions/np_1?retire_node=nd_1&server_id=srv-9'

const DRAIN = 'POST /api/v1/nodes/nd_1/drain'
const PLAIN_DESTROY = 'DELETE /api/v1/node-provisions/np_1'

afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
  router.navigate.mockReset()
  router.blocker.mockReset()
  vi.unstubAllGlobals()
})

describe('RetireServerDialog', () => {
  it('drains, destroys without force and confirms the node is gone', async () => {
    const { writes, onClose } = setup()
    await confirm()
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled()
    })
    expect(writes).toEqual(['POST /api/v1/nodes/nd_1/drain', DESTROY])
  })

  it('stops when the drain ends partial', async () => {
    const { writes } = setup({
      drain: {
        status: 'partial',
        blocked: [{ kind: 'app', name: 'web', reason: 'no room' }],
      },
    })
    await confirm()
    expect(await screen.findByText(/was not destroyed/)).toBeTruthy()
    expect(writes).toEqual(['POST /api/v1/nodes/nd_1/drain'])
  })

  it.each<[string, NodeRetireCheck, RegExp]>([
    [
      'leftover volumes',
      {
        ...clean,
        volumes: [{ name: 'db-main', moved_from: 'database/main' }],
      },
      /db-main is the old copy/,
    ],
    [
      'an offline agent',
      { ...clean, unverified: 'its agent did not answer' },
      /could not be checked/,
    ],
    [
      'an unmatched cloud server',
      { replicas: [], containers: [], volumes: [], cloud_problem: 'no match' },
      /no match/,
    ],
  ])('offers no confirm with %s', async (_label, check, text) => {
    const { writes } = setup({ check })
    expect((await screen.findAllByText(text)).length).toBeGreaterThan(0)
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(
      screen.getByRole<HTMLButtonElement>('button', { name: 'Retire server' })
        .disabled,
    ).toBe(true)
    expect(writes).toEqual([])
  })

  it.each([
    [409, { error: 'nothing was destroyed: not confirmed' }, /not confirmed/],
    [202, { status: 'destroying' }, /still being removed/],
    [201, {}, /not confirmed/],
  ])('never claims gone on a %i answer', async (code, body, text) => {
    // The 201 row stands for a success answer with no status, which is unclear.
    const { writes, onClose } = setup({ destroy: { code, body } })
    await confirm()
    expect(await screen.findByText(text)).toBeTruthy()
    expect(writes).toEqual(['POST /api/v1/nodes/nd_1/drain', DESTROY])
    expect(onClose).not.toHaveBeenCalled()
  })

  it('does not offer retire on a server that cannot check it', async () => {
    const { writes } = setup({ check: null })
    expect(await screen.findByText(/Upgrade it/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Retire server' })).toBeNull()
    expect(writes).toEqual([])
  })

  it('only removes the record when the server is already gone', async () => {
    const { writes, onClose } = setup({
      check: { ...clean, cloud_server: { ...cloud, gone: true } },
    })
    await confirm('Remove node')
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled()
    })
    expect(writes).toEqual([
      'POST /api/v1/nodes/nd_1/drain',
      'DELETE /api/v1/nodes/nd_1',
    ])
  })

  it('blocks leaving while it runs, except to sign in, and frees it at the end', async () => {
    const held = gate()
    const { writes, onClose } = setup({ hold: { on: DESTROY, ...held } })
    const blocks = (pathname: string) =>
      router.blocker.mock.lastCall?.[0].shouldBlockFn({ next: { pathname } })
    let blockedAtEnd: boolean | undefined
    router.navigate.mockImplementation(({ to }) => {
      blockedAtEnd = blocks(to)
    })
    await screen.findByRole('textbox')
    expect(router.blocker.mock.lastCall?.[0].disabled).toBe(true)
    await confirm()
    await waitFor(() => {
      expect(writes).toContain(DESTROY)
    })

    expect(router.blocker.mock.lastCall?.[0].disabled).toBe(false)
    expect(blocks('/apps')).toBe(true)
    expect(blocks('/login')).toBe(false)
    const unload = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(unload)
    expect(unload.defaultPrevented).toBe(true)
    for (const button of screen.getAllByRole('button', { name: /^Close/ })) {
      fireEvent.click(button)
    }
    await userEvent.setup().keyboard('{Escape}')
    expect(onClose).not.toHaveBeenCalled()

    held.open()
    await waitFor(() => {
      expect(router.navigate).toHaveBeenCalledWith({ to: '/nodes' })
    })
    expect(onClose).toHaveBeenCalled()
    expect(blockedAtEnd).toBe(false)
  })

  it('reports in a toast that nothing was destroyed when unmounted during the drain', async () => {
    const add = vi.spyOn(toast, 'add')
    const held = gate()
    const { writes, unmount } = setup({ hold: { on: DRAIN, ...held } })
    await confirm()
    await waitFor(() => {
      expect(writes).toEqual([DRAIN])
    })
    unmount()
    held.open()
    await waitFor(() => {
      expect(add).toHaveBeenCalledTimes(1)
    })
    expect(add.mock.lastCall?.[0]).toMatchObject({ type: 'warning' })
    expect(add.mock.lastCall?.[0].description).toMatch(
      /closed for new apps and nothing was destroyed/,
    )
    expect(writes).toEqual([DRAIN])
  })

  it.each([
    [202, { status: 'destroying' }, /still being removed/],
    [502, { error: 'provider down' }, /not confirmed.*provider down/],
  ])(
    'reports a %i in a toast when unmounted during the delete',
    async (code, body, text) => {
      const add = vi.spyOn(toast, 'add')
      const held = gate()
      const { writes, unmount } = setup({
        destroy: { code, body },
        hold: { on: DESTROY, ...held },
      })
      await confirm()
      await waitFor(() => {
        expect(writes).toContain(DESTROY)
      })
      unmount()
      held.open()
      await waitFor(() => {
        expect(add).toHaveBeenCalledTimes(1)
      })
      expect(add.mock.lastCall?.[0]).toMatchObject({ type: 'warning' })
      expect(add.mock.lastCall?.[0].description).toMatch(text)
      expect(writes).toEqual([DRAIN, DESTROY])
    },
  )

  it('gives up on a delete that never answers and can be closed again', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    const { writes, onClose } = setup({
      hold: { on: DESTROY, until: new Promise(() => undefined) },
    })
    await confirm()
    await waitFor(() => {
      expect(writes).toContain(DESTROY)
    })
    await act(() => vi.advanceTimersByTimeAsync(180_000))
    expect(await screen.findByText(/not confirmed/)).toBeTruthy()
    fireEvent.click(screen.getByText('Close', { selector: 'button' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('stops waiting for a stalled drain', async () => {
    const { writes } = setup({
      drain: {
        status: 'running',
        blocked: [],
        progress: { state: 'stalled', total: 0 },
      },
    })
    await confirm()
    expect(await screen.findByText(/did not finish in time/)).toBeTruthy()
    expect(writes).toEqual([DRAIN])
  })

  it('finishes a pending removal with the plain destroy', async () => {
    const { writes, onClose } = setup({
      destroy: { code: 202, body: { status: 'destroying' } },
    })
    await confirm()
    fireEvent.click(await screen.findByRole('button', { name: 'Check again' }))
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled()
    })
    expect(writes).toEqual([DRAIN, DESTROY, PLAIN_DESTROY])
    expect(router.navigate).toHaveBeenCalledWith({ to: '/nodes' })
  })

  it('offers only the plain destroy on a row that is already destroying', async () => {
    const { writes, onClose } = setup({
      rows: [
        { id: 'np_1', node_id: 'nd_1', name: 'edge-1', status: 'destroying' },
      ],
    })
    const again = await screen.findByRole('button', { name: 'Check again' })
    await screen.findByText('Cloud server that is deleted')
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Retire server' })).toBeNull()
    fireEvent.click(again)
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled()
    })
    expect(writes).toEqual([PLAIN_DESTROY])
  })
})
