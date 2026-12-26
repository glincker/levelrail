import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import { NodesI18n } from '../../test/nodesI18n'
import type { NodeProvisionResource } from '../../types/nodeProvision'
import { DestroyServerAction } from './DestroyServerAction'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))

const provision: NodeProvisionResource = {
  id: 'np_1',
  provider: 'hetzner',
  region: 'fsn1',
  size: 'cx22',
  name: 'edge-1',
  role: 'general',
  status: 'ready',
  node_id: 'nd_1',
  created_at: '2026-11-16T00:00:00Z',
  updated_at: '2026-11-16T00:00:00Z',
}

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function setup(fetchMock: typeof fetch) {
  vi.stubGlobal('fetch', fetchMock)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <NodesI18n>
        <DestroyServerAction nodeId="nd_1" />
      </NodesI18n>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DestroyServerAction', () => {
  it('requires the server name, then offers force after a 409', async () => {
    const calls: string[] = []
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'DELETE') {
        calls.push(url)
        return Promise.resolve(
          url.includes('force=true')
            ? json(200, { ...provision, status: 'destroyed' })
            : json(409, { error: 'the node still runs workloads' }),
        )
      }
      return Promise.resolve(json(200, [provision]))
    }) as unknown as typeof fetch
    setup(fetchMock)
    const user = userEvent.setup()

    await user.click(
      await screen.findByRole('button', { name: 'Destroy server' }),
    )
    const confirm = screen.getByRole('button', { name: 'Destroy server' })
    expect((confirm as HTMLButtonElement).disabled).toBe(true)
    await user.type(screen.getByRole('textbox'), 'edge-1')
    expect((confirm as HTMLButtonElement).disabled).toBe(false)
    await user.click(confirm)

    expect(
      await screen.findByText('This node still runs workloads'),
    ).toBeTruthy()
    const force = screen.getByRole('checkbox')
    expect((confirm as HTMLButtonElement).disabled).toBe(true)
    await user.click(force)
    await user.click(confirm)

    await waitFor(() => {
      expect(calls).toEqual([
        '/api/v1/node-provisions/np_1',
        '/api/v1/node-provisions/np_1?force=true',
      ])
    })
  })

  async function confirmDestroy(user: ReturnType<typeof userEvent.setup>) {
    await user.click(
      await screen.findByRole('button', { name: 'Destroy server' }),
    )
    await user.type(screen.getByRole('textbox'), 'edge-1')
    await user.click(screen.getByRole('button', { name: 'Destroy server' }))
  }

  it('follows a 202 and checks again without force', async () => {
    const calls: string[] = []
    let status = 'ready'
    setup(
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'DELETE') {
          calls.push(url)
          status = 'destroying'
          return Promise.resolve(json(202, { ...provision, status }))
        }
        return Promise.resolve(json(200, [{ ...provision, status }]))
      }) as unknown as typeof fetch,
    )
    const user = userEvent.setup()
    await confirmDestroy(user)

    await user.click(await screen.findByRole('button', { name: 'Check again' }))
    expect(screen.queryByText('Destroyed')).toBeNull()
    await waitFor(() => {
      expect(calls).toEqual([
        '/api/v1/node-provisions/np_1',
        '/api/v1/node-provisions/np_1',
      ])
    })
  })

  it('points at the DNS records a destroyed server leaves behind', async () => {
    const add = vi.spyOn(toast, 'add')
    setup(
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(
          json(
            200,
            init?.method === 'DELETE'
              ? { ...provision, status: 'destroyed' }
              : [provision],
          ),
        ),
      ) as unknown as typeof fetch,
    )
    await confirmDestroy(userEvent.setup())

    await waitFor(() => {
      expect(add).toHaveBeenCalledWith(
        expect.objectContaining({
          title: expect.stringContaining('DNS records') as string,
        }),
      )
    })
    add.mockRestore()
  })

  it.each([424, 502])(
    'shows the reason on %i and claims the server stays only when that is known',
    async (code) => {
      setup(
        vi.fn((_url: string, init?: RequestInit) =>
          Promise.resolve(
            init?.method === 'DELETE'
              ? json(code, { error: 'provider did not confirm' })
              : json(200, [provision]),
          ),
        ) as unknown as typeof fetch,
      )
      await confirmDestroy(userEvent.setup())

      const reason = await screen.findByText(/provider did not confirm/)
      expect(/stays on record/.test(reason.textContent)).toBe(code === 424)
      expect(screen.queryByRole('checkbox')).toBeNull()
    },
  )

  it('shows another 409 alone, without offering force', async () => {
    setup(
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'DELETE'
            ? json(409, { error: 'the create outcome is unknown' })
            : json(200, [provision]),
        ),
      ) as unknown as typeof fetch,
    )
    await confirmDestroy(userEvent.setup())

    expect(
      await screen.findByText('the create outcome is unknown'),
    ).toBeTruthy()
    expect(screen.queryByRole('checkbox')).toBeNull()
    expect(screen.queryByText('This node still runs workloads')).toBeNull()
  })

  it('does not say the server stays when a repeat is refused for workloads', async () => {
    setup(
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'DELETE'
            ? json(409, {
                error:
                  'the node still runs workloads, drain it or pass force=true',
              })
            : json(200, [{ ...provision, status: 'destroying' }]),
        ),
      ) as unknown as typeof fetch,
    )
    await userEvent
      .setup()
      .click(await screen.findByRole('button', { name: 'Check again' }))

    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toMatch(/still being removed/)
    expect(alert.textContent).not.toMatch(/stays on record/)
    expect(screen.queryByRole('checkbox')).toBeNull()
  })
})
