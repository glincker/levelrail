import { Suspense, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { Route } from './approvals/index'

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
  useRouter: () => ({}),
  useRouterState: ({
    select,
  }: {
    select: (s: { location: { searchStr: string } }) => unknown
  }) => select({ location: { searchStr: '' } }),
}))

const HOUR_MS = 3_600_000

describe('approvals queue row', () => {
  // The status filter lives in the URL, and there is no router here.
  beforeEach(() => {
    vi.spyOn(Route, 'useSearch').mockReturnValue({})
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('shows time left and how many approvals are in', async () => {
    const approval = {
      id: 'a1',
      service_name: 'shop',
      environment_id: 'production',
      action: 'deploy',
      image: 'nginx:1.27',
      status: 'pending',
      requested_by_type: 'user',
      requested_by: 'u1',
      requested_by_name: 'Sam',
      created_at: new Date(Date.now() - HOUR_MS).toISOString(),
      expires_at: new Date(Date.now() + 5 * HOUR_MS).toISOString(),
      approvals_required: 2,
      approvals_received: 1,
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ approvals: [approval] }), {
            headers: { 'Content-Type': 'application/json' },
          }),
        ),
      ),
    )
    const Page = Route.options.component
    if (!Page) throw new Error('route has no component')
    renderWithQueryI18n(
      <Suspense fallback={null}>
        <Page />
      </Suspense>,
    )
    expect((await screen.findAllByText('in 5h')).length).toBeGreaterThan(0)
    expect(screen.getAllByText('1 of 2 approvals').length).toBeGreaterThan(0)
  })
})
