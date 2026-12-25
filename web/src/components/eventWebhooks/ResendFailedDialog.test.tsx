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
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { EventWebhookDelivery } from '../../types/eventWebhooks'
import { ResendFailedDialog } from './ResendFailedDialog'

vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 72,
    measureElement: () => undefined,
    getVirtualItems: () =>
      Array.from({ length: count }, (_, index) => ({
        index,
        key: index,
        start: index * 72,
      })),
  }),
}))

beforeEach(() => {
  vi.stubEnv('VITE_WEBHOOK_RESEND_POLL_MS', '1')
})

afterEach(() => {
  vi.unstubAllEnvs()
  vi.unstubAllGlobals()
})

function delivery(
  n: number,
  over: Partial<EventWebhookDelivery> = {},
): EventWebhookDelivery {
  return {
    id: `d${n}`,
    webhook_id: 'w1',
    event_id: `evt_${n}`,
    event_type: `apps.deploy${n}`,
    state: 'dead',
    attempts: 8,
    response_status: 500,
    last_error: 'Post "https://hooks.test/x?token=abc": refused',
    next_attempt_at: '2026-09-01T10:00:00Z',
    created_at: `2026-09-01T10:00:${String(n % 60).padStart(2, '0')}Z`,
    updated_at: '2026-09-01T11:00:00Z',
    ...over,
  }
}

interface Options {
  testOk?: boolean
  enabled?: boolean
  // What the receiver does with a replayed delivery.
  answers?: Record<string, number>
}

function fakeApi(initial: EventWebhookDelivery[], options: Options = {}) {
  let rows = initial
  const posts: string[] = []
  const json = (body: unknown) =>
    Promise.resolve(new Response(JSON.stringify(body)))
  const fetch = vi.fn((input: string, init?: RequestInit) => {
    if (init?.method !== 'POST') {
      if (input.includes('/deliveries')) return json(rows)
      return json([
        { id: 'w1', name: 'siem', enabled: options.enabled ?? true },
      ])
    }
    if (input.endsWith('/test')) {
      posts.push('test')
      return json(
        options.testOk === false
          ? { ok: false, status: 502, error: 'https://hooks.test/x' }
          : { ok: true, status: 200 },
      )
    }
    const id = /deliveries\/([^/]+)\/replay$/.exec(input)![1]!
    posts.push(id)
    const status = options.answers?.[id] ?? 200
    rows = rows.map((d) =>
      d.id === id
        ? {
            ...d,
            state: status < 300 ? 'delivered' : 'dead',
            response_status: status,
          }
        : d,
    )
    return json(rows.find((d) => d.id === id))
  })
  return { fetch, posts, set: (next: EventWebhookDelivery[]) => (rows = next) }
}

async function open(api: ReturnType<typeof fakeApi>) {
  vi.stubGlobal('fetch', api.fetch)
  const root = createRootRoute()
  const index = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => <ResendFailedDialog webhookId="w1" onClose={() => {}} />,
  })
  const router = createRouter({
    routeTree: root.addChildren([index]),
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
}

const start = () => screen.findByRole('button', { name: /Resend selected/ })

describe('ResendFailedDialog', () => {
  it('sends only ticked failed events, oldest first', async () => {
    const api = fakeApi(
      [delivery(3), delivery(2, { state: 'delivered' }), delivery(1)],
      { answers: { d3: 410 } },
    )
    await open(api)
    await userEvent.click(await start())
    await screen.findByText(/Delivered: 1\. Failed: 1\./)
    expect(api.posts).toEqual(['test', 'd1', 'd3'])
    expect(screen.getByText(/HTTP 410/)).toBeInTheDocument()
    expect(document.body.textContent).not.toContain('token=abc')
  })

  it('leaves out an unticked event and one delivered since opening', async () => {
    const api = fakeApi([delivery(1), delivery(2), delivery(3)])
    await open(api)
    await userEvent.click(
      await screen.findByRole('checkbox', { name: /apps\.deploy3/ }),
    )
    api.set([delivery(1, { state: 'delivered' }), delivery(2), delivery(3)])
    await userEvent.click(await start())
    await screen.findByText(/Delivered: 1\..*Not sent: 1\./)
    expect(api.posts).toEqual(['test', 'd2'])
  })

  it('queues nothing when the test fails and hides the address', async () => {
    const api = fakeApi([delivery(1)], { testOk: false })
    await open(api)
    await userEvent.click(await start())
    await screen.findByText(/HTTP 502/)
    expect(api.posts).toEqual(['test'])
    expect(document.body.textContent).not.toContain('hooks.test')
  })

  it('stops after three failures in a row', async () => {
    const api = fakeApi(
      [1, 2, 3, 4, 5].map((n) => delivery(n)),
      {
        answers: { d1: 500, d2: 500, d3: 500 },
      },
    )
    await open(api)
    await userEvent.click(await start())
    await screen.findByText(/Stopped after several failures/)
    expect(api.posts).toEqual(['test', 'd1', 'd2', 'd3'])
  })

  it('warns about a disabled webhook and a cut list', async () => {
    const api = fakeApi(
      Array.from({ length: 200 }, (_, n) => delivery(n)),
      { enabled: false },
    )
    await open(api)
    await screen.findByText(/This webhook is turned off/)
    expect(screen.getByText(/latest 200 deliveries/)).toBeInTheDocument()
  })
})
