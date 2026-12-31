import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ReadCopiesCard } from './ReadCopiesCard'
import '@/test/allI18n'

const reply = (body: unknown) =>
  new Response(JSON.stringify(body), {
    headers: { 'Content-Type': 'application/json' },
  })

const canMock = vi.hoisted(() => vi.fn<(ability: string) => boolean>())
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: canMock }),
}))

beforeEach(() => {
  canMock.mockReturnValue(true)
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ReadCopiesCard', () => {
  it('does not show unknown lag as zero and asks before removing', async () => {
    const calls = vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'DELETE') return Promise.resolve(reply({}))
      return Promise.resolve(
        url.endsWith('/copies')
          ? reply({
              copies: [
                {
                  node_id: 'n2',
                  zone: 'b',
                  role: 'replica',
                  state: 'disconnected',
                },
              ],
            })
          : reply([]),
      )
    })
    vi.stubGlobal('fetch', calls)
    const client = new QueryClient()
    render(
      <QueryClientProvider client={client}>
        <ReadCopiesCard name="db" />
      </QueryClientProvider>,
    )

    expect(await screen.findByText(/Lag: Unknown/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(calls.mock.calls.some(([, init]) => init?.method === 'DELETE')).toBe(
      false,
    )
  })

  it('blocks add and remove without root', async () => {
    canMock.mockImplementation((ability) => ability !== 'root')
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/copies')
            ? reply({
                copies: [
                  { node_id: 'n2', zone: 'b', role: 'replica', state: 'ready' },
                ],
              })
            : reply([{ id: 'n3', name: 'spare', is_local: false }]),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ReadCopiesCard name="db" />
      </QueryClientProvider>,
    )

    const add = await screen.findByRole('button', { name: 'Add copy' })
    expect(add.getAttribute('aria-disabled')).toBe('true')
    const remove = screen.getByRole('button', { name: 'Remove' })
    expect(remove.getAttribute('aria-disabled')).toBe('true')
    await userEvent.click(remove)
    expect(screen.queryByText(/Remove the copy on/)).toBeNull()
  })

  it('warns before submit when carrying out promotions is off', async () => {
    const calls = vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') return Promise.resolve(reply({}))
      if (url.includes('/settings/runtime'))
        return Promise.resolve(
          reply({
            settings: [{ key: 'databases.promote_execute', value: false }],
          }),
        )
      return Promise.resolve(
        url.endsWith('/copies')
          ? reply({
              copies: [
                {
                  node_id: 'n2',
                  zone: 'b',
                  role: 'replica',
                  state: 'streaming',
                },
              ],
            })
          : reply([]),
      )
    })
    vi.stubGlobal('fetch', calls)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ReadCopiesCard name="db" />
      </QueryClientProvider>,
    )

    await userEvent.click(
      await screen.findByRole('button', { name: 'Promote' }),
    )
    expect(
      await screen.findByText(/Carrying out promotions is turned off/),
    ).toBeTruthy()
    expect(calls.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(
      false,
    )
  })

  it('shows a skeleton while loading', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => {})),
    )
    const { container } = render(
      <QueryClientProvider client={new QueryClient()}>
        <ReadCopiesCard name="db" />
      </QueryClientProvider>,
    )
    expect(container.querySelector('[data-slot="skeleton"]')).not.toBeNull()
  })

  it('offers a retry when the copies fail to load', async () => {
    const calls = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 403 }),
      ),
    )
    vi.stubGlobal('fetch', calls)
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <ReadCopiesCard name="db" />
      </QueryClientProvider>,
    )
    const retry = await screen.findByRole('button', { name: /retry/i })
    const before = calls.mock.calls.length
    await userEvent.click(retry)
    expect(calls.mock.calls.length).toBeGreaterThan(before)
  })

  it('says what adding a copy does once a server is picked', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/copies')
            ? reply({ copies: [] })
            : reply([{ id: 'n3', name: 'spare', is_local: false }]),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ReadCopiesCard name="db" />
      </QueryClientProvider>,
    )
    const select = await screen.findByLabelText('Server for a new copy')
    expect(screen.queryByText(/primary restarts once/)).toBeNull()
    await userEvent.selectOptions(select, 'n3')
    expect(screen.getByText(/copy of db on spare/)).toBeTruthy()
  })
})
