import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { UsageCard } from './UsageCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('UsageCard', () => {
  it('offers a retry when the load fails', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 403 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<UsageCard bucketId="b1" />)
    const retry = await screen.findByRole(
      'button',
      { name: 'Retry' },
      { timeout: 4000 },
    )
    const before = fetchMock.mock.calls.length
    await userEvent.click(retry)
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })
})
