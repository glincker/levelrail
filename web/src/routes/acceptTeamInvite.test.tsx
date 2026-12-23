import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { ComponentType } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { getStoredUsername } from '../lib/authStore'
import { AllI18n } from '../test/allI18n'
import { Route } from './accept-team-invite'

vi.mock('@tanstack/react-router', () => ({
  createFileRoute: () => (options: object) => ({
    options,
    useSearch: () => ({ token: 'tok' }),
  }),
  useNavigate: () => () => Promise.resolve(),
}))

describe('accept team invite signed out', () => {
  it('records the new session so the app does not bounce to login', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/accept')
            ? new Response(JSON.stringify({ email: 'new@example.com' }))
            : new Response(null, { status: 401 }),
        ),
      ),
    )
    const Page = Route.options.component as ComponentType
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <Page />
        </AllI18n>
      </QueryClientProvider>,
    )
    await screen.findByLabelText(/email/i)
    fireEvent.click(screen.getByRole('button'))
    await waitFor(() => expect(getStoredUsername()).toBe('new@example.com'))
    vi.unstubAllGlobals()
  })
})
