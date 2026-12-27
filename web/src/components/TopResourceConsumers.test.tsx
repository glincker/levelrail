import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TopResourceConsumers } from './TopResourceConsumers'
import { createTestQueryClient } from '@/test/testQueryClient'

function stubStatus(status: number) {
  const fetchMock = vi.fn(() =>
    Promise.resolve({
      ok: false,
      status,
      json: () => Promise.resolve({ error: 'boom' }),
    } as unknown as Response),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderPanel() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <TopResourceConsumers apps={[]} />
    </QueryClientProvider>,
  )
}

describe('TopResourceConsumers', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says it failed to load and retries', async () => {
    const fetchMock = stubStatus(500)
    renderPanel()

    await screen.findByText('Top resource consumers')
    const before = fetchMock.mock.calls.length
    fireEvent.click(
      screen.getByRole('button', { name: 'routeError.unreachable.retry' }),
    )
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before),
    )
  })

  it('renders nothing while telemetry is not configured (501)', async () => {
    const fetchMock = stubStatus(501)
    const { container } = renderPanel()

    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await waitFor(() => expect(container).toBeEmptyDOMElement())
  })
})
