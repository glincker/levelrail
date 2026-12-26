import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { ComponentType } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { getStoredUsername } from '../lib/authStore'
import { safeReturnPath } from '../lib/connectionState'
import { AllI18n } from '../test/allI18n'
import { Route } from './accept-team-invite'

vi.mock('@tanstack/react-router', () => ({
  createFileRoute: () => (options: object) => ({
    options,
    useSearch: () => ({ token: 'tok' }),
  }),
  useNavigate: () => () => Promise.resolve(),
  Link: ({
    to,
    search,
    hash,
    children,
  }: {
    to: string
    search: { redirect: string }
    hash: string
    children: React.ReactNode
  }) => <a href={`${to}?redirect=${search.redirect}#${hash}`}>{children}</a>,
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

describe('accept team invite signed in as someone else', () => {
  it('names both accounts and offers to switch instead of joining', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.endsWith('/auth/session')
                ? { username: 'me@example.com' }
                : {
                    team_name: 'Ops',
                    role: 'viewer',
                    email: 'you@example.com',
                  },
            ),
          ),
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
    expect(
      await screen.findByRole('button', { name: 'Use another account' }),
    ).toBeInTheDocument()
    expect(screen.getByText(/you@example\.com/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Join team' })).toBeNull()
    vi.unstubAllGlobals()
  })
})

describe('accept team invite with an existing account', () => {
  it('sends the visitor to sign in and back to this invite', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(null, { status: 401 }))),
    )
    const Page = Route.options.component as ComponentType
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <Page />
        </AllI18n>
      </QueryClientProvider>,
    )
    const link = await screen.findByRole('link', {
      name: 'I already have an account',
    })
    expect(link).toHaveAttribute(
      'href',
      '/login?redirect=/accept-team-invite#token=tok',
    )
    expect(safeReturnPath('/accept-team-invite')).toBe('/accept-team-invite')
    vi.unstubAllGlobals()
  })
})
