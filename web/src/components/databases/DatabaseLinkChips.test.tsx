import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '../../test/renderWithQuery'
import { DatabaseLinkChips } from './DatabaseLinkChips'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DatabaseLinkChips', () => {
  it('offers a retry when the links fail to load', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        url.includes('/databases/')
          ? new Response(JSON.stringify({ error: 'boom' }), { status: 403 })
          : new Response('[]'),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQuery(<DatabaseLinkChips database="main" />)
    const calls = () =>
      fetchMock.mock.calls.filter(([url]) => url.includes('/databases/')).length
    const retry = await screen.findByRole(
      'button',
      { name: /routeError\.unreachable\.retry|try again|retry/i },
      { timeout: 4000 },
    )
    const before = calls()
    await userEvent.click(retry)
    expect(calls()).toBeGreaterThan(before)
  })
})
