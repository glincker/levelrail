import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { FleetKpis } from './FleetKpis'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('FleetKpis', () => {
  it('shows unknown and retries instead of zeros when loads fail', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    await renderInRouter(<FleetKpis sample={[]} />)

    const retry = await screen.findByRole('button', { name: 'Retry' })
    await waitFor(() => {
      expect(screen.getAllByText('Not reported').length).toBeGreaterThanOrEqual(
        3,
      )
    })
    expect(screen.queryByText('0 / 0')).toBeNull()

    const before = fetchMock.mock.calls.length
    fireEvent.click(retry)
    await waitFor(() => {
      expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
    })
  })
})
