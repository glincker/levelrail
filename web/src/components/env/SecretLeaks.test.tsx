import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { SecretLeaksSection } from './SecretLeaksSection'

vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))

const leak = {
  id: 'sl_1',
  app: 'web',
  kind: 'secret',
  name: 'API_KEY',
  count: 3,
  first_seen: '2026-01-01T00:00:00Z',
  last_seen: '2026-01-02T00:00:00Z',
}

afterEach(() => vi.unstubAllGlobals())

describe('SecretLeaksSection', () => {
  it('lists a finding by name and dismisses it', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? new Response(null, { status: 204 })
          : new Response(JSON.stringify([leak]), { status: 200 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretLeaksSection appName="web" />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('API_KEY')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/secret-leaks/sl_1/dismiss',
      { method: 'POST' },
    )
  })
})
