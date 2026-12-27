import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { OrphanedDataPanel } from './OrphanedDataPanel'

function mount(status: number) {
  const fetchMock = vi.fn<typeof fetch>(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'boom' }), { status }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  const view = render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <OrphanedDataPanel />
    </QueryClientProvider>,
  )
  return { fetchMock, ...view }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('OrphanedDataPanel', () => {
  it('offers a retry when the list fails to load', async () => {
    const { fetchMock } = mount(500)
    const retry = await screen.findByRole('button', {
      name: /routeError\.unreachable\.retry|try again|retry/i,
    })
    const before = fetchMock.mock.calls.length
    await userEvent.click(retry)
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })

  it('stays hidden when the server does not support it', async () => {
    const { container } = mount(501)
    await vi.waitFor(() => {
      expect(container).toBeEmptyDOMElement()
    })
  })
})
