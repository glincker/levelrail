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

const approval = {
  id: 'a1',
  service_name: 'shop',
  environment_id: 'production',
  action: 'promote',
  image: 'nginx:1.27',
  status: 'pending',
  requested_by_type: 'user',
  requested_by: 'u1',
  requested_by_name: 'Sam',
  created_at: '2026-12-18T00:00:00Z',
  expires_at: '2026-12-19T00:00:00Z',
  vulnerabilities: {
    counts: { critical: 2, high: 3, medium: 0, low: 0, unknown: 0 },
    fixable: 1,
    threshold: 'critical',
    blocked: false,
    held: true,
  },
}

describe('approvals queue', () => {
  // The status filter lives in the URL, and there is no router here.
  beforeEach(() => {
    vi.spyOn(Route, 'useSearch').mockReturnValue({})
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('shows the scan that held a promote before it is approved', async () => {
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
    expect(
      (await screen.findAllByText(/2 critical, 3 high/)).length,
    ).toBeGreaterThan(0)
  })
})
