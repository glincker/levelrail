// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import { AddExistingResources } from './AddExistingResources'
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('AddExistingResources', () => {
  it('lists only unfiled resources and moves one into the project', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      const body =
        init?.method === 'PUT'
          ? { name: 'web', project_id: 'p1' }
          : url.startsWith('/api/v1/apps')
            ? [{ name: 'web' }, { name: 'taken', project_id: 'p2' }]
            : []
      return Promise.resolve(new Response(JSON.stringify(body)))
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <AddExistingResources projectId="p1" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await user.click(
      await screen.findByRole('button', { name: 'Move web here' }),
    )
    expect(screen.queryByText('taken')).toBeNull()
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/project',
        expect.objectContaining({ method: 'PUT' }),
      ),
    )
  })

  it('says the resources failed to load and offers a retry', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider
          client={
            new QueryClient({
              defaultOptions: { queries: { retry: false } },
            })
          }
        >
          <AddExistingResources projectId="p1" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
