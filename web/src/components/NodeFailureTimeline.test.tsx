import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../test/renderInRouter'
import { NodeFailureTimeline } from './NodeFailureTimeline'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('NodeFailureTimeline', () => {
  it('offers a retry when the timeline fails to load', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    await renderInRouter(<NodeFailureTimeline nodeId="n1" />)

    const retry = await screen.findByRole('button', { name: 'Retry' })
    const before = fetchMock.mock.calls.length
    fireEvent.click(retry)
    await waitFor(() => {
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
    })
  })
})
