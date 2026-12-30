import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ComposeUpdatesCard } from './ComposeUpdatesCard'
import i18n from '@/i18n'

await i18n.loadNamespaces('compose')

const updates = {
  revision: 3,
  services: [
    {
      service: 'web',
      image: 'nginx:1.25',
      available: true,
      latest_tag: '1.27',
    },
    { service: 'db', image: 'postgres:16', available: false },
  ],
  policy: { auto: false },
}

afterEach(() => vi.unstubAllGlobals())

describe('ComposeUpdatesCard', () => {
  it('applies only the available services of the checked revision', async () => {
    const fetchFn = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response(JSON.stringify(updates))))
    vi.stubGlobal('fetch', fetchFn)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ComposeUpdatesCard appId="shop" />
      </QueryClientProvider>,
    )
    expect(fetchFn).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('button', { name: 'Check for updates' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Update selected (1)' }),
    )
    const post = fetchFn.mock.calls.find((c) => c[1]?.method === 'POST')
    expect(post?.[0]).toBe('/api/v1/apps/shop/compose/updates/apply')
    expect(JSON.parse(post?.[1]?.body as string)).toEqual({
      services: ['web'],
      revision: 3,
    })
  })

  it('blocks Save on an invalid update window and allows an empty one', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ ...updates, policy: { auto: true } })),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ComposeUpdatesCard appId="shop" />
      </QueryClientProvider>,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Check for updates' }),
    )
    const save = await screen.findByRole('button', { name: 'Save' })
    expect(save).toBeEnabled()
    const field = screen.getByPlaceholderText('0 3 * * *')
    await userEvent.type(field, 'nope')
    expect(save).toBeDisabled()
    await userEvent.clear(field)
    expect(save).toBeEnabled()
  })
})
