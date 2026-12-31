import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FleetUtilizationSummary } from './FleetUtilizationSummary'
import { createTestQueryClient } from '@/test/testQueryClient'
// Sets react-i18next's instance, so it must stay after the component imports.
import '@/test/allI18n'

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

function renderSummary() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <FleetUtilizationSummary />
    </QueryClientProvider>,
  )
}

describe('FleetUtilizationSummary', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says it failed to load and retries', async () => {
    const fetchMock = stubStatus(500)
    renderSummary()

    await screen.findByText('Fleet utilization')
    const before = fetchMock.mock.calls.length
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before),
    )
  })

  it('renders nothing while telemetry is not configured (501)', async () => {
    const fetchMock = stubStatus(501)
    const { container } = renderSummary()

    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await waitFor(() => expect(container).toBeEmptyDOMElement())
  })
})
