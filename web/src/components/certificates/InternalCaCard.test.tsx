import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '../../test/renderWithQuery'
import { InternalCaCard } from './InternalCaCard'

function mount(status: number) {
  const fetchMock = vi.fn<typeof fetch>(() =>
    Promise.resolve(
      new Response(JSON.stringify({ error: 'boom' }), { status }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  renderWithQuery(<InternalCaCard />)
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('InternalCaCard', () => {
  it('offers a retry when the CA fails to load', async () => {
    const fetchMock = mount(403)
    const retry = await screen.findByRole('button', {
      name: /routeError\.unreachable\.retry|try again|retry/i,
    })
    const before = fetchMock.mock.calls.length
    await userEvent.click(retry)
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })

  it('keeps the not set up state without a retry', async () => {
    mount(404)
    expect(
      await screen.findByText(/internalCa\.none|No internal CA yet/),
    ).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /retry/i })).toBeNull()
  })
})
