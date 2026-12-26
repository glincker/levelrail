import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import RemoteNodesCard from './RemoteNodesCard'

const auth = vi.hoisted(() => ({ root: true }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => auth.root }))

function json(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('RemoteNodesCard', () => {
  afterEach(() => {
    auth.root = true
    vi.unstubAllGlobals()
  })

  function renderCard() {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RemoteNodesCard />
      </QueryClientProvider>,
    )
  }

  function stubNodes() {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >((url) => {
      if (url.endsWith('/api/v1/nodes'))
        return Promise.resolve(
          json([
            { id: 'n1', name: 'edge-1' },
            { id: 'n2', name: 'edge-2' },
          ]),
        )
      if (url.endsWith('/cleanup-runs')) return Promise.resolve(json([]))
      if (url.includes('/nodes/'))
        return Promise.resolve(
          json({ preview: { classes: [], total_bytes: 0 } }),
        )
      return Promise.resolve(json({ ok: true, checks: [] }))
    })
    vi.stubGlobal('fetch', fetchMock)
    return fetchMock
  }

  it('opens the clean dialog for the chosen server', async () => {
    const fetchMock = stubNodes()
    renderCard()
    const buttons = await screen.findAllByRole('button', {
      name: /free space/i,
    })
    await userEvent.click(buttons[1]!)
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    const urls = fetchMock.mock.calls.map((c) => c[0])
    expect(urls.some((u) => u.includes('/nodes/n2/'))).toBe(true)
  })

  it('hides the clean button without root', async () => {
    auth.root = false
    stubNodes()
    renderCard()
    expect(await screen.findByText('edge-1')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /free space/i })).toBeNull()
  })

  it('lists the last preview pass and the disk budget finding', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.endsWith('/api/v1/nodes'))
          return Promise.resolve(json([{ id: 'n1', name: 'edge-1' }]))
        if (url.endsWith('/cleanup-runs'))
          return Promise.resolve(
            json([
              {
                id: 'r1',
                started_at: '2026-11-27T10:00:00Z',
                trigger: 'janitor-dry',
                actor: 'janitor',
                freed_bytes: 0,
                classes: [
                  {
                    name: 'dangling_images',
                    deletable: true,
                    bytes: 1048576,
                    items: [],
                  },
                ],
              },
            ]),
          )
        return Promise.resolve(
          json({
            ok: false,
            checks: [
              {
                code: 'node_disk_budget',
                name: 'x',
                status: 'warn',
                message: 'edge-1 over budget',
              },
            ],
          }),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RemoteNodesCard />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('edge-1')).toBeInTheDocument()
    expect(await screen.findByText(/Last preview/)).toBeInTheDocument()
    expect(await screen.findByTestId('disk-budget-message')).toHaveTextContent(
      'edge-1 over budget',
    )
  })
})
