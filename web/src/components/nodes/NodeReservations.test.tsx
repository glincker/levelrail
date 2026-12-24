import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NodesI18n } from '../../test/nodesI18n'
import type { NodeReservation } from '../../queries/nodeReservations'
import { NodeAllocationCard } from './NodeAllocationCard'

const GIB = 1024 ** 3
const BASE = '/api/v1/nodes/nd_1/reservations'

const caller = vi.hoisted(() => ({ root: true }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => caller.root }),
}))

const nightly: NodeReservation = {
  node_id: 'nd_1',
  purpose: 'nightly',
  cpu_milli: 500,
  memory_bytes: 2 * GIB,
  updated_by: 'usr_1',
  updated_at: '2026-12-24T10:00:00Z',
}

interface Fake {
  rows?: NodeReservation[] | null
  list?: { code: number; error: string }
  put?: { code: number; error: string }
  unknownSize?: boolean
}

function json(status: number, body: unknown): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function setup(fake: Fake = {}) {
  let rows = fake.rows === undefined ? [nightly] : fake.rows
  const calls: string[] = []
  const bodies: unknown[] = []
  const sum = (k: 'cpu_milli' | 'memory_bytes') =>
    (rows ?? []).reduce((n, r) => n + r[k], 0)
  const list = () => ({
    node_id: 'nd_1',
    reservations: rows,
    cpu_milli_reserved: sum('cpu_milli'),
    memory_bytes_reserved: sum('memory_bytes'),
    max_percent: 50,
  })
  const dimension = (name: string, size: number, requested: number) => ({
    name,
    allocatable: fake.unknownSize ? null : size,
    requested,
    need: 0,
    free: fake.unknownSize ? null : size - requested,
    shortfall: 0,
  })
  const answer = (method: string, url: string, init?: RequestInit) => {
    if (url === '/api/v1/nodes/allocations') {
      return json(200, {
        policy: {
          cpu_overcommit_percent: 100,
          memory_overcommit_percent: 100,
          min_free_disk_percent: 10,
          reject_unknown: false,
        },
        nodes: [
          {
            node_id: 'nd_1',
            name: 'edge-1',
            is_local: false,
            schedulable: true,
            online: true,
            workloads: 1,
            dimensions: [
              dimension('cpu', 4000, 1000 + sum('cpu_milli')),
              dimension('memory', 8 * GIB, GIB + sum('memory_bytes')),
            ],
          },
        ],
      })
    }
    if (url === '/api/v1/users') {
      return json(200, [{ id: 'usr_1', email: 'dana@example.com' }])
    }
    if (method === 'PUT') {
      const body = JSON.parse(init?.body as string) as {
        cpu_milli: number
        memory_bytes: number
      }
      bodies.push(body)
      if (fake.put) return json(fake.put.code, { error: fake.put.error })
      const purpose = url.slice(BASE.length + 1)
      rows = [
        ...(rows ?? []).filter((r) => r.purpose !== purpose),
        { node_id: 'nd_1', purpose, ...body },
      ]
      return json(200, list())
    }
    if (method === 'DELETE') {
      rows = []
      return json(204, null)
    }
    return fake.list
      ? json(fake.list.code, { error: fake.list.error })
      : json(200, list())
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      calls.push(`${method} ${url}`)
      return Promise.resolve(answer(method, url, init))
    }),
  )
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <NodesI18n>
        <NodeAllocationCard nodeId="nd_1" />
      </NodesI18n>
    </QueryClientProvider>,
  )
  return { calls, bodies, user: userEvent.setup() }
}

async function openAdd(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: 'Reserve room' }))
  return within(await screen.findByRole('dialog'))
}

afterEach(() => {
  caller.root = true
  vi.unstubAllGlobals()
})

