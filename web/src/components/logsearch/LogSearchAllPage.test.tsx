import {
  focusManager,
  QueryClient,
  QueryClientProvider,
} from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { LogSearchAllPage } from './LogSearchAllPage'

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState(null, '', window.location.pathname)
})

describe('LogSearchAllPage', () => {
  it('runs the search named in the link', async () => {
    window.history.replaceState(null, '', '?q=boom')
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(url.includes('/logs/search?') ? '{"entries":[]}' : '[]'),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <LogSearchAllPage />
        </QueryClientProvider>
      </AllI18n>,
    )
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([url]) => url.includes('q=boom'))).toBe(
        true,
      )
    })
  })

  it('does not rerun a search when the tab regains focus', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(url.includes('/logs/search?') ? '{"entries":[]}' : '[]'),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient()
    render(
      <AllI18n>
        <QueryClientProvider client={client}>
          <LogSearchAllPage />
        </QueryClientProvider>
      </AllI18n>,
    )
    const searches = () =>
      fetchMock.mock.calls.filter(([url]) => url.includes('/logs/search?'))
        .length
    const query = screen.getAllByRole('textbox')[0] as HTMLElement
    await userEvent.type(query, 'boom{Enter}')
    await waitFor(() => {
      expect(searches()).toBe(1)
      expect(client.isFetching()).toBe(0)
    })
    focusManager.setFocused(false)
    focusManager.setFocused(true)
    expect(searches()).toBe(1)
    focusManager.setFocused(undefined)
  })

  it('shows why saving a search failed', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? new Response(JSON.stringify({ error: 'save refused' }), {
                status: 500,
              })
            : new Response('[]'),
        ),
      ),
    )
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <LogSearchAllPage />
        </QueryClientProvider>
      </AllI18n>,
    )
    const name = screen.getAllByRole('textbox').at(-1) as HTMLElement
    await userEvent.type(name, 'errors{Tab}{Enter}')
    expect(await screen.findByRole('alert')).toHaveTextContent('save refused')
  })

  it('switches to the requests tab and searches every app', async () => {
    const fetchMock = vi.fn((url: string) =>
      Promise.resolve(
        new Response(url.includes('/logs/access?') ? '{"records":[]}' : '[]'),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <LogSearchAllPage />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Requests' }))
    expect(
      await screen.findByText('No requests match these filters.'),
    ).toBeInTheDocument()
    expect(window.location.search).toBe('?mode=requests')
    expect(
      fetchMock.mock.calls.some(([url]) => url.includes('/logs/access?')),
    ).toBe(true)
  })
})
