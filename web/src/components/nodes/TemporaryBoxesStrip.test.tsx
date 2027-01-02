import { QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import nodesEn from '../../locales/en/nodes.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import TemporaryBoxesStrip from './TemporaryBoxesStrip'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

const auth = vi.hoisted(() => ({ root: true }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => auth.root }))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({ to, children }: { to: string; children?: React.ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

const HOUR_MS = 3_600_000

function box(id: string, state: string, hours: number) {
  return {
    id,
    name: id,
    state,
    delete_at: new Date(Date.now() + hours * HOUR_MS + 60_000).toISOString(),
    managed: true,
  }
}

// Answers by URL; a number is an HTTP error status.
function serve(routes: Record<string, unknown>) {
  const fetchMock = vi.fn((input: RequestInfo | URL) => {
    const body = routes[input as string] ?? 404
    return Promise.resolve(
      typeof body === 'number'
        ? new Response('{}', { status: body })
        : new Response(JSON.stringify(body), { status: 200 }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const ACCOUNTS = '/api/v1/sandbox/accounts'
const two = { accounts: [{ id: 'a' }, { id: 'b' }] }

function show() {
  const client = createTestQueryClient()
  const view = render(
    <QueryClientProvider client={client}>
      <TemporaryBoxesStrip />
    </QueryClientProvider>,
  )
  return { ...view, client }
}

async function settled(client: ReturnType<typeof createTestQueryClient>) {
  await waitFor(() => {
    expect(client.getQueryCache().getAll().length).toBeGreaterThan(0)
    expect(client.isFetching()).toBe(0)
  })
}

describe('TemporaryBoxesStrip', () => {
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    auth.root = true
  })

  it('counts running boxes across accounts and shows the nearest expiry', async () => {
    serve({
      [ACCOUNTS]: two,
      [`${ACCOUNTS}/a/boxes`]: {
        boxes: [box('1', 'running', 5), box('2', 'stopped', 1)],
      },
      [`${ACCOUNTS}/b/boxes`]: { boxes: [box('3', 'running', 2)] },
    })
    show()
    expect(await screen.findByText('2 running')).toBeTruthy()
    expect(screen.getByText('Nearest expiry in 2 hours')).toBeTruthy()
    expect(screen.getByRole('link').getAttribute('href')).toBe('/hubs/instabox')
  })

  it('keeps paused boxes in view with the nearest expiry of both', async () => {
    serve({
      [ACCOUNTS]: two,
      [`${ACCOUNTS}/a/boxes`]: { boxes: [box('1', 'running', 5)] },
      [`${ACCOUNTS}/b/boxes`]: { boxes: [box('2', 'paused', 2)] },
    })
    show()
    expect(await screen.findByText('1 running')).toBeTruthy()
    expect(screen.getByText('1 paused')).toBeTruthy()
    expect(screen.getByText('Nearest expiry in 2 hours')).toBeTruthy()
  })

  it('shows when every box is paused', async () => {
    serve({
      [ACCOUNTS]: { accounts: [{ id: 'a' }] },
      [`${ACCOUNTS}/a/boxes`]: { boxes: [box('1', 'paused', 3)] },
    })
    show()
    expect(await screen.findByText('1 paused')).toBeTruthy()
    expect(screen.queryByText(/running/)).toBeNull()
  })

  it.each([
    ['no account', { [ACCOUNTS]: { accounts: [] } }],
    [
      'no running or paused box',
      {
        [ACCOUNTS]: { accounts: [{ id: 'a' }] },
        [`${ACCOUNTS}/a/boxes`]: { boxes: [box('1', 'stopped', 1)] },
      },
    ],
    ['a missing API', { [ACCOUNTS]: 404 }],
    [
      'one account failing',
      {
        [ACCOUNTS]: two,
        [`${ACCOUNTS}/a/boxes`]: { boxes: [box('1', 'running', 1)] },
        [`${ACCOUNTS}/b/boxes`]: 500,
      },
    ],
  ])('renders nothing with %s', async (_, routes) => {
    serve(routes)
    const { container, client } = show()
    await settled(client)
    expect(container.innerHTML).toBe('')
  })

  it('asks for nothing when the user is not root', () => {
    auth.root = false
    const fetchMock = serve({})
    const { container } = show()
    expect(container.innerHTML).toBe('')
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