describe('NodeReservations', () => {
  it('lists reservations and says how much of requested is reserved', async () => {
    setup()
    expect(await screen.findByText('nightly')).toBeTruthy()
    expect(screen.getByText('Includes 2.0 GiB of reserved room')).toBeTruthy()
    expect(screen.getByText('Includes 0.5 CPU of reserved room')).toBeTruthy()
    expect(await screen.findByText(/Set by dana@example\.com/)).toBeTruthy()
  })

  it('adds room from a null list in cores and GiB', async () => {
    const { calls, bodies, user } = setup({ rows: null })
    expect(await screen.findByText(/Nothing is reserved/)).toBeTruthy()
    const dialog = await openAdd(user)
    await user.type(dialog.getByLabelText('CPU (cores)'), '0.5')
    await user.type(dialog.getByLabelText('Memory (GiB)'), '2')
    expect(dialog.getByText(/Free: 7\.0 GiB now, 5\.0 GiB after/)).toBeTruthy()
    await user.click(dialog.getByRole('button', { name: 'Save' }))
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull()
    })
    expect(bodies).toEqual([{ cpu_milli: 500, memory_bytes: 2 * GIB }])
    expect(calls).toContain(`PUT ${BASE}/headroom`)
    expect(
      calls.filter((c) => c === 'GET /api/v1/nodes/allocations'),
    ).toHaveLength(2)
  })

  it('warns when the name exists and refuses a bad name', async () => {
    const { user } = setup()
    const dialog = await openAdd(user)
    await user.type(dialog.getByLabelText('CPU (cores)'), '1')
    const purpose = dialog.getByLabelText('Purpose')
    await user.clear(purpose)
    await user.type(purpose, 'nightly')
    expect(dialog.getByText(/nightly already exists/)).toBeTruthy()
    expect(dialog.getByRole('button', { name: 'Replace' })).toHaveProperty(
      'disabled',
      false,
    )
    await user.clear(purpose)
    await user.type(purpose, 'Bad name')
    expect(dialog.getByRole('button', { name: 'Save' })).toHaveProperty(
      'disabled',
      true,
    )
  })

  it('refuses more than the allowed share', async () => {
    const { user } = setup()
    const dialog = await openAdd(user)
    await user.type(dialog.getByLabelText('Memory (GiB)'), '3')
    expect(dialog.getByText(/at most 50%/)).toBeTruthy()
    expect(dialog.getByRole('button', { name: 'Save' })).toHaveProperty(
      'disabled',
      true,
    )
  })

  it('shows the refusal of the server when the size is unknown', async () => {
    const error = 'the node has not reported its CPU and memory yet'
    const { user } = setup({ unknownSize: true, put: { code: 409, error } })
    const dialog = await openAdd(user)
    expect(dialog.queryByRole('button', { name: /of the server/ })).toBeNull()
    await user.type(dialog.getByLabelText('CPU (cores)'), '1')
    await user.click(dialog.getByRole('button', { name: 'Save' }))
    expect(await dialog.findByText(error)).toBeTruthy()
  })

  it('releases only after a confirm that says no app is touched', async () => {
    const { calls, user } = setup()
    await user.click(
      await screen.findByRole('button', { name: 'Release nightly' }),
    )
    const dialog = within(await screen.findByRole('dialog'))
    expect(dialog.getByText(/No app, database or data/)).toBeTruthy()
    expect(
      dialog.getByText(/free memory from 5\.0 GiB to 7\.0 GiB/),
    ).toBeTruthy()
    expect(calls.some((c) => c.startsWith('DELETE'))).toBe(false)
    await user.click(dialog.getByRole('button', { name: 'Release' }))
    expect(await screen.findByText(/Nothing is reserved/)).toBeTruthy()
    expect(calls).toContain(`DELETE ${BASE}/nightly`)
  })

  it('sends no request for a caller without root', async () => {
    caller.root = false
    const { calls } = setup()
    expect(await screen.findByText('Memory')).toBeTruthy()
    expect(screen.queryByText('Reserved room')).toBeNull()
    expect(calls.some((c) => c.includes('/reservations'))).toBe(false)
  })

  it('hides the part when the server has no multi-node store', async () => {
    const { calls } = setup({
      list: { code: 501, error: 'multi-node placement is not configured' },
    })
    expect(await screen.findByText('Memory')).toBeTruthy()
    await waitFor(() => {
      expect(calls).toContain(`GET ${BASE}`)
    })
    expect(screen.queryByText('Reserved room')).toBeNull()
    expect(screen.queryByText(/not configured/)).toBeNull()
  })
})
