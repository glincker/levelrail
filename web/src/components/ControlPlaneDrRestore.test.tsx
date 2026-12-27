import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ControlPlaneDrRestore } from './ControlPlaneDrRestore'
import { createTestQueryClient } from '@/test/testQueryClient'

describe('ControlPlaneDrRestore', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says the plan failed to load and retries', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <ControlPlaneDrRestore configured />
      </QueryClientProvider>,
    )

    const retry = await screen.findByRole('button', {
      name: 'routeError.unreachable.retry',
    })
    const before = fetchMock.mock.calls.length
    fireEvent.click(retry)
    await waitFor(() =>
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before),
    )
  })
})
