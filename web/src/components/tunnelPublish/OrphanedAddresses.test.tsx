import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { OrphanedAddresses } from './OrphanedAddresses'
import '@/test/allI18n'

function renderWith() {
  const fetchMock = vi.fn((url: string) =>
    Promise.resolve(
      new Response(
        JSON.stringify(
          url.includes('orphaned')
            ? { published: [{ hostname: 'gone.example.com', app_id: 'old' }] }
            : { changes: [{ id: 'route', action: 'remove' }] },
        ),
        { status: 200 },
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <OrphanedAddresses />
    </QueryClientProvider>,
  )
  return fetchMock
}

describe('OrphanedAddresses', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('previews removal with the owner that published the address', async () => {
    const fetchMock = renderWith()
    await userEvent.click(
      await screen.findByRole('button', { name: /gone\.example\.com/ }),
    )
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/domains/unpublish',
      expect.objectContaining({
        body: JSON.stringify({
          app_id: 'old',
          hostname: 'gone.example.com',
          dry_run: true,
        }),
      }),
    )
  })
})
