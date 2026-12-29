import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { KernelEvents } from './KernelEvents'

function stubStatus(status: number) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'boom' }), { status }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => vi.unstubAllGlobals())

describe('KernelEvents load error', () => {
  it('offers a retry when the load fails', async () => {
    stubStatus(500)
    renderWithQueryI18n(<KernelEvents nodeId="n1" />)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })

  it('stays hidden when the server reports it unavailable', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ available: false, events: [], metrics: [] }),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const { container } = renderWithQueryI18n(<KernelEvents nodeId="n1" />)
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(container).toBeEmptyDOMElement()
  })
})
