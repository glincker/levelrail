import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import '../i18n'
import { AppUpstreamControl } from './AppUpstreamControl'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppUpstreamControl', () => {
  it('offers a retry when the limits fail to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <AppUpstreamControl appName="web" />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByRole('button', { name: /retry/i }),
    ).toBeInTheDocument()
  })

  it('sends only the protocol when the h2c switch is turned on', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            max_body_bytes: null,
            instance_max_body_bytes: 1,
            upstream_protocol: 'http',
            max_in_flight: 0,
          }),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <AppUpstreamControl appName="web" />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('switch'))
    await waitFor(() => {
      expect(fetchMock.mock.calls.at(-1)?.[1]?.body).toBe(
        '{"upstream_protocol":"h2c"}',
      )
    })
  })
})
